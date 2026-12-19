// Package sapien is the stable embedding API for Sapien: everything another
// Go module needs to open a workspace, call and run flows, and police the
// outbound API calls a run makes, without importing anything under
// internal/.
//
// The engine and domain types are aliases of Sapien's internal types, so
// their fields and methods are exactly the ones the CLI, HTTP API and MCP
// server use. This package adds the few constructors an embedder needs:
//
//	ws, err := sapien.LoadWorkspace("/srv/work/sapien.workspace.yaml")
//	eng, err := sapien.OpenLocal(ws, sapien.LocalOptions{
//		ReadOnly:    true,
//		DiscardRuns: true,
//		Secrets:     sapien.NewMemorySecretStore(),
//		CallGuard:   myGuard,
//	})
//	run, err := eng.Runner().Call(ctx, sapien.CallRequest{Operation: "svc.op", Env: "prod"})
//
// A CallGuard sees every outbound HTTP request (each flow step and each
// single call) before it is sent and may refuse it or amend its headers.
// The context passed to Runner().RunFlow/RunFlowSource/Call is the one the
// guard receives, so request-scoped values reach it.
package sapien

import (
	"log/slog"

	"github.com/gs-sinha/sapien/internal/engine/local"
	"github.com/gs-sinha/sapien/internal/env"
	"github.com/gs-sinha/sapien/internal/workspace"
)

// NewMemorySecretStore returns an in-memory SecretStore that never touches
// the OS keychain or the disk.
func NewMemorySecretStore() SecretStore { return env.NewMemoryStore() }

// LoadWorkspace loads the workspace described by file (a
// sapien.workspace.yaml path).
func LoadWorkspace(file string) (*Workspace, error) { return workspace.Load(file) }

// LocalOptions configures OpenLocal. The zero value opens a normal,
// writable engine with persisted runs and the default secret chain.
type LocalOptions struct {
	// Watch starts the file watcher (long-lived servers).
	Watch bool
	// ReadOnly refuses every method that writes workspace files, git state,
	// secrets or settings with a PermissionDenied error.
	ReadOnly bool
	// DiscardRuns returns runs to the caller without persisting them.
	DiscardRuns bool
	// DisableUISteps refuses flows that contain a ui (device) step.
	DisableUISteps bool
	// Secrets overrides the default secret chain (which reaches the OS
	// keychain). Servers should supply their own.
	Secrets SecretStore
	// CallGuard checks and amends every outbound call.
	CallGuard CallGuard
	// GitCacheDir is where managed git clones live.
	GitCacheDir string
	// Logger receives diagnostics; nil means slog.Default().
	Logger *slog.Logger
}

// OpenLocal opens an in-process engine over ws. Close it when done.
func OpenLocal(ws *Workspace, opts LocalOptions) (Engine, error) {
	l, err := local.Open(ws, local.Options{
		Watch:          opts.Watch,
		Logger:         opts.Logger,
		Secrets:        opts.Secrets,
		GitCacheDir:    opts.GitCacheDir,
		CallGuard:      opts.CallGuard,
		ReadOnly:       opts.ReadOnly,
		DiscardRuns:    opts.DiscardRuns,
		DisableUISteps: opts.DisableUISteps,
	})
	if err != nil {
		return nil, err
	}
	return l, nil
}
