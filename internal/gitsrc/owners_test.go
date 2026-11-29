package gitsrc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gs-sinha/sapien/internal/domain"
)

// testWorkspaceDir returns a directory that looks like a workspace to
// Prune (it holds a workspace file).
func testWorkspaceDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, domain.WorkspaceFileName), []byte("version: 1\nname: w\n"), 0o644))
	return dir
}

func ownedSource(url, ref, subdir string, owner domain.SourceOwner) domain.Source {
	return domain.Source{Kind: domain.SourceGit, URL: url, Ref: ref, Subdir: subdir, Owner: owner}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// markClone drops a file into dir's .git, which no clone of the repository
// would have: it tells a moved clone from a fresh one.
func markClone(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, ".git", "sapien-test-marker")
	require.NoError(t, os.WriteFile(p, []byte("x"), 0o644))
	return p
}

// layOutLegacyClone builds what 1.5.0 left at legacyDirFor(src): one clone
// checked out at checkedOut, with sapien.json recording recordedRef and
// subdir.
func layOutLegacyClone(t *testing.T, m *Manager, src domain.Source, checkedOut, recordedRef, subdir string) string {
	t.Helper()
	ctx := context.Background()
	legacy := m.legacyDirFor(src)
	require.NoError(t, m.clone(ctx, src.URL, legacy, subdir))
	_, err := m.run(ctx, legacy, "checkout", checkedOut)
	require.NoError(t, err)
	require.NoError(t, writeMeta(legacy, repoMeta{URL: src.URL, Ref: recordedRef, Subdir: subdir}))
	return legacy
}

// TestEnsure_LegacyClone_NoRefService_DoesNotAdoptAnotherBranch is review
// point 1: in 1.5.0 a no-ref service and a `ref: stage` service of one repo
// shared a clone whose sapien.json recorded whichever synced last. The
// no-ref service must not take over a clone that recorded stage -- it
// would read stage back as its ref for good -- and must end up on the
// remote's default branch.
func TestEnsure_LegacyClone_NoRefService_DoesNotAdoptAnotherBranch(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "main\n"}, "init")
	createBranch(t, bareDir, env, "stage", "main", map[string]string{"api/openapi.yaml": "stage\n"}, "stage")

	m := testManager(t, env)
	ctx := context.Background()

	noRef := gitSource(url)
	legacy := layOutLegacyClone(t, m, noRef, "stage", "stage", "api")

	co, err := m.Ensure(ctx, noRef)
	require.NoError(t, err)
	assert.Equal(t, "main", co.Ref)
	assert.Equal(t, "main\n", readFile(t, filepath.Join(co.PackageDir, "openapi.yaml")))
	assert.DirExists(t, legacy, "a clone recording another branch is not adopted by a no-ref service")

	// It stays on main: the ref it remembers is its own.
	co, _, err = m.Sync(ctx, noRef)
	require.NoError(t, err)
	assert.Equal(t, "main", co.Ref)
	assert.Equal(t, "main\n", readFile(t, filepath.Join(co.PackageDir, "openapi.yaml")))

	// The stage service is the one that takes it over.
	stage := gitSource(url)
	stage.Ref = "stage"
	stageCo, err := m.Ensure(ctx, stage)
	require.NoError(t, err)
	assert.NoDirExists(t, legacy)
	assert.Equal(t, "stage\n", readFile(t, filepath.Join(stageCo.PackageDir, "openapi.yaml")))
}

// TestEnsure_LegacyClone_NoRefService_AdoptsDefaultBranch: a no-ref
// service does take over a legacy clone that recorded the default branch,
// and the adopted clone is checked out at that branch even if another
// service had left its tree on a different one.
func TestEnsure_LegacyClone_NoRefService_AdoptsDefaultBranch(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "main\n"}, "init")
	createBranch(t, bareDir, env, "stage", "main", map[string]string{"api/openapi.yaml": "stage\n"}, "stage")

	m := testManager(t, env)
	noRef := gitSource(url)
	legacy := layOutLegacyClone(t, m, noRef, "stage", "main", "api")
	marker := markClone(t, legacy)

	co, err := m.Ensure(context.Background(), noRef)
	require.NoError(t, err)
	assert.NoDirExists(t, legacy)
	assert.FileExists(t, filepath.Join(co.Dir, ".git", filepath.Base(marker)), "adopted, not cloned again")
	assert.Equal(t, "main", co.Ref)
	assert.Equal(t, "main\n", readFile(t, filepath.Join(co.PackageDir, "openapi.yaml")))
}

// TestEnsure_ChangedSubdirOrRef_MovesTheServicesClone is review point 2:
// editing a service's subdir or ref moves its clone to the new directory
// (no second clone), and leaves nothing behind.
func TestEnsure_ChangedSubdirOrRef_MovesTheServicesClone(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/auth/openapi.yaml": "auth\n",
		"api/org/openapi.yaml":  "org\n",
	}, "init")
	createBranch(t, bareDir, env, "stage", "main", map[string]string{"api/org/openapi.yaml": "org on stage\n"}, "stage")

	m := testManager(t, env)
	ctx := context.Background()
	owner := domain.SourceOwner{Workspace: testWorkspaceDir(t), Service: "settings"}

	first, err := m.Ensure(ctx, ownedSource(url, "main", "api/auth", owner))
	require.NoError(t, err)
	marker := filepath.Base(markClone(t, first.Dir))

	// Subdir edited: Ensure (no fetch) moves the clone.
	second, err := m.Ensure(ctx, ownedSource(url, "main", "api/org", owner))
	require.NoError(t, err)
	assert.NotEqual(t, first.Dir, second.Dir)
	assert.NoDirExists(t, first.Dir)
	assert.NoFileExists(t, m.lockPath(first.Dir))
	assert.FileExists(t, filepath.Join(second.Dir, ".git", marker), "moved, not cloned again")
	assert.Equal(t, "org\n", readFile(t, filepath.Join(second.PackageDir, "openapi.yaml")))
	assert.NoDirExists(t, filepath.Join(second.Dir, "api", "auth"), "sparse-checkout follows the new subdir")

	// Ref edited: Sync moves it again and checks out the new ref.
	third, changed, err := m.Sync(ctx, ownedSource(url, "stage", "api/org", owner))
	require.NoError(t, err)
	assert.True(t, changed)
	assert.NoDirExists(t, second.Dir)
	assert.FileExists(t, filepath.Join(third.Dir, ".git", marker))
	assert.Equal(t, "stage", third.Ref)
	assert.Equal(t, "org on stage\n", readFile(t, filepath.Join(third.PackageDir, "openapi.yaml")))

	list, err := m.List()
	require.NoError(t, err)
	require.Len(t, list, 1, "one service, one clone")
	assert.Equal(t, third.Dir, list[0].Dir)
}

// TestClaim_SharedClone_KeptUntilLastOwnerLeaves: a clone two services
// use stays while either does, whether the other one moves elsewhere or
// is removed; the last Remove deletes it and its lock file.
func TestClaim_SharedClone_KeptUntilLastOwnerLeaves(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/openapi.yaml":     "api\n",
		"api/org/openapi.yaml": "org\n",
	}, "init")

	m := testManager(t, env)
	ctx := context.Background()
	ws := testWorkspaceDir(t)
	a := domain.SourceOwner{Workspace: ws, Service: "a"}
	b := domain.SourceOwner{Workspace: testWorkspaceDir(t), Service: "b"} // another workspace

	coA, err := m.Ensure(ctx, ownedSource(url, "main", "", a))
	require.NoError(t, err)
	_, err = m.Ensure(ctx, ownedSource(url, "main", "", b))
	require.NoError(t, err)

	// a moves to another subdir: the shared clone stays for b (and a
	// clones fresh, since it did not own the old one alone).
	_, err = m.Ensure(ctx, ownedSource(url, "main", "api/org", a))
	require.NoError(t, err)
	assert.DirExists(t, coA.Dir)

	require.NoError(t, m.Remove(ownedSource(url, "main", "", b)))
	assert.NoDirExists(t, coA.Dir)
	assert.NoFileExists(t, m.lockPath(coA.Dir))
}

// TestRetain_DeletesClonesOfServicesNoLongerInTheWorkspace: a service
// removed from the workspace file (even with no daemon running to see it
// go) lets go of its clone on the workspace's next full sync, and other
// workspaces' owners are left alone.
func TestRetain_DeletesClonesOfServicesNoLongerInTheWorkspace(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/auth/openapi.yaml": "auth\n",
		"api/org/openapi.yaml":  "org\n",
	}, "init")

	m := testManager(t, env)
	ctx := context.Background()
	ws := testWorkspaceDir(t)
	other := testWorkspaceDir(t)

	auth, err := m.Ensure(ctx, ownedSource(url, "main", "api/auth", domain.SourceOwner{Workspace: ws, Service: "auth"}))
	require.NoError(t, err)
	org, err := m.Ensure(ctx, ownedSource(url, "main", "api/org", domain.SourceOwner{Workspace: ws, Service: "org"}))
	require.NoError(t, err)
	_, err = m.Ensure(ctx, ownedSource(url, "main", "api/org", domain.SourceOwner{Workspace: other, Service: "org"}))
	require.NoError(t, err)

	require.NoError(t, m.Retain(ctx, ws, []string{"auth"}))
	assert.DirExists(t, auth.Dir)
	assert.DirExists(t, org.Dir, "the other workspace still uses it")

	require.NoError(t, m.Retain(ctx, other, nil))
	assert.NoDirExists(t, org.Dir)
}

// TestPrune_DeletesUnownedClonesUnusedForLong is review point 2's other
// half: a clone no service owns -- a 1.5.0 url-keyed clone no service
// took over, or one whose workspace was deleted -- is deleted once unused
// for orphanPruneAge; a recent one, and an owned one, are kept.
func TestPrune_DeletesUnownedClonesUnusedForLong(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/openapi.yaml":     "api\n",
		"api/org/openapi.yaml": "org\n",
	}, "init")

	m := testManager(t, env)
	ctx := context.Background()
	old := time.Now().Add(-2 * orphanPruneAge)
	age := func(dir string) { require.NoError(t, os.Chtimes(metaPath(dir), old, old)) }

	legacy := layOutLegacyClone(t, m, gitSource(url), "main", "main", "api/legacy")
	age(legacy)

	recent, err := m.Ensure(ctx, ownedSource(url, "main", "api/org", domain.SourceOwner{}))
	require.NoError(t, err)

	owned, err := m.Ensure(ctx, ownedSource(url, "main", "", domain.SourceOwner{Workspace: testWorkspaceDir(t), Service: "s"}))
	require.NoError(t, err)
	age(owned.Dir)

	goneWS := t.TempDir() // no workspace file: a deleted workspace
	orphanedCo, err := m.Ensure(ctx, ownedSource(url, "", "api/org", domain.SourceOwner{Workspace: goneWS, Service: "s"}))
	require.NoError(t, err)
	age(orphanedCo.Dir)

	require.NoError(t, m.Prune(ctx))
	assert.NoDirExists(t, legacy)
	assert.DirExists(t, recent.Dir)
	assert.DirExists(t, owned.Dir)
	assert.NoDirExists(t, orphanedCo.Dir)
}

// TestEnsure_ChangedRefToNewBranch_MovedCloneFetches: a service's ref
// edited to a branch pushed after its clone last fetched still resolves
// from the moved clone.
func TestEnsure_ChangedRefToNewBranch_MovedCloneFetches(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "main\n"}, "init")

	m := testManager(t, env)
	ctx := context.Background()
	owner := domain.SourceOwner{Workspace: testWorkspaceDir(t), Service: "s"}

	first, err := m.Ensure(ctx, ownedSource(url, "main", "", owner))
	require.NoError(t, err)
	marker := filepath.Base(markClone(t, first.Dir))

	createBranch(t, bareDir, env, "feature", "main", map[string]string{"api/openapi.yaml": "feature\n"}, "feature")

	co, err := m.Ensure(ctx, ownedSource(url, "feature", "", owner))
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(co.Dir, ".git", marker))
	assert.Equal(t, "feature\n", readFile(t, filepath.Join(co.PackageDir, "openapi.yaml")))
}
