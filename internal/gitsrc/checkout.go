package gitsrc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/errs"
)

// metaFileName is the small marker file Manager writes into every managed
// clone, recording the information List needs without re-deriving it from
// the workspace. It is untracked by git, so `git reset --hard` and
// sparse-checkout never touch it.
const metaFileName = "sapien.json"

// Checkout is a resolved, on-disk managed clone of one git source.
type Checkout struct {
	Dir        string // absolute; the repository root (<CacheDir>/<hash>-<slug>)
	PackageDir string // absolute; Dir/Subdir -- the API package root
	Commit     string // resolved commit sha at HEAD
	Ref        string // the ref actually checked out: branch, tag, or commit
	URL        string
	Subdir     string
}

// repoMeta is the JSON shape of sapien.json.
type repoMeta struct {
	URL    string `json:"url"`
	Ref    string `json:"ref"`
	Subdir string `json:"subdir"`
}

// Ensure resolves src to a Checkout, cloning it first if the managed clone
// does not exist yet. An existing clone is never fetched or re-checked-out
// here -- it is simply resolved (dir, current commit, recorded ref/subdir);
// use Sync to bring it up to date. src.Subdir defaults to "api"; src.Ref
// defaults to the remote's default branch, resolved once at clone time (or,
// for a clone predating Sapien, on first Ensure) and remembered afterward.
// It holds the clone's lock throughout (see lockClone).
func (m *Manager) Ensure(ctx context.Context, src domain.Source) (*Checkout, error) {
	subdir, err := validateGitSource(src)
	if err != nil {
		return nil, err
	}

	dir := m.DirFor(src)
	unlock, err := m.lockClone(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer unlock()

	co, _, err := m.ensureLocked(ctx, src, dir, subdir)
	return co, err
}

// ensureLocked is Ensure for a caller already holding dir's clone lock.
// When dir holds no clone it puts one there: src.Owner's own clone from
// before its ref or subdir changed (relocate), else a matching clone from
// the url-keyed layout of releases up to 1.5.0 (adoptLegacy), else a fresh
// clone. reused reports one of the first two, which have not been fetched
// for src yet.
func (m *Manager) ensureLocked(ctx context.Context, src domain.Source, dir, subdir string) (co *Checkout, reused bool, err error) {
	placed := !isGitRepo(dir)
	if placed {
		switch {
		case m.relocate(ctx, src, dir), m.adoptLegacy(ctx, src, dir, subdir):
			reused = true
			m.clearStaleIndexLock(dir)
			if _, err := m.run(ctx, dir, "sparse-checkout", "set", subdir); err != nil {
				return nil, false, withDetail(err, "url", src.URL)
			}
		default:
			if err := m.clone(ctx, src.URL, dir, subdir); err != nil {
				return nil, false, err
			}
		}
	}

	ref := src.Ref
	if ref == "" && !placed {
		// Only a clone this Source has used before remembers its default
		// branch; a moved or adopted one may record another service's ref.
		if meta, ok := readMeta(dir); ok && meta.Ref != "" {
			ref = meta.Ref
		}
	}
	if ref == "" {
		resolved, err := m.resolveDefaultRef(ctx, dir, src.URL)
		if err != nil {
			return nil, false, err
		}
		ref = resolved
	}

	if placed {
		err := m.checkoutRef(ctx, dir, ref)
		if err != nil && reused {
			// A moved or adopted clone last fetched for another ref and
			// may not know this one (a branch pushed since): fetch once,
			// as cloning afresh would have.
			if _, ferr := m.run(ctx, dir, "fetch", "--prune", "origin"); ferr == nil {
				err = m.checkoutRef(ctx, dir, ref)
			}
		}
		if err != nil {
			return nil, false, withDetail(err, "url", src.URL)
		}
	}

	commit, err := m.currentCommit(ctx, dir)
	if err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	}

	if err := writeMeta(dir, repoMeta{URL: src.URL, Ref: ref, Subdir: subdir}); err != nil {
		return nil, false, err
	}
	m.claimBestEffort(ctx, dir, src)

	return &Checkout{
		Dir:        dir,
		PackageDir: filepath.Join(dir, subdir),
		Commit:     commit,
		Ref:        ref,
		URL:        src.URL,
		Subdir:     subdir,
	}, reused, nil
}

// claimBestEffort is claim, logging instead of failing: a clone that
// resolved is usable whether or not its ownership was recorded.
func (m *Manager) claimBestEffort(ctx context.Context, dir string, src domain.Source) {
	if err := m.claim(ctx, dir, src); err != nil && m.logger != nil {
		m.logger.Warn("gitsrc: recording a managed clone's owner failed", "dir", dir, "err", err)
	}
}

// checkoutRef puts dir's HEAD on ref: for a branch, a local branch reset
// to origin's tip (so a clone that was on another branch, or whose local
// branch fell behind, is put right); for a tag or commit, a detached HEAD.
func (m *Manager) checkoutRef(ctx context.Context, dir, ref string) error {
	if m.isBranch(ctx, dir, ref) {
		_, err := m.run(ctx, dir, "checkout", "-B", ref, "origin/"+ref)
		return err
	}
	_, err := m.run(ctx, dir, "checkout", ref)
	return err
}

// Sync fetches src's remote and updates the managed clone to its configured
// ref (PLAN §18): a branch is reset hard to origin/<ref>; a tag or commit is
// checked out directly. It clones first (via Ensure) if the managed clone
// does not exist yet, which always reports changed=true. Otherwise changed
// reports whether the resolved commit moved. A clone with modified tracked
// files is never reset: Sync fails with errs.ServiceSource and leaves the
// modifications in place (see the guard below). It holds the clone's lock
// throughout (see lockClone), so two syncs of one clone never interleave
// their git commands.
func (m *Manager) Sync(ctx context.Context, src domain.Source) (*Checkout, bool, error) {
	subdir, err := validateGitSource(src)
	if err != nil {
		return nil, false, err
	}

	dir := m.DirFor(src)
	unlock, err := m.lockClone(ctx, dir)
	if err != nil {
		return nil, false, err
	}
	defer unlock()

	reused := false
	if !isGitRepo(dir) {
		co, r, err := m.ensureLocked(ctx, src, dir, subdir)
		if err != nil {
			return nil, false, err
		}
		if !r {
			return co, true, nil
		}
		// A moved or adopted clone: fetch and reset it like any other.
		reused = true
	}

	m.clearStaleIndexLock(dir)

	before, err := m.currentCommit(ctx, dir)
	if err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	}

	if _, err := m.run(ctx, dir, "fetch", "--prune", "origin"); err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	}

	// Nothing may be written into a managed clone: the locators refuse
	// service-scoped writes for git sources, and a bound checkout is where
	// edits belong (PLAN §7b). This guard is the insurance behind that
	// rule. An editor opened on the cache path, or an agent built before
	// the rule existed, can still put work here, and the reset below would
	// erase it without a trace; refusing keeps the work and turns it into a
	// visible sync error that says where it should have gone. Untracked
	// files are not modifications (sapien.json lives here), and the check
	// runs before sparse-checkout can touch the tree.
	if dirty, err := m.run(ctx, dir, "status", "--porcelain", "--untracked-files=no"); err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	} else if files := nonEmptyLines(dirty); len(files) > 0 {
		return nil, false, errs.New(errs.ServiceSource, "managed clone at %s has local modifications; refusing to reset", dir).
			WithDetail("url", src.URL).
			WithDetail("dir", dir).
			WithDetail("files", files).
			WithHint("this clone is a cache that Sapien resets on every sync; move the edits to a checkout of your own and read the service from it with `sapien service bind <name> <path>`, or discard them with `git -C " + dir + " checkout -- .`")
	}

	// Keep sparse-checkout in sync in case the clone was made, or adopted
	// from the old url-keyed layout, with another subdir. DirFor keys on
	// the subdir, so this is normally a no-op.
	if _, err := m.run(ctx, dir, "sparse-checkout", "set", subdir); err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	}

	ref := src.Ref
	if ref == "" {
		if meta, ok := readMeta(dir); ok && meta.Ref != "" {
			ref = meta.Ref
		} else {
			resolved, err := m.resolveDefaultRef(ctx, dir, src.URL)
			if err != nil {
				return nil, false, err
			}
			ref = resolved
		}
	}

	if m.isBranch(ctx, dir, ref) && !reused {
		if _, err := m.run(ctx, dir, "reset", "--hard", "origin/"+ref); err != nil {
			return nil, false, withDetail(err, "url", src.URL)
		}
	} else if err := m.checkoutRef(ctx, dir, ref); err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	}

	after, err := m.currentCommit(ctx, dir)
	if err != nil {
		return nil, false, withDetail(err, "url", src.URL)
	}

	if err := writeMeta(dir, repoMeta{URL: src.URL, Ref: ref, Subdir: subdir}); err != nil {
		return nil, false, err
	}
	m.claimBestEffort(ctx, dir, src)

	return &Checkout{
		Dir:        dir,
		PackageDir: filepath.Join(dir, subdir),
		Commit:     after,
		Ref:        ref,
		URL:        src.URL,
		Subdir:     subdir,
	}, reused || before != after, nil
}

// Remove lets go of the managed clone for src (DirFor(src)): it drops
// src.Owner from the clone's owners and deletes the clone, with its lock
// file, once no service owns it -- in this workspace or any other sharing
// the cache. It waits for any sync of the clone to finish first. Removing
// a clone that does not exist is not an error.
func (m *Manager) Remove(src domain.Source) error {
	ctx := context.Background()
	dir := m.DirFor(src)
	unlock, err := m.lockClone(ctx, dir)
	if err != nil {
		return err
	}
	defer unlock()

	base := filepath.Base(dir)
	remaining := 0
	if err := m.withOwners(ctx, func(clones map[string][]domain.SourceOwner) bool {
		owners, had := clones[base]
		if i := slices.Index(owners, src.Owner); i >= 0 && !src.Owner.IsZero() {
			owners = slices.Delete(owners, i, i+1)
		}
		remaining = len(owners)
		if remaining > 0 {
			clones[base] = owners
			return true
		}
		delete(clones, base)
		return had
	}); err != nil {
		return err
	}
	if remaining > 0 {
		return nil
	}
	return m.deleteClone(dir)
}

// List scans CacheDir for managed clones, reading each one's sapien.json
// and current commit. Entries that cannot be read (a directory without a
// sapien.json, or one whose commit cannot be resolved) are skipped rather
// than failing the whole listing, since List is meant to survive a partially
// cleaned-up cache. Results are sorted by URL. A missing CacheDir yields
// (nil, nil), not an error.
func (m *Manager) List() ([]Checkout, error) {
	entries, err := os.ReadDir(m.cacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errs.Wrap(errs.Internal, err, "scanning %s", m.cacheDir)
	}

	out := make([]Checkout, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(m.cacheDir, e.Name())

		meta, ok := readMeta(dir)
		if !ok {
			continue
		}
		commit, err := m.currentCommit(context.Background(), dir)
		if err != nil {
			continue
		}

		out = append(out, Checkout{
			Dir:        dir,
			PackageDir: filepath.Join(dir, meta.Subdir),
			Commit:     commit,
			Ref:        meta.Ref,
			URL:        meta.URL,
			Subdir:     meta.Subdir,
		})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return out, nil
}

// validateGitSource checks that src is usable by Ensure/Sync and returns
// its effective subdirectory (src.Subdir, defaulting to "api").
func validateGitSource(src domain.Source) (string, error) {
	if src.Kind != domain.SourceGit {
		return "", errs.New(errs.Invalid, "gitsrc: only git sources are supported, got %q", src.Kind)
	}
	if src.URL == "" {
		return "", errs.New(errs.ServiceSource, "git source has an empty url")
	}
	if !IsGitURL(src.URL) {
		return "", errs.New(errs.ServiceSource, "not a git url: %s", src.URL).
			WithDetail("url", src.URL).
			WithHint("git sources must be an SSH, HTTPS, git://, or file:// URL")
	}
	return normalizeSubdir(src.Subdir), nil
}

// adoptLegacy moves the clone that releases up to 1.5.0 kept for src
// (legacyDirFor) to dir, when it holds exactly src's package: same url,
// same subdir, and the same ref. A Source with no ref follows the remote's
// default branch, so it adopts the clone only if the ref recorded there is
// that default branch: in 1.5.0 a no-ref service shared its clone with
// services of other refs from the same repo, and sapien.json recorded
// whichever ref synced last, which the no-ref service would then keep
// reading back. It reports whether dir now holds a clone; the caller sets
// its sparse-checkout and checks out the ref. A clone that does not match
// is left for whichever Source does; anything that goes wrong just means a
// fresh clone. The caller holds dir's clone lock.
func (m *Manager) adoptLegacy(ctx context.Context, src domain.Source, dir, subdir string) bool {
	legacy := m.legacyDirFor(src)
	if legacy == dir || !isGitRepo(legacy) {
		return false
	}
	meta, ok := readMeta(legacy)
	if !ok || meta.URL != src.URL || normalizeSubdir(meta.Subdir) != subdir || meta.Ref == "" {
		return false
	}
	if src.Ref != "" && meta.Ref != src.Ref {
		return false
	}
	if src.Ref == "" {
		// The default branch as of the legacy clone's last fetch, from its
		// own origin/HEAD: no network call. Without one, do not guess.
		out, err := m.run(ctx, legacy, "symbolic-ref", "refs/remotes/origin/HEAD")
		if err != nil || strings.TrimPrefix(strings.TrimSpace(out), "refs/remotes/origin/") != meta.Ref {
			return false
		}
	}
	if err := os.Rename(legacy, dir); err != nil {
		return false
	}
	if m.logger != nil {
		m.logger.Info("gitsrc: moved a managed clone to its per-subdir directory", "from", legacy, "to", dir)
	}
	return true
}

// clone creates a fresh, blobless, checkout-less clone of url at dir, then
// configures cone-mode sparse-checkout limited to subdir. It does not check
// out any ref; the caller does that once the ref is known.
func (m *Manager) clone(ctx context.Context, url, dir, subdir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return errs.Wrap(errs.Internal, err, "creating cache directory %s", filepath.Dir(dir))
	}
	// Best-effort cleanup of a partial clone left by an earlier failed attempt.
	_ = os.RemoveAll(dir)

	if _, err := m.run(ctx, "", "clone", "--filter=blob:none", "--no-checkout", "--", url, dir); err != nil {
		_ = os.RemoveAll(dir)
		return withDetail(err, "url", url)
	}
	if _, err := m.run(ctx, dir, "sparse-checkout", "init", "--cone"); err != nil {
		return withDetail(err, "url", url)
	}
	if _, err := m.run(ctx, dir, "sparse-checkout", "set", subdir); err != nil {
		return withDetail(err, "url", url)
	}
	return nil
}

// resolveDefaultRef determines the remote's default branch: first via the
// origin/HEAD symbolic ref set by clone's initial fetch, falling back to
// `ls-remote --symref` (for a clone predating Sapien, or one where that
// tracking ref is missing for some other reason).
func (m *Manager) resolveDefaultRef(ctx context.Context, dir, url string) (string, error) {
	out, err := m.run(ctx, dir, "symbolic-ref", "refs/remotes/origin/HEAD")
	if err == nil {
		if ref := strings.TrimPrefix(strings.TrimSpace(out), "refs/remotes/origin/"); ref != "" {
			return ref, nil
		}
	}

	out, err = m.run(ctx, "", "ls-remote", "--symref", "--", url, "HEAD")
	if err != nil {
		return "", withDetail(err, "url", url)
	}
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "ref:") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			return strings.TrimPrefix(fields[1], "refs/heads/"), nil
		}
	}

	return "", errs.New(errs.ServiceSource, "could not determine the default branch for %s", url).
		WithDetail("url", url).
		WithHint("set an explicit `ref` in the workspace file")
}

// currentCommit returns the commit sha HEAD resolves to in dir.
func (m *Manager) currentCommit(ctx context.Context, dir string) (string, error) {
	out, err := m.run(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// isBranch reports whether ref names a branch that origin has (i.e.
// refs/remotes/origin/<ref> exists), as opposed to a tag or a raw commit.
func (m *Manager) isBranch(ctx context.Context, dir, ref string) bool {
	_, err := m.run(ctx, dir, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+ref)
	return err == nil
}

// isGitRepo reports whether dir looks like an existing git working tree.
func isGitRepo(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil && (info.IsDir() || info.Mode().IsRegular())
}

func metaPath(dir string) string { return filepath.Join(dir, metaFileName) }

// readMeta reads dir's sapien.json. ok is false if it is absent or unreadable.
func readMeta(dir string) (repoMeta, bool) {
	data, err := os.ReadFile(metaPath(dir))
	if err != nil {
		return repoMeta{}, false
	}
	var meta repoMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return repoMeta{}, false
	}
	return meta, true
}

// writeMeta writes dir's sapien.json.
func writeMeta(dir string, meta repoMeta) error {
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return errs.Wrap(errs.Internal, err, "encoding %s", metaFileName)
	}
	if err := os.WriteFile(metaPath(dir), data, 0o644); err != nil {
		return errs.Wrap(errs.Internal, err, "writing %s", metaPath(dir))
	}
	return nil
}

// LastFetch reports when the managed clone at dir last fetched from its
// remote. Git records no fetch timestamp of its own, so this uses
// FETCH_HEAD's modification time, which every fetch rewrites.
//
// ok is false when the clone has never fetched since it was created: a
// clone made by Ensure stays in that state until something calls Sync, so
// its view of the remote is frozen at clone time. That distinction is what
// makes "no API package found" diagnosable -- a package pushed after the
// clone was made is invisible to it, and no amount of retrying changes
// that (see Builder.Build's error).
func LastFetch(dir string) (time.Time, bool) {
	info, err := os.Stat(filepath.Join(dir, ".git", "FETCH_HEAD"))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

// ClonedAt reports when the managed clone at dir was created, using the
// birth of its .git directory. Used only to describe a clone in an error.
func ClonedAt(dir string) (time.Time, bool) {
	info, err := os.Stat(filepath.Join(dir, ".git"))
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}
