package gitsrc

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/gs-sinha/sapien/internal/domain"
	"github.com/gs-sinha/sapien/internal/errs"
)

func gitSource(url string) domain.Source {
	return domain.Source{Kind: domain.SourceGit, URL: url}
}

func TestEnsure_ClonesWithSparseCheckout(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	sha := commitAndPush(t, bareDir, env, map[string]string{
		"api/openapi.yaml": "openapi: 3.1.0\n",
		"api/service.yaml": "version: 1\nname: allocation-service\n",
		"docs/other.md":    "not part of the api package\n",
		"README.md":        "top-level readme, outside api/\n",
	}, "init")

	m := testManager(t, env)
	co, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	require.NotNil(t, co)

	assert.Equal(t, m.Dir(url), co.Dir)
	assert.Equal(t, filepath.Join(co.Dir, "api"), co.PackageDir)
	assert.Equal(t, sha, co.Commit)
	assert.Equal(t, "main", co.Ref)
	assert.Equal(t, url, co.URL)
	assert.Equal(t, "api", co.Subdir)

	// Sparse-checkout (cone mode) must have materialized api/ but not the
	// docs/ subdirectory. Cone mode always keeps loose files at the
	// repository root regardless of the sparse pattern, so README.md (a
	// root-level file, not inside a directory) is not a useful exclusion
	// check here -- docs/, a real subdirectory, is.
	assert.FileExists(t, filepath.Join(co.PackageDir, "openapi.yaml"))
	assert.FileExists(t, filepath.Join(co.PackageDir, "service.yaml"))
	assert.NoDirExists(t, filepath.Join(co.Dir, "docs"))

	data, err := os.ReadFile(filepath.Join(co.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "openapi: 3.1.0\n", string(data))
}

func TestEnsure_CustomSubdir(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"contract/openapi.yaml": "openapi: 3.1.0\n",
		"api/decoy.yaml":        "should not be checked out\n",
	}, "init")

	m := testManager(t, env)
	src := gitSource(url)
	src.Subdir = "contract"

	co, err := m.Ensure(context.Background(), src)
	require.NoError(t, err)
	assert.Equal(t, "contract", co.Subdir)
	assert.Equal(t, filepath.Join(co.Dir, "contract"), co.PackageDir)
	assert.FileExists(t, filepath.Join(co.PackageDir, "openapi.yaml"))
	assert.NoFileExists(t, filepath.Join(co.Dir, "api", "decoy.yaml"))
}

func TestEnsure_AlreadyCloned_JustResolvesWithoutFetching(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	firstSHA := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	co1, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.Equal(t, firstSHA, co1.Commit)

	// Push a second commit directly to the bare repo. Ensure must not fetch,
	// so a second Ensure call still reports the original commit.
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v2\n"}, "second")

	co2, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.Equal(t, firstSHA, co2.Commit, "Ensure on an existing clone must not fetch")
	assert.Equal(t, co1.Dir, co2.Dir)
}

func TestEnsure_ExplicitBranchRef(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "main\n"}, "init")
	featureSHA := createBranch(t, bareDir, env, "feature", "main", map[string]string{"api/openapi.yaml": "feature\n"}, "feature work")

	m := testManager(t, env)
	src := gitSource(url)
	src.Ref = "feature"

	co, err := m.Ensure(context.Background(), src)
	require.NoError(t, err)
	assert.Equal(t, "feature", co.Ref)
	assert.Equal(t, featureSHA, co.Commit)

	data, err := os.ReadFile(filepath.Join(co.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "feature\n", string(data))
}

func TestEnsure_ExplicitTagRef(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")
	tagSHA := createTag(t, bareDir, env, "v1.0.0", "main")

	m := testManager(t, env)
	src := gitSource(url)
	src.Ref = "v1.0.0"

	co, err := m.Ensure(context.Background(), src)
	require.NoError(t, err)
	assert.Equal(t, "v1.0.0", co.Ref)
	assert.Equal(t, tagSHA, co.Commit)
}

func TestEnsure_ExplicitCommitRef(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	firstSHA := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v2\n"}, "second")

	m := testManager(t, env)
	src := gitSource(url)
	src.Ref = firstSHA

	co, err := m.Ensure(context.Background(), src)
	require.NoError(t, err)
	assert.Equal(t, firstSHA, co.Ref)
	assert.Equal(t, firstSHA, co.Commit)

	data, err := os.ReadFile(filepath.Join(co.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "v1\n", string(data))
}

func TestEnsure_DefaultRefFallsBackToLsRemote(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	sha := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	dir := m.Dir(url)
	require.NoError(t, m.clone(context.Background(), url, dir, "api"))

	// Simulate a clone predating Sapien (or one that otherwise lost its
	// origin/HEAD tracking ref): resolveDefaultRef must fall back to
	// `ls-remote --symref`.
	require.NoError(t, os.Remove(filepath.Join(dir, ".git", "refs", "remotes", "origin", "HEAD")))

	ref, err := m.resolveDefaultRef(context.Background(), dir, url)
	require.NoError(t, err)
	assert.Equal(t, "main", ref)

	_, err = m.run(context.Background(), dir, "checkout", ref)
	require.NoError(t, err)
	commit, err := m.currentCommit(context.Background(), dir)
	require.NoError(t, err)
	assert.Equal(t, sha, commit)
}

func TestEnsure_EmptyRepo_NoRefResolvable(t *testing.T) {
	env := hermeticGitEnv(t)
	_, url := newBareRepo(t, env) // zero commits, no refs at all

	m := testManager(t, env)
	_, err := m.Ensure(context.Background(), gitSource(url))
	require.Error(t, err)
	assert.Equal(t, errs.ServiceSource, errs.CodeOf(err))
	e := errs.As(err)
	assert.NotEmpty(t, e.Hint)
}

func TestSync_DetectsNewCommitAndUpdatesFiles(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	firstSHA := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	co, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.Equal(t, firstSHA, co.Commit)

	secondSHA := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v2\n"}, "second")

	updated, changed, err := m.Sync(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Equal(t, secondSHA, updated.Commit)

	data, err := os.ReadFile(filepath.Join(updated.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "v2\n", string(data))
}

func TestSync_NoChange_ChangedFalse(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	_, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)

	updated, changed, err := m.Sync(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.False(t, changed)
	require.NotNil(t, updated)
}

func TestSync_ClonesWhenMissing(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	sha := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	co, changed, err := m.Sync(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.True(t, changed, "a first-time sync (clone) always reports changed=true")
	assert.Equal(t, sha, co.Commit)
}

// A managed clone is a cache the daemon resets on every sync, so an edit
// made inside it has nowhere to go but the bin. Sync refuses to reset a
// clone with modified tracked files rather than erase them, and says where
// the work belongs; a clean clone syncs as before.
func TestSync_RefusesToResetDirtyClone(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	co, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)

	target := filepath.Join(co.PackageDir, "openapi.yaml")
	require.NoError(t, os.WriteFile(target, []byte("locally modified\n"), 0o644))
	secondSHA := commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v2\n"}, "second")

	_, _, err = m.Sync(context.Background(), gitSource(url))
	require.Error(t, err)
	assert.Equal(t, errs.ServiceSource, errs.CodeOf(err))
	e := errs.As(err)
	assert.Contains(t, e.Message, "local modifications")
	assert.Contains(t, e.Hint, "sapien service bind")
	files, _ := e.Details["files"].([]string)
	require.Len(t, files, 1)
	assert.Contains(t, files[0], "api/openapi.yaml")

	data, err := os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "locally modified\n", string(data), "a refused sync must leave the modification in place")

	// Untracked files are not modifications: sapien.json itself lives in
	// the clone, and a stray untracked file must not wedge every sync.
	require.NoError(t, os.WriteFile(target, []byte("v1\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(co.PackageDir, "scratch.txt"), []byte("untracked\n"), 0o644))

	updated, changed, err := m.Sync(context.Background(), gitSource(url))
	require.NoError(t, err, "a clean clone must still sync")
	assert.True(t, changed)
	assert.Equal(t, secondSHA, updated.Commit)

	data, err = os.ReadFile(target)
	require.NoError(t, err)
	assert.Equal(t, "v2\n", string(data))
}

func TestSync_TagRef_UsesCheckoutNotReset(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")
	tagSHA := createTag(t, bareDir, env, "v1.0.0", "main")

	// A tag never moves, so a second Sync at the same tag must report
	// changed=false via the checkout (non-branch) path.
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v2\n"}, "second, after the tag")

	m := testManager(t, env)
	src := gitSource(url)
	src.Ref = "v1.0.0"

	co, err := m.Ensure(context.Background(), src)
	require.NoError(t, err)
	assert.Equal(t, tagSHA, co.Commit)

	updated, changed, err := m.Sync(context.Background(), src)
	require.NoError(t, err)
	assert.False(t, changed)
	assert.Equal(t, tagSHA, updated.Commit)

	data, err := os.ReadFile(filepath.Join(updated.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "v1\n", string(data))
}

// TestSync_SubdirChangeUsesItsOwnClone: changing a service's subdir moves
// it to the clone for the new subdir, which checks that subdir out, and
// leaves the old clone's tree as it was.
func TestSync_SubdirChangeUsesItsOwnClone(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/openapi.yaml":      "old subdir\n",
		"contract/openapi.yaml": "new subdir\n",
	}, "init")

	m := testManager(t, env)
	co, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(co.Dir, "api", "openapi.yaml"))
	assert.NoFileExists(t, filepath.Join(co.Dir, "contract", "openapi.yaml"))

	src := gitSource(url)
	src.Subdir = "contract"
	updated, _, err := m.Sync(context.Background(), src)
	require.NoError(t, err)
	assert.NotEqual(t, co.Dir, updated.Dir)
	assert.Equal(t, filepath.Join(m.DirFor(src), "contract"), updated.PackageDir)
	assert.FileExists(t, filepath.Join(updated.PackageDir, "openapi.yaml"))
	assert.FileExists(t, filepath.Join(co.Dir, "api", "openapi.yaml"), "the old subdir's clone is untouched")
}

// TestSync_RepairsNarrowedSparseCheckout: Sync resets a clone's
// sparse-checkout to its subdir if something narrowed it to another one.
func TestSync_RepairsNarrowedSparseCheckout(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/openapi.yaml":      "api\n",
		"contract/openapi.yaml": "contract\n",
	}, "init")

	m := testManager(t, env)
	co, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	_, err = m.run(context.Background(), co.Dir, "sparse-checkout", "set", "contract")
	require.NoError(t, err)
	require.NoFileExists(t, filepath.Join(co.PackageDir, "openapi.yaml"))

	_, _, err = m.Sync(context.Background(), gitSource(url))
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(co.PackageDir, "openapi.yaml"))
}

func TestRemove(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	co, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)
	require.DirExists(t, co.Dir)

	require.NoError(t, m.Remove(gitSource(url)))
	assert.NoDirExists(t, co.Dir)

	// Removing an already-absent (or never-cloned) URL is not an error.
	assert.NoError(t, m.Remove(gitSource(url)))
	assert.NoError(t, m.Remove(gitSource("git@example.com:nope/nope.git")))
}

func TestList(t *testing.T) {
	env := hermeticGitEnv(t)

	bareA, urlA := newBareRepo(t, env)
	shaA := commitAndPush(t, bareA, env, map[string]string{"api/openapi.yaml": "a\n"}, "init a")

	bareB, urlB := newBareRepo(t, env)
	shaB := commitAndPush(t, bareB, env, map[string]string{"api/openapi.yaml": "b\n"}, "init b")

	m := testManager(t, env)

	// An empty (never-used) cache directory lists as empty, not an error.
	empty, err := m.List()
	require.NoError(t, err)
	assert.Empty(t, empty)

	_, err = m.Ensure(context.Background(), gitSource(urlA))
	require.NoError(t, err)
	_, err = m.Ensure(context.Background(), gitSource(urlB))
	require.NoError(t, err)

	// A stray directory with no sapien.json must be skipped, not fail List.
	require.NoError(t, os.MkdirAll(filepath.Join(m.cacheDir, "not-a-managed-clone"), 0o755))

	list, err := m.List()
	require.NoError(t, err)
	require.Len(t, list, 2)

	byURL := map[string]Checkout{}
	for _, co := range list {
		byURL[co.URL] = co
	}
	require.Contains(t, byURL, urlA)
	require.Contains(t, byURL, urlB)
	assert.Equal(t, shaA, byURL[urlA].Commit)
	assert.Equal(t, "api", byURL[urlA].Subdir)
	assert.Equal(t, shaB, byURL[urlB].Commit)

	// Sorted by URL.
	assert.True(t, list[0].URL < list[1].URL)
}

// TestDirFor_KeysOnURLRefAndSubdir: every Source that would put different
// files in the working tree gets its own clone directory -- a different
// url, ref (overridden or not), or subdir -- while spellings of one subdir
// share one.
func TestDirFor_KeysOnURLRefAndSubdir(t *testing.T) {
	m := testManager(t, hermeticGitEnv(t))
	url := "git@example.com:org/repo.git"

	src := func(ref, subdir string, overridden bool) domain.Source {
		s := gitSource(url)
		s.Ref, s.Subdir, s.RefOverridden = ref, subdir, overridden
		return s
	}

	base := m.DirFor(src("main", "", false))
	assert.Equal(t, m.Dir(url), m.DirFor(src("", "", false)))
	assert.Equal(t, base, m.DirFor(src("main", "api", false)), `"" and "api" are the same subdir`)
	assert.Equal(t, base, m.DirFor(src("main", "/api/", false)))

	dirs := map[string]string{
		"main api":         base,
		"default ref":      m.DirFor(src("", "", false)),
		"other ref":        m.DirFor(src("stage", "", false)),
		"api/auth":         m.DirFor(src("main", "api/auth", false)),
		"api/org":          m.DirFor(src("main", "api/org", false)),
		"override feature": m.DirFor(src("feature-a", "", true)),
		"other url":        m.DirFor(domain.Source{Kind: domain.SourceGit, URL: "git@example.com:org/other.git", Ref: "main"}),
	}
	seen := map[string]string{}
	for name, d := range dirs {
		if prev, dup := seen[d]; dup {
			t.Errorf("%s and %s share clone directory %s", prev, name, d)
		}
		seen[d] = name
	}

	assert.Equal(t, m.DirFor(src("main", "api/org", false)), m.DirFor(src("main", "api/org/", false)))
	assert.Contains(t, filepath.Base(dirs["api/org"]), "repo-api-org", "a non-default subdir shows in the directory name")
}

// TestSync_SameRepoDifferentSubdirs_SeparateClones: two Sources from one
// repository and ref with different subdirs each get their own clone, and
// syncing one never hides the other's package -- the bug where one shared
// clone's sparse-checkout held only the last-synced subdir.
func TestSync_SameRepoDifferentSubdirs_SeparateClones(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/auth/openapi.yaml": "auth\n",
		"api/org/openapi.yaml":  "org\n",
	}, "init")

	m := testManager(t, env)
	ctx := context.Background()

	auth := gitSource(url)
	auth.Ref, auth.Subdir = "main", "api/auth"
	org := gitSource(url)
	org.Ref, org.Subdir = "main", "api/org"

	authCo, _, err := m.Sync(ctx, auth)
	require.NoError(t, err)
	orgCo, _, err := m.Sync(ctx, org)
	require.NoError(t, err)
	require.NotEqual(t, authCo.Dir, orgCo.Dir)

	// Again, in both orders, then resolve without fetching (a restart).
	for _, src := range []domain.Source{auth, org, auth} {
		_, _, err := m.Sync(ctx, src)
		require.NoError(t, err)
	}
	for _, c := range []struct {
		src  domain.Source
		want string
	}{{auth, "auth\n"}, {org, "org\n"}} {
		co, err := m.Ensure(ctx, c.src)
		require.NoError(t, err)
		data, err := os.ReadFile(filepath.Join(co.PackageDir, "openapi.yaml"))
		require.NoError(t, err, c.src.Subdir)
		assert.Equal(t, c.want, string(data))
	}

	list, err := m.List()
	require.NoError(t, err)
	assert.Len(t, list, 2)
}

// TestSync_ConcurrentSyncsOfOneClone: concurrent Syncs and Ensures of the
// same Source take turns on its clone instead of running git commands in
// it at once (which fails with "index.lock: File exists", exit status 128).
func TestSync_ConcurrentSyncsOfOneClone(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{
		"api/auth/openapi.yaml": "auth\n",
		"api/org/openapi.yaml":  "org\n",
	}, "init")

	m := testManager(t, env)
	ctx := context.Background()

	var wg sync.WaitGroup
	errc := make(chan error, 20)
	for i := 0; i < 10; i++ {
		src := gitSource(url)
		src.Ref = "main"
		src.Subdir = []string{"api/auth", "api/org"}[i%2]
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%3 == 0 {
				_, err := m.Ensure(ctx, src)
				errc <- err
				return
			}
			_, _, err := m.Sync(ctx, src)
			errc <- err
		}(i)
	}
	wg.Wait()
	close(errc)
	for err := range errc {
		assert.NoError(t, err)
	}
}

// TestLockClone_HonorsContext: a caller waiting on a clone another caller
// holds gives up when its context ends.
func TestLockClone_HonorsContext(t *testing.T) {
	m := testManager(t, hermeticGitEnv(t))
	dir := m.Dir("file:///some/repo.git")

	unlock, err := m.lockClone(context.Background(), dir)
	require.NoError(t, err)

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	_, err = m.lockClone(ctx, dir)
	require.Error(t, err)
	assert.Equal(t, errs.Cancelled, errs.CodeOf(err))

	unlock()
	unlock2, err := m.lockClone(context.Background(), dir)
	require.NoError(t, err)
	unlock2()
}

// TestLockFile_ExcludesAnotherHolder: the file lock alone (what a second
// process would contend on) is exclusive.
func TestLockFile_ExcludesAnotherHolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no file lock on windows")
	}
	path := filepath.Join(t.TempDir(), "clone.lock")
	release, ok, err := lockFile(context.Background(), path, true)
	require.NoError(t, err)
	require.True(t, ok)

	_, ok, err = lockFile(context.Background(), path, false)
	require.NoError(t, err)
	assert.False(t, ok, "a held lock cannot be tried")

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	_, _, err = lockFile(ctx, path, true)
	require.Error(t, err)
	assert.Equal(t, errs.Cancelled, errs.CodeOf(err))

	// A waiter that opened the file before its holder deleted it must end
	// up holding the file now at the path, not the deleted one.
	waited := make(chan func(), 1)
	go func() {
		r, _, _ := lockFile(context.Background(), path, true)
		waited <- r
	}()
	time.Sleep(3 * lockPollInterval)
	require.NoError(t, os.Remove(path))
	release()
	r := <-waited
	_, ok, err = lockFile(context.Background(), path, false)
	require.NoError(t, err)
	assert.False(t, ok, "the waiter holds the file now at the path")
	r()
}

// TestSync_RemovesStaleIndexLock: an index.lock left by a git that died
// mid-command no longer fails every later sync with exit status 128; a
// fresh one (possibly a live git) is left alone.
func TestSync_RemovesStaleIndexLock(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	ctx := context.Background()
	src := gitSource(url)
	co, err := m.Ensure(ctx, src)
	require.NoError(t, err)

	lock := filepath.Join(co.Dir, ".git", "index.lock")

	require.NoError(t, os.WriteFile(lock, nil, 0o644))
	_, _, err = m.Sync(ctx, src)
	require.Error(t, err, "a fresh index.lock is not ours to remove")
	assert.FileExists(t, lock)

	old := time.Now().Add(-2 * staleIndexLockAge)
	require.NoError(t, os.Chtimes(lock, old, old))
	_, _, err = m.Sync(ctx, src)
	require.NoError(t, err)
	assert.NoFileExists(t, lock)
}

// TestEnsure_AdoptsLegacyURLKeyedClone: a clone in the url-keyed directory
// releases up to 1.5.0 used is moved to its new directory when it holds
// exactly the Source's package, instead of cloning again; a Source with
// another subdir clones fresh and leaves it alone.
func TestEnsure_AdoptsLegacyURLKeyedClone(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	sha := commitAndPush(t, bareDir, env, map[string]string{
		"api/auth/openapi.yaml": "auth\n",
		"api/org/openapi.yaml":  "org\n",
	}, "init")

	m := testManager(t, env)
	ctx := context.Background()

	org := gitSource(url)
	org.Ref, org.Subdir = "main", "api/org"
	auth := gitSource(url)
	auth.Ref, auth.Subdir = "main", "api/auth"

	// Lay out what 1.5.0 left: one clone at the url-keyed directory, its
	// sparse-checkout and sapien.json naming the last-synced subdir.
	legacy := m.legacyDirFor(org)
	require.NoError(t, m.clone(ctx, url, legacy, "api/org"))
	_, err := m.run(ctx, legacy, "checkout", "main")
	require.NoError(t, err)
	require.NoError(t, writeMeta(legacy, repoMeta{URL: url, Ref: "main", Subdir: "api/org"}))

	authCo, err := m.Ensure(ctx, auth)
	require.NoError(t, err)
	assert.NotEqual(t, legacy, authCo.Dir)
	assert.DirExists(t, legacy, "a clone of another subdir is not adopted")
	assert.FileExists(t, filepath.Join(authCo.PackageDir, "openapi.yaml"))

	orgCo, err := m.Ensure(ctx, org)
	require.NoError(t, err)
	assert.Equal(t, m.DirFor(org), orgCo.Dir)
	assert.Equal(t, sha, orgCo.Commit)
	assert.NoDirExists(t, legacy, "the matching clone is moved, not copied")
	assert.FileExists(t, filepath.Join(orgCo.PackageDir, "openapi.yaml"))
}

// TestEnsureSync_RefOverride_UsesSeparateClone: Ensure/Sync with an
// overridden ref clone into DirFor's directory, leaving the plain (team)
// clone of the same URL untouched under its own directory -- two refs of
// one URL never thrash one clone (PLAN §34f item 2).
func TestEnsureSync_RefOverride_UsesSeparateClone(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "main\n"}, "init")
	createBranch(t, bareDir, env, "feature", "main", map[string]string{"api/openapi.yaml": "feature\n"}, "feature branch")

	m := testManager(t, env)

	team := gitSource(url)
	team.Ref = "main"
	teamCo, err := m.Ensure(context.Background(), team)
	require.NoError(t, err)

	override := gitSource(url)
	override.Ref = "feature"
	override.RefOverridden = true
	overrideCo, err := m.Ensure(context.Background(), override)
	require.NoError(t, err)

	assert.NotEqual(t, teamCo.Dir, overrideCo.Dir)

	teamData, err := os.ReadFile(filepath.Join(teamCo.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "main\n", string(teamData))

	overrideData, err := os.ReadFile(filepath.Join(overrideCo.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "feature\n", string(overrideData))

	// Syncing the override must never disturb the team clone.
	_, _, err = m.Sync(context.Background(), override)
	require.NoError(t, err)
	teamData, err = os.ReadFile(filepath.Join(teamCo.PackageDir, "openapi.yaml"))
	require.NoError(t, err)
	assert.Equal(t, "main\n", string(teamData))
}

func TestEnsure_Errors_BadURL(t *testing.T) {
	env := hermeticGitEnv(t)
	m := testManager(t, env)

	_, err := m.Ensure(context.Background(), gitSource("file:///no/such/repository/here.git"))
	require.Error(t, err)
	assert.Equal(t, errs.ServiceSource, errs.CodeOf(err))
	e := errs.As(err)
	assert.NotEmpty(t, e.Hint)
	assert.NotEmpty(t, e.Details["stderr"])
	assert.Equal(t, "file:///no/such/repository/here.git", e.Details["url"])
}

func TestEnsure_Errors_UnknownRef(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	src := gitSource(url)
	src.Ref = "does-not-exist-branch"

	_, err := m.Ensure(context.Background(), src)
	require.Error(t, err)
	assert.Equal(t, errs.ServiceSource, errs.CodeOf(err))
	e := errs.As(err)
	assert.Contains(t, e.Hint, "unknown ref")
}

func TestEnsure_Errors_NotAGitURL(t *testing.T) {
	m := testManager(t, hermeticGitEnv(t))

	_, err := m.Ensure(context.Background(), gitSource("/local/path/not/a/url"))
	require.Error(t, err)
	assert.Equal(t, errs.ServiceSource, errs.CodeOf(err))
}

func TestEnsure_Errors_EmptyURL(t *testing.T) {
	m := testManager(t, hermeticGitEnv(t))

	_, err := m.Ensure(context.Background(), gitSource(""))
	require.Error(t, err)
	assert.Equal(t, errs.ServiceSource, errs.CodeOf(err))
}

func TestEnsure_Errors_WrongSourceKind(t *testing.T) {
	m := testManager(t, hermeticGitEnv(t))

	_, err := m.Ensure(context.Background(), domain.Source{Kind: domain.SourceLocal, Path: "."})
	require.Error(t, err)
	assert.Equal(t, errs.Invalid, errs.CodeOf(err))
}

func TestSync_Errors_WrongSourceKind(t *testing.T) {
	m := testManager(t, hermeticGitEnv(t))

	_, _, err := m.Sync(context.Background(), domain.Source{Kind: domain.SourceLocal, Path: "."})
	require.Error(t, err)
	assert.Equal(t, errs.Invalid, errs.CodeOf(err))
}

func TestEnsure_ContextAlreadyCancelled(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	_, err := m.Ensure(ctx, gitSource(url))
	elapsed := time.Since(start)

	require.Error(t, err)
	assert.Equal(t, errs.Cancelled, errs.CodeOf(err))
	assert.Less(t, elapsed, 2*time.Second, "cancellation must be prompt")
}

func TestSync_ContextAlreadyCancelled(t *testing.T) {
	env := hermeticGitEnv(t)
	bareDir, url := newBareRepo(t, env)
	commitAndPush(t, bareDir, env, map[string]string{"api/openapi.yaml": "v1\n"}, "init")

	m := testManager(t, env)
	_, err := m.Ensure(context.Background(), gitSource(url))
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err = m.Sync(ctx, gitSource(url))
	require.Error(t, err)
	assert.Equal(t, errs.Cancelled, errs.CodeOf(err))
}
