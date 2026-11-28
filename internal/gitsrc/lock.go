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

// lockPollInterval is how often lockFile retries a lock another process
// holds.
const lockPollInterval = 50 * time.Millisecond

// cloneLocks serializes work on each managed clone within this process.
// Each clone directory gets a one-slot channel, so a waiter can give up
// when its context ends.
type cloneLocks struct {
	mu    sync.Mutex
	slots map[string]chan struct{}
}

func newCloneLocks() *cloneLocks {
	return &cloneLocks{slots: map[string]chan struct{}{}}
}

func (l *cloneLocks) slot(dir string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch, ok := l.slots[dir]
	if !ok {
		ch = make(chan struct{}, 1)
		l.slots[dir] = ch
	}
	return ch
}

// lockClone takes the exclusive lock on the managed clone at dir: an
// in-process lock, then a file lock on "<dir>.lock" beside it, so the
// daemon and a CLI running its own engine also take turns. The lock file
// sits outside dir so Remove and a re-clone, which delete dir, never
// delete a lock someone holds. It waits until the lock is free or ctx
// ends, returning errs.Cancelled in the latter case. Call the returned
// func to release it.
func (m *Manager) lockClone(ctx context.Context, dir string) (func(), error) {
	ch := m.locks.slot(dir)
	select {
	case ch <- struct{}{}:
	case <-ctx.Done():
		return nil, errs.Wrap(errs.Cancelled, ctx.Err(), "waiting for the lock on managed clone %s", dir)
	}

	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		<-ch
		return nil, errs.Wrap(errs.Internal, err, "creating cache directory %s", filepath.Dir(dir))
	}
	unlockFile, err := lockFile(ctx, dir+".lock")
	if err != nil {
		<-ch
		return nil, err
	}
	return func() {
		unlockFile()
		<-ch
	}, nil
}

// clearStaleIndexLock removes dir's .git/index.lock when it is older than
// staleIndexLockAge. The caller must hold dir's clone lock. Without this, a
// git killed mid-command (by a timeout before Sapien interrupted instead
// of killing, a crash, or a reboot) makes every later sync of the clone
// fail with "exit status 128" until someone deletes the file by hand.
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
