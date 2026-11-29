package gitsrc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/errs"
)

// Clone ownership. A managed clone's directory depends on its url, ref,
// and subdir (DirFor), so a service whose ref or subdir is edited resolves
// to a new directory. owners.json in the cache directory records which
// workspace services use each clone, so the Manager can
//
//   - move a service's own clone to its new directory instead of cloning
//     again (relocate),
//   - delete a clone once no service uses it (claim, Remove, Retain), and
//   - delete clones nobody has claimed for orphanPruneAge, such as the
//     url-keyed clones of releases up to 1.5.0 that no service matched
//     (Prune).
//
// The cache is shared by every workspace on the machine, so an owner names
// the workspace as well as the service, and only that workspace's syncs
// drop its owners.

// ownersFileName is the ownership record in the cache directory.
const ownersFileName = "owners.json"

// orphanPruneAge is how long Prune keeps a clone no service has claimed.
// A clone whose service still exists is claimed on that service's next
// sync, so this only bounds how long an unused clone costs disk; deleting
// one that is still wanted costs a fresh clone, nothing else.
const orphanPruneAge = 14 * 24 * time.Hour

// ownersDoc is owners.json: clone directory name -> the services using it.
type ownersDoc struct {
	Version int                             `json:"version"`
	Clones  map[string][]domain.SourceOwner `json:"clones"`
}

// withOwners runs fn on the ownership record under its lock, writing the
// record back when fn reports a change. The caller may hold clone locks
// but must not take one inside fn except by tryLockClone.
func (m *Manager) withOwners(ctx context.Context, fn func(clones map[string][]domain.SourceOwner) bool) error {
	release, _, err := m.acquire(ctx, filepath.Join(m.cacheDir, locksDirName, "owners.lock"), true)
	if err != nil {
		return err
	}
	defer release()

	path := filepath.Join(m.cacheDir, ownersFileName)
	doc := ownersDoc{Version: 1, Clones: map[string][]domain.SourceOwner{}}
	if data, err := os.ReadFile(path); err == nil {
		var read ownersDoc
		if json.Unmarshal(data, &read) == nil && read.Clones != nil {
			doc.Clones = read.Clones
		}
	}

	if !fn(doc.Clones) {
		return nil
	}

	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return errs.Wrap(errs.Internal, err, "encoding %s", ownersFileName)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return errs.Wrap(errs.Internal, err, "writing %s", tmp)
	}
	if err := os.Rename(tmp, path); err != nil {
		return errs.Wrap(errs.Internal, err, "writing %s", path)
	}
	return nil
}

// claim records src.Owner as the user of the clone at dir and as the user
// of no other clone, deleting any clone that leaves with no owner -- the
// one this service used before its ref or subdir changed. The caller holds
// dir's lock. A zero Owner claims nothing.
func (m *Manager) claim(ctx context.Context, dir string, src domain.Source) error {
	if src.Owner.IsZero() {
		return nil
	}
	base := filepath.Base(dir)
	var orphans []string
	err := m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		changed := false
		if !slices.Contains(clones[base], src.Owner) {
			clones[base] = append(clones[base], src.Owner)
			changed = true
		}
		for other, owners := range clones {
			if other == base {
				continue
			}
			if i := slices.Index(owners, src.Owner); i >= 0 {
				changed = true
				if owners = slices.Delete(owners, i, i+1); len(owners) == 0 {
					delete(clones, other)
					orphans = append(orphans, other)
				} else {
					clones[other] = owners
				}
			}
		}
		return changed
	})
	if err != nil {
		return err
	}
	for _, o := range orphans {
		m.removeOrphan(ctx, filepath.Join(m.cacheDir, o))
	}
	return nil
}

// removeOrphan deletes the clone at dir if no service owns it, unless
// someone holds its lock right now (then it is in use; a later claim or
// Prune gets it). Best effort.
func (m *Manager) removeOrphan(ctx context.Context, dir string) {
	release, ok := m.tryLockClone(dir)
	if !ok {
		return
	}
	defer release()

	owned := true
	if err := m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		owned = len(clones[filepath.Base(dir)]) > 0
		return false
	}); err != nil || owned {
		return
	}
	if err := m.deleteClone(dir); err == nil && m.logger != nil {
		m.logger.Info("gitsrc: removed a managed clone no service uses", "dir", dir)
	}
}

// relocate moves the clone src.Owner owns alone, of the same url, to dir
// -- the service's ref or subdir changed, so it now resolves elsewhere --
// instead of cloning again. It reports whether dir now holds that clone;
// the caller then checks out src's subdir and ref in it. The caller holds
// dir's lock and dir holds no clone.
func (m *Manager) relocate(ctx context.Context, src domain.Source, dir string) bool {
	if src.Owner.IsZero() {
		return false
	}
	base := filepath.Base(dir)

	var from string
	_ = m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		for other, owners := range clones {
			if other == base || len(owners) != 1 || owners[0] != src.Owner {
				continue
			}
			if meta, ok := readMeta(filepath.Join(m.cacheDir, other)); ok && meta.URL == src.URL {
				from = filepath.Join(m.cacheDir, other)
				return false
			}
		}
		return false
	})
	if from == "" {
		return false
	}

	release, ok := m.tryLockClone(from)
	if !ok {
		return false
	}
	defer release()

	moved := false
	_ = m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		owners := clones[filepath.Base(from)]
		if len(owners) != 1 || owners[0] != src.Owner || !isGitRepo(from) {
			return false
		}
		if err := os.Rename(from, dir); err != nil {
			return false
		}
		delete(clones, filepath.Base(from))
		clones[base] = []domain.SourceOwner{src.Owner}
		moved = true
		return true
	})
	if !moved {
		return false
	}
	_ = os.Remove(m.lockPath(from))
	// Its sapien.json describes the old ref and subdir; the caller
	// resolves and checks out the new ones.
	_ = os.Remove(metaPath(dir))
	if m.logger != nil {
		m.logger.Info("gitsrc: moved a managed clone after its service's ref or subdir changed", "from", from, "to", dir)
	}
	return true
}

// Retain drops every owner in workspace except the named services, then
// deletes the clones that leaves with no owner, then runs Prune. The
// Syncer calls it after syncing a workspace's services, so a service
// removed from the workspace file while no daemon was watching still
// lets go of its clone.
func (m *Manager) Retain(ctx context.Context, workspace string, services []string) error {
	if workspace == "" {
		return nil
	}
	var orphans []string
	err := m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		changed := false
		for base, owners := range clones {
			kept := slices.DeleteFunc(slices.Clone(owners), func(o domain.SourceOwner) bool {
				return o.Workspace == workspace && !slices.Contains(services, o.Service)
			})
			if len(kept) == len(owners) {
				continue
			}
			changed = true
			if len(kept) == 0 {
				delete(clones, base)
				orphans = append(orphans, base)
			} else {
				clones[base] = kept
			}
		}
		return changed
	})
	if err != nil {
		return err
	}
	for _, o := range orphans {
		m.removeOrphan(ctx, filepath.Join(m.cacheDir, o))
	}
	return m.Prune(ctx)
}

// Prune drops owners whose workspace no longer exists, then deletes every
// managed clone no service owns that has not been used for
// orphanPruneAge (its sapien.json, rewritten on every Ensure and Sync, is
// older). That covers the url-keyed clones releases up to 1.5.0 left,
// once no service has taken them over. Clones in use are skipped.
func (m *Manager) Prune(ctx context.Context) error {
	owned := map[string]bool{}
	err := m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		changed := false
		for base, owners := range clones {
			kept := slices.DeleteFunc(slices.Clone(owners), func(o domain.SourceOwner) bool {
				_, err := os.Stat(filepath.Join(o.Workspace, domain.WorkspaceFileName))
				return os.IsNotExist(err)
			})
			if len(kept) != len(owners) {
				changed = true
				if len(kept) == 0 {
					delete(clones, base)
					continue
				}
				clones[base] = kept
			}
			owned[base] = true
		}
		return changed
	})
	if err != nil {
		return err
	}

	entries, err := os.ReadDir(m.cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return errs.Wrap(errs.Internal, err, "scanning %s", m.cacheDir)
	}
	for _, e := range entries {
		if !e.IsDir() || e.Name() == locksDirName || owned[e.Name()] {
			continue
		}
		dir := filepath.Join(m.cacheDir, e.Name())
		if !isGitRepo(dir) {
			continue
		}
		used := dir
		if _, err := os.Stat(metaPath(dir)); err == nil {
			used = metaPath(dir)
		}
		if info, err := os.Stat(used); err != nil || time.Since(info.ModTime()) < orphanPruneAge {
			continue
		}
		m.removeOrphan(ctx, dir)
	}
	return nil
}
