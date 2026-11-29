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

// lockFile takes an exclusive flock on path, creating the file if needed.
// With wait it polls until the lock is free or ctx ends; without, it tries
// once and reports ok false if someone holds it. The kernel releases the
// lock if the holder dies, so a crashed process never leaves a clone
// locked. A holder may delete the file (deleteClone): after locking, this
// checks that path still names the file it locked, and starts over if
// not, so two holders can never lock two different files of one name.
func lockFile(ctx context.Context, path string, wait bool) (release func(), ok bool, err error) {
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return nil, false, errs.Wrap(errs.Internal, err, "opening lock file %s", path)
		}
		fd := int(f.Fd()) //nolint:gosec // a file descriptor always fits in an int.

		locked := false
		for !locked {
			err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
			switch {
			case err == nil:
				locked = true
			case errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR):
				if !wait {
					_ = f.Close()
					return nil, false, nil
				}
				select {
				case <-ctx.Done():
					_ = f.Close()
					return nil, false, errs.Wrap(errs.Cancelled, ctx.Err(), "waiting for the lock %s", path)
				case <-time.After(lockPollInterval):
				}
			default:
				_ = f.Close()
				return nil, false, errs.Wrap(errs.Internal, err, "locking %s", path)
			}
		}

		held, herr := f.Stat()
		now, nerr := os.Stat(path)
		if herr == nil && nerr == nil && os.SameFile(held, now) {
			return func() {
				_ = syscall.Flock(fd, syscall.LOCK_UN)
				_ = f.Close()
			}, true, nil
		}
		// The previous holder deleted the file while we waited on it.
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		_ = f.Close()
	}
}
