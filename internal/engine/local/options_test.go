package local

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gs-sinha/sapien/fixtures/logistics/mock"
	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/engine"
	"github.com/gs-sinha/sapien/internal/env"
	"github.com/gs-sinha/sapien/internal/errs"
	"github.com/gs-sinha/sapien/internal/runner"
	"github.com/gs-sinha/sapien/internal/workspace"
)

// openWithOptions is setupEngineWithMock with caller-chosen Options.
func openWithOptions(t *testing.T, opts Options) *Local {
	t.Helper()
	ws, _ := setupWorkspace(t)
	world := mock.NewWorld()
	world.SetTimelineDelay(0)
	orderURL, allocURL, riderURL, _ := mock.StartAll(t, mock.Options{World: world})
	require.NoError(t, workspace.SaveEnvironment(ws, &domain.Environment{
		Version: 1, Name: "test",
		Services: map[string]domain.ServiceEnv{
			"order-service":      {BaseURL: orderURL},
			"allocation-service": {BaseURL: allocURL},
			"rider-service":      {BaseURL: riderURL},
		},
	}))
	if opts.Secrets == nil {
		opts.Secrets = env.NewMemoryStore()
	}
	l, err := Open(ws, opts)
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return l
}

type recordingGuard struct {
	mu    sync.Mutex
	calls []runner.Call
	after int
}

func (g *recordingGuard) Before(_ context.Context, c *runner.Call) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, *c)
	return nil
}
func (g *recordingGuard) After(context.Context, *runner.Call, *runner.CallResult) {
	g.mu.Lock()
	g.after++
	g.mu.Unlock()
}

func TestOptions_CallGuard_SeesCallAndFlowSteps(t *testing.T) {
	g := &recordingGuard{}
	l := openWithOptions(t, Options{CallGuard: g})
	ctx := context.Background()

	_, err := l.Runner().Call(ctx, engine.CallRequest{
		Operation: "rider-service.getRider", Params: map[string]any{"riderId": "R123"}, Env: "test", Trigger: "mcp",
	})
	require.NoError(t, err)
	require.Len(t, g.calls, 1)
	assert.Equal(t, "rider-service.getRider", g.calls[0].Operation)
	assert.Equal(t, "rider-service", g.calls[0].Service)
	assert.Equal(t, "test", g.calls[0].Env)
	assert.Equal(t, "mcp", g.calls[0].Trigger)

	run, err := l.Runner().RunFlowSource(ctx, successFlowYAML, engine.RunOptions{Environment: "test"})
	require.NoError(t, err)
	assert.Equal(t, domain.RunPassed, run.Status)
	assert.Len(t, g.calls, 4)
	assert.Equal(t, 4, g.after)
}

type denyGuard struct{}

func (denyGuard) Before(context.Context, *runner.Call) error {
	return errs.New(errs.PermissionDenied, "no")
}
func (denyGuard) After(context.Context, *runner.Call, *runner.CallResult) {}

func TestOptions_CallGuard_RefusesCall(t *testing.T) {
	l := openWithOptions(t, Options{CallGuard: denyGuard{}})
	run, err := l.Runner().Call(context.Background(), engine.CallRequest{
		Operation: "rider-service.getRider", Params: map[string]any{"riderId": "R123"}, Env: "test",
	})
	require.NoError(t, err)
	assert.Equal(t, domain.RunErrored, run.Status)
	assert.Equal(t, string(errs.PermissionDenied), run.Steps[0].Error.Code)
}

func TestOptions_ReadOnly(t *testing.T) {
	l := openWithOptions(t, Options{ReadOnly: true})
	ctx := context.Background()

	denied := func(t *testing.T, err error) {
		t.Helper()
		require.Error(t, err)
		assert.Equal(t, errs.PermissionDenied, errs.CodeOf(err))
		assert.Contains(t, err.Error(), "workspace is read-only")
	}

	t.Run("service add", func(t *testing.T) {
		_, err := l.Services().Add(ctx, "x", domain.Source{Kind: domain.SourceLocal, Path: t.TempDir()})
		denied(t, err)
	})
	t.Run("flow create", func(t *testing.T) {
		_, err := l.Flows().Create(ctx, successFlowYAML, "")
		denied(t, err)
	})
	t.Run("memory create", func(t *testing.T) {
		_, err := l.Memories().Create(ctx, qcomMemory())
		denied(t, err)
	})
	t.Run("example create", func(t *testing.T) {
		_, err := l.Examples().Create(ctx, validCreateOrderExample("ro-example"))
		denied(t, err)
	})
	t.Run("env set secret", func(t *testing.T) {
		denied(t, l.Envs().SetSecret(ctx, "K", "v"))
		denied(t, l.Envs().SetDefault(ctx, "test"))
		denied(t, l.Envs().DeleteSecret(ctx, "K"))
	})
	t.Run("repo commit", func(t *testing.T) {
		_, err := l.Repo().Commit(ctx, []string{"a"}, "m")
		denied(t, err)
	})
	t.Run("settings put", func(t *testing.T) {
		_, err := l.Settings().PutSemantic(ctx, engine.SemanticPutRequest{})
		denied(t, err)
	})

	// Reads, Sync and runs stay allowed.
	svcs, err := l.Services().List(ctx)
	require.NoError(t, err)
	assert.Len(t, svcs, 3)
	_, err = l.Services().Sync(ctx, "")
	require.NoError(t, err)
	require.NoError(t, l.Services().Reindex(ctx))
	_, err = l.Envs().ListSecrets(ctx)
	require.NoError(t, err)
	run, err := l.Runner().Call(ctx, engine.CallRequest{
		Operation: "rider-service.getRider", Params: map[string]any{"riderId": "R123"}, Env: "test",
	})
	require.NoError(t, err)
	assert.Equal(t, domain.RunPassed, run.Status)
}

func TestOptions_DiscardRuns(t *testing.T) {
	l := openWithOptions(t, Options{DiscardRuns: true})
	ctx := context.Background()

	run, err := l.Runner().Call(ctx, engine.CallRequest{
		Operation: "rider-service.getRider", Params: map[string]any{"riderId": "R123"}, Env: "test",
	})
	require.NoError(t, err)
	assert.Equal(t, domain.RunPassed, run.Status)
	assert.NotEmpty(t, run.ID)
	require.Len(t, run.Steps, 1)

	run2, err := l.Runner().RunFlowSource(ctx, successFlowYAML, engine.RunOptions{Environment: "test"})
	require.NoError(t, err)
	assert.Equal(t, domain.RunPassed, run2.Status)
	assert.Len(t, run2.Steps, 3)

	list, err := l.Runs().List(ctx, domain.RunFilter{})
	require.NoError(t, err)
	assert.Empty(t, list)
	_, err = l.Runs().Get(ctx, run.ID)
	assert.Error(t, err)
}

const uiFlowYAML = `version: 1
id: has-ui
steps:
  - id: login
    ui:
      app: rider
      actions:
        - launch: {clear_state: true}
`

func TestOptions_DisableUISteps(t *testing.T) {
	l := openWithOptions(t, Options{DisableUISteps: true})
	_, err := l.Runner().RunFlowSource(context.Background(), uiFlowYAML, engine.RunOptions{Environment: "test"})
	require.Error(t, err)
	assert.Equal(t, errs.Invalid, errs.CodeOf(err))
	assert.Contains(t, err.Error(), "ui steps are disabled on this server")

	// An HTTP-only flow still runs.
	run, err := l.Runner().RunFlowSource(context.Background(), successFlowYAML, engine.RunOptions{Environment: "test"})
	require.NoError(t, err)
	assert.Equal(t, domain.RunPassed, run.Status)
}
