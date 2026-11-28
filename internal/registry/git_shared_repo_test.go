package registry_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/registry"
)

// pushPackages clones bareDir, copies each source directory into the repo
// at its subdir (repo-relative path -> fixture directory), commits, and
// pushes. It returns the resulting commit sha.
func pushPackages(t *testing.T, bareDir string, env []string, pkgs map[string]string, msg string) string {
	t.Helper()
	work := t.TempDir()
	runGit(t, "", env, "clone", bareDir, work)
	for subdir, srcDir := range pkgs {
		copyDir(t, srcDir, filepath.Join(work, filepath.FromSlash(subdir)))
	}
	runGit(t, work, env, "add", "-A")
	runGit(t, work, env, "-c", "user.name=Sapien Test", "-c", "user.email=test@sapien.dev", "commit", "-m", msg)
	runGit(t, work, env, "push", "origin", "HEAD")
	return runGit(t, work, env, "rev-parse", "HEAD")
}

// monorepoWorkspace pushes two packages into one repository, at api/auth
// and api/org, and returns a workspace registering each as its own service
// from that repository and ref -- the shape of `sapien service add <url>
// --ref main --subdir api/<x>` run twice.
func monorepoWorkspace(t *testing.T, env []string) (*domain.Workspace, string) {
	t.Helper()
	bareDir, url := newBareRepo(t, env)
	sha := pushPackages(t, bareDir, env, map[string]string{
		"api/auth": filepath.Join(fixturesRoot(t), "order-service", "api"),
		"api/org":  filepath.Join(fixturesRoot(t), "allocation-service", "api"),
	}, "seed two packages")

	ws := &domain.Workspace{Version: 1, Name: "w", Dir: t.TempDir()}
	ws.Services = []domain.ServiceRef{
		{Name: "settings-auth", Source: domain.Source{Kind: domain.SourceGit, URL: url, Ref: "main", Subdir: "api/auth"}},
		{Name: "settings-org", Source: domain.Source{Kind: domain.SourceGit, URL: url, Ref: "main", Subdir: "api/org"}},
	}
	return ws, sha
}

// TestSyncer_SharedRepo_DifferentSubdirs_BothResolve is the regression test
// for services registered from one repository and ref with different
// subdirs. They used to share one managed clone, keyed on the URL alone,
// and each sync narrowed its sparse-checkout to its own subdir: after
// syncing both, or a full sync, or a daemon restart (which rebuilds from
// the clone on disk), only the last-synced service resolved and every other
// one failed with "no API package found under .../api/<x>".
func TestSyncer_SharedRepo_DifferentSubdirs_BothResolve(t *testing.T) {
	env := hermeticGitEnv(t)
	ws, sha := monorepoWorkspace(t, env)
	m := gitManager(t, env)
	ctx := context.Background()

	idx := &fakeIndexer{}
	s := registry.NewSyncer(ws, idx, nil).WithGit(m)

	// One at a time, as `sapien service add` registers them.
	for _, name := range []string{"settings-auth", "settings-org"} {
		svc, err := s.SyncOne(ctx, name)
		require.NoError(t, err, name)
		assert.Equal(t, domain.SyncOK, svc.Status, name)
		assert.Equal(t, sha, svc.Commit, name)
	}

	// A full sync: each service in turn fetches and resets its clone.
	all, err := s.SyncAll(ctx)
	require.NoError(t, err)
	require.Len(t, all, 2)
	for _, svc := range all {
		assert.Equal(t, domain.SyncOK, svc.Status, "%s: %s", svc.Name, svc.Error)
		assert.Greater(t, svc.OperationCount, 0, svc.Name)
	}

	// A daemon restart: a fresh Syncer rebuilds each service from the clone
	// already on disk, without fetching.
	restarted := registry.NewSyncer(ws, &fakeIndexer{}, nil).WithGit(m)
	for _, name := range []string{"settings-auth", "settings-org"} {
		svc, err := restarted.SyncOneFromDisk(ctx, name)
		require.NoError(t, err, name)
		assert.Equal(t, domain.SyncOK, svc.Status, "%s: %s", name, svc.Error)
	}

	// Each service has its own clone, holding its own package.
	auth := m.DirFor(ws.Services[0].Source)
	org := m.DirFor(ws.Services[1].Source)
	assert.NotEqual(t, auth, org)
	assert.FileExists(t, filepath.Join(auth, "api", "auth", "openapi.yaml"))
	assert.FileExists(t, filepath.Join(org, "api", "org", "openapi.yaml"))

	assert.Empty(t, idx.errored, "no service may have been marked as errored")
}

// TestSyncer_SharedRepo_ConcurrentSyncs: the daemon's startup or periodic
// full sync running beside a user's sync of one service must not race on
// any clone. Run under -race (make test).
func TestSyncer_SharedRepo_ConcurrentSyncs(t *testing.T) {
	env := hermeticGitEnv(t)
	ws, _ := monorepoWorkspace(t, env)
	m := gitManager(t, env)
	ctx := context.Background()

	s := registry.NewSyncer(ws, &fakeIndexer{}, nil).WithGit(m)

	var wg sync.WaitGroup
	results := make(chan domain.Service, 16)
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			all, _ := s.SyncAll(ctx)
			for _, svc := range all {
				results <- svc
			}
		}()
	}
	for _, name := range []string{"settings-auth", "settings-org"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			svc, _ := s.SyncOne(ctx, name)
			if svc != nil {
				results <- *svc
			}
		}()
	}
	wg.Wait()
	close(results)

	n := 0
	for svc := range results {
		n++
		assert.Equal(t, domain.SyncOK, svc.Status, "%s: %s", svc.Name, svc.Error)
	}
	assert.Equal(t, 8, n)
}

// TestSyncer_Remove_SharedRepo_KeepsOtherSubdirsClone: removing one of two
// services registered from one repository deletes only its own clone.
func TestSyncer_Remove_SharedRepo_KeepsOtherSubdirsClone(t *testing.T) {
	env := hermeticGitEnv(t)
	ws, _ := monorepoWorkspace(t, env)
	m := gitManager(t, env)
	ctx := context.Background()

	s := registry.NewSyncer(ws, &fakeIndexer{}, nil).WithGit(m)
	_, err := s.SyncAll(ctx)
	require.NoError(t, err)

	authDir := m.DirFor(ws.Services[0].Source)
	orgDir := m.DirFor(ws.Services[1].Source)
	require.DirExists(t, authDir)
	require.DirExists(t, orgDir)

	ws.Services = ws.Services[1:] // settings-auth dropped from the workspace file
	require.NoError(t, s.Remove(ctx, "settings-auth"))

	_, statErr := os.Stat(authDir)
	assert.True(t, os.IsNotExist(statErr), "the removed service's clone must be deleted")
	assert.FileExists(t, filepath.Join(orgDir, "api", "org", "openapi.yaml"))

	svc, err := s.SyncOneFromDisk(ctx, "settings-org")
	require.NoError(t, err)
	assert.Equal(t, domain.SyncOK, svc.Status)
}
