//go:build !unix

package gitsrc

import "context"

// lockFile is a no-op where flock is unavailable: the in-process lock in
// lockClone still serializes one process's syncs. Sapien is built only for
// Unix today (see .goreleaser.yaml).
func lockFile(context.Context, string) (func(), error) {
	return func() {}, nil
}
