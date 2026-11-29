package gitsrc

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gs-sinha/sapien/internal/errs"
)

// staleIndexLockAge is how old a clone's .git/index.lock must be before
// Sync, holding the clone's lock, treats it as left behind by a git that
// died mid-command and removes it. Every git command Sapien runs in a
// managed clone holds that lock and is bounded by Options.Timeout, so an
// index.lock this old was not created by a live Sapien command.
const staleIndexLockAge = 2 * time.Minute

// lockPollInterval is how often a waiting lock retries one another holder
// has.
const lockPollInterval = 50 * time.Millisecond

// locksDirName is the cache-dir subdirectory holding the lock files: one
// per managed clone ("<clone dir name>.lock") and owners.lock. They live
// outside the clones so deleting or re-cloning a clone never deletes a
// lock someone holds, and in a directory of their own so List and Prune
// never mistake them for clones.
const locksDirName = ".locks"

// keyLocks serializes holders of one lock key within this process. Each
// key gets a one-slot channel, so a waiter can give up when its context
// ends. It is process-wide, not per Manager: the daemon opens one engine,
// and so one Manager, per workspace, all sharing ~/.sapien/repos. (Across
// processes, and across Managers too, the file lock is what excludes.)
type keyLocks struct {
	mu    sync.Mutex
	slots map[string]chan struct{}
}

var processLocks = &keyLocks{slots: map[string]chan struct{}{}}

func (l *keyLocks) slot(key string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch, ok := l.slots[key]
	if !ok {
		ch = make(chan struct{}, 1)
		l.slots[key] = ch
	}
	return ch
}

// lockPath returns the lock file guarding the managed clone at dir.
func (m *Manager) lockPath(dir string) string {
	return filepath.Join(m.cacheDir, locksDirName, filepath.Base(dir)+".lock")
}

// lockClone takes the exclusive lock on the managed clone at dir, waiting
// until it is free or ctx ends (errs.Cancelled). Call the returned func to
// release it. Lock order: a clone's lock before the owners lock (see
// withOwners), never the reverse; a second clone's lock only by
// tryLockClone.
func (m *Manager) lockClone(ctx context.Context, dir string) (func(), error) {
	release, _, err := m.acquire(ctx, m.lockPath(dir), true)
	return release, err
}

// tryLockClone takes dir's lock only if it is free right now. ok is false
// when someone holds it (or it could not be taken).
func (m *Manager) tryLockClone(dir string) (release func(), ok bool) {
	release, ok, err := m.acquire(context.Background(), m.lockPath(dir), false)
	return release, ok && err == nil
}

// acquire takes the in-process slot for path, then the file lock on path.
// With wait false it gives up at once if either is held, returning ok
// false and no error.
func (m *Manager) acquire(ctx context.Context, path string, wait bool) (release func(), ok bool, err error) {
	ch := processLocks.slot(path)
	if wait {
		select {
		case ch <- struct{}{}:
		case <-ctx.Done():
			return nil, false, errs.Wrap(errs.Cancelled, ctx.Err(), "waiting for the lock %s", path)
		}
	} else {
		select {
		case ch <- struct{}{}:
		default:
			return nil, false, nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		<-ch
		return nil, false, errs.Wrap(errs.Internal, err, "creating %s", filepath.Dir(path))
	}
	unlockFile, ok, err := lockFile(ctx, path, wait)
	if err != nil || !ok {
		<-ch
		return nil, false, err
	}
	return func() {
		unlockFile()
		<-ch
	}, true, nil
}

// clearStaleIndexLock removes dir's .git/index.lock when it is older than
// staleIndexLockAge. The caller must hold dir's clone lock. Without this, a
// git that died mid-command (killed, a crash, a reboot) makes every later
// sync of the clone fail with "exit status 128" until someone deletes the
// file by hand.
func (m *Manager) clearStaleIndexLock(dir string) {
	p := filepath.Join(dir, ".git", "index.lock")
	info, err := os.Stat(p)
	if err != nil || time.Since(info.ModTime()) < staleIndexLockAge {
		return
	}
	if err := os.Remove(p); err == nil && m.logger != nil {
		m.logger.Warn("gitsrc: removed a stale git index lock from a managed clone", "path", p, "modified", info.ModTime())
	}
}

// deleteClone removes the managed clone at dir and its lock file. The
// caller holds dir's lock, which stays valid until released: lockFile
// re-checks after locking that the file it locked is still the one at the
// path, so a waiter that opened the deleted file starts over on a new one.
func (m *Manager) deleteClone(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return errs.Wrap(errs.Internal, err, "removing managed clone %s", dir)
	}
	_ = os.Remove(m.lockPath(dir))
	return nil
}
