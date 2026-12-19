package sapien_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gs-sinha/sapien/pkg/sapien"
)

const petOpenAPI = `openapi: 3.1.0
info:
  title: Pet Service
  version: "1.0.0"
paths:
  /pets/{petId}:
    get:
      operationId: getPet
      parameters:
        - name: petId
          in: path
          required: true
          schema: { type: string }
      responses:
        '200':
          description: The pet
          content:
            application/json:
              schema:
                type: object
                properties:
                  id: { type: string }
`

const petServiceYAML = `version: 1
name: pet-service
description: Pets.
contracts: [openapi.yaml]
`

type tenantKey struct{}

type testGuard struct {
	mu     sync.Mutex
	before []sapien.Call
	after  []sapien.CallResult
	tenant any
}

func (g *testGuard) Before(ctx context.Context, c *sapien.Call) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.before = append(g.before, *c)
	g.tenant = ctx.Value(tenantKey{})
	c.Headers["X-Gateway-Identity"] = "agent-7"
	return nil
}

func (g *testGuard) After(_ context.Context, _ *sapien.Call, r *sapien.CallResult) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.after = append(g.after, *r)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func TestEmbed_OpenLocalCallWithGuard(t *testing.T) {
	t.Setenv("SAPIEN_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))

	var mu sync.Mutex
	var gotIdentity string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotIdentity = r.Header.Get("X-Gateway-Identity")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"p1"}`)
	}))
	defer srv.Close()

	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "sapien.workspace.yaml"), `version: 1
name: embed
default_environment: test
services:
  - name: pet-service
    source: { type: local, path: pets }
`)
	writeFile(t, filepath.Join(dir, "pets", "api", "service.yaml"), petServiceYAML)
	writeFile(t, filepath.Join(dir, "pets", "api", "openapi.yaml"), petOpenAPI)
	writeFile(t, filepath.Join(dir, "environments", "test.yaml"), fmt.Sprintf(`version: 1
name: test
services:
  pet-service: { base_url: %s }
`, srv.URL))

	ws, err := sapien.LoadWorkspace(filepath.Join(dir, "sapien.workspace.yaml"))
	require.NoError(t, err)

	g := &testGuard{}
	eng, err := sapien.OpenLocal(ws, sapien.LocalOptions{
		Secrets:     sapien.NewMemorySecretStore(),
		CallGuard:   g,
		ReadOnly:    true,
		DiscardRuns: true,
		GitCacheDir: t.TempDir(),
	})
	require.NoError(t, err)
	defer eng.Close()

	ctx := context.WithValue(context.Background(), tenantKey{}, "acme")
	run, err := eng.Runner().Call(ctx, sapien.CallRequest{
		Operation: "pet-service.getPet",
		Params:    map[string]any{"petId": "p1"},
		Env:       "test",
		Trigger:   "mcp",
	})
	require.NoError(t, err)
	require.NotNil(t, run)
	assert.Equal(t, sapien.RunPassed, run.Status)

	require.Len(t, g.before, 1)
	assert.Equal(t, "pet-service.getPet", g.before[0].Operation)
	assert.Equal(t, "pet-service", g.before[0].Service)
	assert.Equal(t, "GET", g.before[0].Method)
	assert.Equal(t, srv.URL+"/pets/p1", g.before[0].URL)
	assert.Equal(t, "acme", g.tenant)
	require.Len(t, g.after, 1)
	assert.Equal(t, 200, g.after[0].Status)

	mu.Lock()
	assert.Equal(t, "agent-7", gotIdentity)
	mu.Unlock()

	// ReadOnly and DiscardRuns took effect, and error codes are usable.
	err = eng.Envs().SetSecret(ctx, "K", "v")
	assert.Equal(t, sapien.PermissionDenied, sapien.CodeOf(err))
	runs, err := eng.Runs().List(ctx, sapien.RunFilter{})
	require.NoError(t, err)
	assert.Empty(t, runs)
}
