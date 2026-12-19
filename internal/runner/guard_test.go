package runner

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/errs"
)

type guardCtxKey struct{}

type fakeGuard struct {
	mu        sync.Mutex
	before    func(ctx context.Context, c *Call) error
	beforeN   int
	afterN    int
	lastCall  Call
	lastRes   CallResult
	ctxValues []any
}

func (g *fakeGuard) Before(ctx context.Context, c *Call) error {
	g.mu.Lock()
	g.beforeN++
	g.lastCall = *c
	g.ctxValues = append(g.ctxValues, ctx.Value(guardCtxKey{}))
	g.mu.Unlock()
	if g.before != nil {
		return g.before(ctx, c)
	}
	return nil
}

func (g *fakeGuard) After(_ context.Context, _ *Call, r *CallResult) {
	g.mu.Lock()
	g.afterN++
	g.lastRes = *r
	g.mu.Unlock()
}

type guardServer struct {
	*httptest.Server
	mu      sync.Mutex
	hits    int
	headers http.Header
}

func newGuardServer(t *testing.T, ready func(n int) bool) *guardServer {
	t.Helper()
	gs := &guardServer{}
	gs.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gs.mu.Lock()
		gs.hits++
		n := gs.hits
		gs.headers = r.Header.Clone()
		gs.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ready": ready == nil || ready(n)})
	}))
	t.Cleanup(gs.Close)
	return gs
}

func guardFlow(step domain.Step) *domain.Flow {
	step.ID = "call"
	step.Call = "svc.op"
	step.Input = map[string]any{"id": "1"}
	return &domain.Flow{Version: 1, ID: "guarded", Steps: []domain.Step{step}}
}

func runGuarded(t *testing.T, ctx context.Context, srv *guardServer, g CallGuard, f *domain.Flow) *domain.Run {
	t.Helper()
	op := syntheticOp("svc", anySchemaResponses())
	ops := mapOperations{ops: map[string]*domain.Operation{op.ID: op}}
	run, err := New(ops).Run(ctx, f, nil, Options{
		Env: singleServiceEnv("svc", srv.URL), Sleep: instantSleep, Guard: g, Trigger: "ci",
	})
	require.NoError(t, err)
	return run
}

func TestGuard_BeforeRefusalErrorsStepAndSendsNothing(t *testing.T) {
	srv := newGuardServer(t, nil)
	g := &fakeGuard{before: func(context.Context, *Call) error { return errors.New("nope") }}
	run := runGuarded(t, context.Background(), srv, g, guardFlow(domain.Step{}))

	require.Len(t, run.Steps, 1)
	assert.Equal(t, domain.StepErrored, run.Steps[0].Status)
	require.NotNil(t, run.Steps[0].Error)
	assert.Equal(t, string(errs.PermissionDenied), run.Steps[0].Error.Code)
	assert.Equal(t, 0, srv.hits, "nothing may be sent")
	assert.Equal(t, 0, g.afterN, "After is not called when Before refused")
}

func TestGuard_PermissionDeniedKeptAsIs(t *testing.T) {
	err := errs.New(errs.PermissionDenied, "policy says no")
	assert.Same(t, err, guardDenied(err))
	assert.Equal(t, errs.PermissionDenied, errs.CodeOf(guardDenied(errors.New("x"))))
}

func TestGuard_EditedHeadersAreSent(t *testing.T) {
	srv := newGuardServer(t, nil)
	g := &fakeGuard{before: func(_ context.Context, c *Call) error {
		c.Headers["X-Gateway-User"] = "alice"
		delete(c.Headers, "X-Drop")
		return nil
	}}
	f := guardFlow(domain.Step{Headers: map[string]string{"X-Drop": "secret", "X-Keep": "yes"}})
	run := runGuarded(t, context.Background(), srv, g, f)

	assert.Equal(t, domain.RunPassed, run.Status)
	assert.Equal(t, "alice", srv.headers.Get("X-Gateway-User"))
	assert.Equal(t, "yes", srv.headers.Get("X-Keep"))
	assert.Empty(t, srv.headers.Get("X-Drop"))

	assert.Equal(t, "svc.op", g.lastCall.Operation)
	assert.Equal(t, "svc", g.lastCall.Service)
	assert.Equal(t, "guarded", g.lastCall.FlowID)
	assert.Equal(t, "call", g.lastCall.StepID)
	assert.Equal(t, "ci", g.lastCall.Trigger)
	assert.Equal(t, "GET", g.lastCall.Method)
	assert.NotEmpty(t, g.lastCall.RunID)
	assert.NotEmpty(t, g.lastCall.Env)
}

func TestGuard_AfterReceivesResult(t *testing.T) {
	srv := newGuardServer(t, nil)
	g := &fakeGuard{}
	run := runGuarded(t, context.Background(), srv, g, guardFlow(domain.Step{}))

	assert.Equal(t, domain.RunPassed, run.Status)
	assert.Equal(t, 1, g.beforeN)
	assert.Equal(t, 1, g.afterN)
	assert.Equal(t, 200, g.lastRes.Status)
	assert.Contains(t, string(g.lastRes.Body), "ready")
	assert.NoError(t, g.lastRes.Err)
}

func TestGuard_AfterReceivesTransportError(t *testing.T) {
	srv := newGuardServer(t, nil)
	srv.Close() // connection refused
	g := &fakeGuard{}
	run := runGuarded(t, context.Background(), srv, g, guardFlow(domain.Step{}))

	assert.Equal(t, domain.StepErrored, run.Steps[0].Status)
	assert.Equal(t, 1, g.afterN)
	assert.Error(t, g.lastRes.Err)
}

func TestGuard_PollCallsBeforeOnce(t *testing.T) {
	srv := newGuardServer(t, func(n int) bool { return n >= 3 })
	g := &fakeGuard{}
	f := guardFlow(domain.Step{
		Extract: map[string]string{"ready": "body.ready"},
		Until:   "out.ready == true",
		Poll:    &domain.Poll{Interval: "1ms", Timeout: "10s"},
	})
	run := runGuarded(t, context.Background(), srv, g, f)

	assert.Equal(t, domain.RunPassed, run.Status)
	assert.GreaterOrEqual(t, srv.hits, 3)
	assert.Equal(t, 1, g.beforeN)
	assert.Equal(t, 1, g.afterN)
}

func TestGuard_ContextValueReachesGuard(t *testing.T) {
	srv := newGuardServer(t, nil)
	g := &fakeGuard{}
	ctx := context.WithValue(context.Background(), guardCtxKey{}, "tenant-7")
	runGuarded(t, ctx, srv, g, guardFlow(domain.Step{}))

	require.Len(t, g.ctxValues, 1)
	assert.Equal(t, "tenant-7", g.ctxValues[0])
}
