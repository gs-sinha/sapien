//go:build unix

package gitsrc

import (
	"context"
	"errors"
	"os"
	"syscall"
	"time"

	"github.com/gs-sinha/sapien/internal/errs"
)

// lockFile takes an exclusive flock on path, creating the file if needed,
// and polls until it is free or ctx ends. The kernel releases the lock if
// the holder dies, so a crashed process never leaves a clone locked. The
// file itself is never deleted: removing it while another process waits
// on it would let two holders lock two different files of the same name.
func lockFile(ctx context.Context, path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, errs.Wrap(errs.Internal, err, "opening lock file %s", path)
	}
	fd := int(f.Fd()) //nolint:gosec // a file descriptor always fits in an int.
	for {
		err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() {
				_ = syscall.Flock(fd, syscall.LOCK_UN)
				_ = f.Close()
			}, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			_ = f.Close()
			return nil, errs.Wrap(errs.Internal, err, "locking %s", path)
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, errs.Wrap(errs.Cancelled, ctx.Err(), "waiting for the lock on %s", path)
		case <-time.After(lockPollInterval):
		}
	}
}
