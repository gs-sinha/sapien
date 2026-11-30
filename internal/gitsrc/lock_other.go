//go:build !unix

package gitsrc

import "context"

// lockFile is a no-op where flock is unavailable: the in-process lock in
// acquire still serializes one process's syncs. Sapien is built only for
// Unix today (see .goreleaser.yaml).
func lockFile(context.Context, string, bool) (func(), bool, error) {
	return func() {}, true, nil
}
