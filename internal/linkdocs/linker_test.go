package linkdocs

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// mkRepo creates dir as a fake git repo (a .git directory is all discoverRepos
// looks for) and returns its path.
func mkRepo(t *testing.T, root, name string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatalf("mkRepo %s: %v", name, err)
	}
	return dir
}

// write creates path (and its parents) with the given contents.
func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// symlinksAvailable reports whether this machine lets the test process create
// symlinks. Windows needs Developer Mode or elevation, so tests that need real
// links skip rather than fail there.
func symlinksAvailable(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
		t.Fatalf("probe write: %v", err)
	}
	return os.Symlink(target, filepath.Join(dir, "link")) == nil
}

func defaultOpts(devRoot, vault string) Options {
	return Options{
		DevRoot:    devRoot,
		VaultPath:  vault,
		OutputDir:  "repo-docs",
		Extensions: []string{".md"},
	}
}

func TestDiscoverRepos_FindsReposOneLevelDeep(t *testing.T) {
	root := t.TempDir()
	mkRepo(t, root, "alpha")
	mkRepo(t, root, "beta")
	// A plain directory with no .git is not a repo.
	if err := os.MkdirAll(filepath.Join(root, "not-a-repo"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := discoverRepos(Options{DevRoot: root})
	if len(got) != 2 {
		t.Fatalf("expected 2 repos, got %d: %v", len(got), got)
	}
	names := map[string]bool{}
	for _, p := range got {
		names[filepath.Base(p)] = true
	}
	if !names["alpha"] || !names["beta"] {
		t.Errorf("expected alpha and beta, got %v", got)
	}
	if names["not-a-repo"] {
		t.Error("a directory without .git must not be treated as a repo")
	}
}

// A .git *file* (worktrees and submodules use one instead of a directory) still
// marks a repo.
func TestDiscoverRepos_GitFileCountsAsRepo(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "worktree")
	write(t, filepath.Join(dir, ".git"), "gitdir: /elsewhere/.git/worktrees/wt\n")

	got := discoverRepos(Options{DevRoot: root})
	if len(got) != 1 || filepath.Base(got[0]) != "worktree" {
		t.Fatalf("expected the worktree repo, got %v", got)
	}
}

// Regression: `link-docs --repo <name>` joins DevRoot with the repo name, so
// DevRoot is the repo itself. Discovery previously scanned *inside* it and
// found nothing, silently making --repo a no-op.
func TestDiscoverRepos_DevRootIsItselfARepo(t *testing.T) {
	root := t.TempDir()
	repo := mkRepo(t, root, "solo")

	got := discoverRepos(Options{DevRoot: repo})
	if len(got) != 1 {
		t.Fatalf("expected the repo itself, got %d: %v", len(got), got)
	}
	if filepath.Base(got[0]) != "solo" {
		t.Errorf("expected solo, got %s", got[0])
	}
}

func TestFilterNested_DropsReposInsideOtherRepos(t *testing.T) {
	sep := string(filepath.Separator)
	parent := filepath.Join("root", "outer")
	child := parent + sep + "inner"
	sibling := filepath.Join("root", "other")

	got := filterNested([]string{child, parent, sibling})
	if len(got) != 2 {
		t.Fatalf("expected 2 paths, got %d: %v", len(got), got)
	}
	for _, p := range got {
		if p == child {
			t.Errorf("nested repo %s should have been dropped", child)
		}
	}
}

func TestShouldSkipPath(t *testing.T) {
	sep := string(filepath.Separator)
	cases := []struct {
		rel              string
		includeCodesight bool
		want             bool
	}{
		{"README.md", false, false},
		{"docs" + sep + "guide.md", false, false},
		{"node_modules" + sep + "pkg" + sep + "README.md", false, true},
		{".git" + sep + "COMMIT_EDITMSG", false, true},
		{"dist" + sep + "out.md", false, true},
		{"Vendor" + sep + "x.md", false, true}, // matching is case-insensitive
		{".codesight" + sep + "wiki" + sep + "index.md", false, true},
		{".codesight" + sep + "wiki" + sep + "index.md", true, false},
	}
	for _, tc := range cases {
		if got := shouldSkipPath(tc.rel, tc.includeCodesight); got != tc.want {
			t.Errorf("shouldSkipPath(%q, includeCodesight=%v) = %v, want %v",
				tc.rel, tc.includeCodesight, got, tc.want)
		}
	}
}

func TestExtensionMatchingIsCaseInsensitive(t *testing.T) {
	set := newExtSet([]string{".MD", ".txt"})
	for _, ext := range []string{".md", ".MD", ".Md", ".txt", ".TXT"} {
		if !hasExtension(ext, set) {
			t.Errorf("expected %q to match", ext)
		}
	}
	if hasExtension(".go", set) {
		t.Error("did not expect .go to match")
	}
}

func TestParseGitignore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	write(t, path, "# a comment\n\nsecret.md\n  spaced.md  \n")

	patterns := parseGitignore(path)
	if len(patterns) != 2 {
		t.Fatalf("expected 2 patterns (comments and blanks dropped), got %d", len(patterns))
	}

	// A missing file yields no patterns rather than an error.
	if got := parseGitignore(filepath.Join(dir, "nope")); got != nil {
		t.Errorf("expected nil for a missing .gitignore, got %v", got)
	}
}

func TestRun_DryRunLinksNothingButCounts(t *testing.T) {
	root := t.TempDir()
	vault := t.TempDir()
	repo := mkRepo(t, root, "alpha")
	write(t, filepath.Join(repo, "README.md"), "# hi")
	write(t, filepath.Join(repo, "docs", "guide.md"), "guide")
	write(t, filepath.Join(repo, "main.go"), "package main") // wrong extension

	opts := defaultOpts(root, vault)
	opts.DryRun = true

	res := Run(opts)
	if res.LinkedCount != 2 {
		t.Errorf("expected 2 linked, got %d", res.LinkedCount)
	}
	if res.ErrorCount != 0 {
		t.Errorf("expected no errors, got %d: %v", res.ErrorCount, res.Errors)
	}
	if _, err := os.Stat(filepath.Join(vault, "repo-docs")); !os.IsNotExist(err) {
		t.Error("dry run must not create anything in the vault")
	}
}

func TestRun_SkipsConfiguredRepos(t *testing.T) {
	root := t.TempDir()
	vault := t.TempDir()
	for _, name := range []string{"alpha", "beta"} {
		repo := mkRepo(t, root, name)
		write(t, filepath.Join(repo, "README.md"), "# "+name)
	}

	opts := defaultOpts(root, vault)
	opts.DryRun = true
	opts.SkipRepos = []string{"beta"}

	res := Run(opts)
	if res.LinkedCount != 1 {
		t.Errorf("expected only alpha's README linked, got %d", res.LinkedCount)
	}
}

func TestRun_HonoursGitignoreAndSkipDirs(t *testing.T) {
	root := t.TempDir()
	vault := t.TempDir()
	repo := mkRepo(t, root, "alpha")
	write(t, filepath.Join(repo, ".gitignore"), "ignored.md\nbuilt/\n")
	write(t, filepath.Join(repo, "README.md"), "keep")
	write(t, filepath.Join(repo, "ignored.md"), "drop")
	write(t, filepath.Join(repo, "built", "out.md"), "drop")
	write(t, filepath.Join(repo, "node_modules", "dep", "readme.md"), "drop")
	write(t, filepath.Join(repo, ".codesight", "wiki", "index.md"), "drop")

	opts := defaultOpts(root, vault)
	opts.DryRun = true

	res := Run(opts)
	if res.LinkedCount != 1 {
		t.Errorf("expected only README.md linked, got %d", res.LinkedCount)
	}
}

func TestRun_IncludeCodesight(t *testing.T) {
	root := t.TempDir()
	vault := t.TempDir()
	repo := mkRepo(t, root, "alpha")
	write(t, filepath.Join(repo, "README.md"), "keep")
	write(t, filepath.Join(repo, ".codesight", "wiki", "index.md"), "keep too")

	opts := defaultOpts(root, vault)
	opts.DryRun = true
	opts.IncludeCodesight = true

	res := Run(opts)
	if res.LinkedCount != 2 {
		t.Errorf("expected README and the codesight wiki linked, got %d", res.LinkedCount)
	}
}

func TestRun_CreatesSymlinksAndIsIdempotent(t *testing.T) {
	if !symlinksAvailable(t) {
		t.Skipf("symlink creation not permitted on %s in this environment", runtime.GOOS)
	}
	root := t.TempDir()
	vault := t.TempDir()
	repo := mkRepo(t, root, "alpha")
	write(t, filepath.Join(repo, "docs", "guide.md"), "guide")

	opts := defaultOpts(root, vault)

	res := Run(opts)
	if res.LinkedCount != 1 || res.ErrorCount != 0 {
		t.Fatalf("first run: linked=%d errors=%d %v", res.LinkedCount, res.ErrorCount, res.Errors)
	}

	link := filepath.Join(vault, "repo-docs", "alpha", "docs", "guide.md")
	fi, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("expected a symlink at %s: %v", link, err)
	}
	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("%s is not a symlink", link)
	}
	got, err := os.ReadFile(link)
	if err != nil || string(got) != "guide" {
		t.Errorf("symlink does not resolve to the source content: %q, %v", got, err)
	}

	// Re-running must not error or duplicate work.
	res2 := Run(opts)
	if res2.LinkedCount != 1 || res2.ErrorCount != 0 {
		t.Errorf("second run: linked=%d errors=%d %v", res2.LinkedCount, res2.ErrorCount, res2.Errors)
	}
}

func TestCreateSymlink_RefusesToClobberRegularFile(t *testing.T) {
	if !symlinksAvailable(t) {
		t.Skipf("symlink creation not permitted on %s in this environment", runtime.GOOS)
	}
	dir := t.TempDir()
	source := filepath.Join(dir, "source.md")
	write(t, source, "source")
	linkPath := filepath.Join(dir, "out", "existing.md")
	write(t, linkPath, "pre-existing user file")

	if createSymlink(source, linkPath, false) {
		t.Error("expected createSymlink to refuse to replace a regular file")
	}
	got, err := os.ReadFile(linkPath)
	if err != nil || string(got) != "pre-existing user file" {
		t.Errorf("the regular file was modified: %q, %v", got, err)
	}
}

func TestRemoveStaleSymlinks(t *testing.T) {
	if !symlinksAvailable(t) {
		t.Skipf("symlink creation not permitted on %s in this environment", runtime.GOOS)
	}
	dir := t.TempDir()
	live := filepath.Join(dir, "live.md")
	write(t, live, "live")
	gone := filepath.Join(dir, "gone.md")
	write(t, gone, "gone")

	vault := filepath.Join(dir, "vault")
	if err := os.MkdirAll(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	liveLink := filepath.Join(vault, "live.md")
	staleLink := filepath.Join(vault, "stale.md")
	if err := os.Symlink(live, liveLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(gone, staleLink); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	// Dry run reports but keeps the stale link.
	if n := removeStaleSymlinks(vault, true); n != 1 {
		t.Errorf("dry run: expected 1 stale link, got %d", n)
	}
	if _, err := os.Lstat(staleLink); err != nil {
		t.Error("dry run must not remove the stale link")
	}

	if n := removeStaleSymlinks(vault, false); n != 1 {
		t.Errorf("expected 1 stale link removed, got %d", n)
	}
	if _, err := os.Lstat(staleLink); !os.IsNotExist(err) {
		t.Error("stale link should have been removed")
	}
	if _, err := os.Lstat(liveLink); err != nil {
		t.Error("live link must be kept")
	}
}

func TestRemoveStaleSymlinks_MissingDirIsNoOp(t *testing.T) {
	if n := removeStaleSymlinks(filepath.Join(t.TempDir(), "nope"), false); n != 0 {
		t.Errorf("expected 0 for a missing directory, got %d", n)
	}
}
