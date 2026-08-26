package cli

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/corypolicht/asi/internal/config"
)

// isolateHome points HOME/USERPROFILE (and thus config.Path()) at a fresh
// temp dir for the duration of the test, restoring the originals after.
func isolateHome(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()

	origHome := os.Getenv("HOME")
	origUserProfile := os.Getenv("USERPROFILE")
	t.Cleanup(func() {
		_ = os.Setenv("HOME", origHome)
		_ = os.Setenv("USERPROFILE", origUserProfile)
	})
	_ = os.Setenv("HOME", tmp)
	_ = os.Setenv("USERPROFILE", tmp)
	return tmp
}

// resetRootFlags restores the package-level --source flag and
// --non-interactive state used by resolvePaths, so tests don't leak state.
func resetRootFlags(t *testing.T) {
	t.Helper()
	origSource := source
	origNonInteractive := nonInteractive
	t.Cleanup(func() {
		source = origSource
		nonInteractive = origNonInteractive
	})
	source = ""
	nonInteractive = true
}

func writeCatalogFixture(t *testing.T, dir string) {
	t.Helper()
	catalogDir := filepath.Join(dir, "catalog")
	if err := os.MkdirAll(catalogDir, 0o755); err != nil {
		t.Fatalf("mkdir catalog: %v", err)
	}
	if err := os.WriteFile(filepath.Join(catalogDir, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatalf("write agents.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(catalogDir, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatalf("write skills.json: %v", err)
	}
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	t.Cleanup(func() {
		if err := os.Chdir(orig); err != nil {
			t.Fatalf("restore Chdir: %v", err)
		}
	})
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("Chdir: %v", err)
	}
}

func TestResolvePaths_ConfigDirOverrideWins(t *testing.T) {
	isolateHome(t)
	resetRootFlags(t)

	explicit := t.TempDir()
	writeCatalogFixture(t, explicit)

	if _, err := config.SetCatalogDir(explicit, config.Path()); err != nil {
		t.Fatalf("SetCatalogDir: %v", err)
	}

	// Even with an unrelated CWD, the explicit override must win.
	chdir(t, t.TempDir())

	catalogRoot, targetsRoot, _, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths returned err: %v", err)
	}
	wantCatalog := filepath.Join(explicit, "catalog")
	if catalogRoot != wantCatalog {
		t.Fatalf("catalogRoot = %q, want %q", catalogRoot, wantCatalog)
	}
	wantTargets := filepath.Join(explicit, "targets")
	if targetsRoot != wantTargets {
		t.Fatalf("targetsRoot = %q, want %q", targetsRoot, wantTargets)
	}
}

func TestResolvePaths_ExecutableSibling(t *testing.T) {
	isolateHome(t)
	resetRootFlags(t)
	chdir(t, t.TempDir())

	exePath, err := os.Executable()
	if err != nil {
		t.Skipf("os.Executable unavailable: %v", err)
	}
	if resolved, resolveErr := filepath.EvalSymlinks(exePath); resolveErr == nil {
		exePath = resolved
	}
	exeDir := filepath.Dir(exePath)
	catalogDir := filepath.Join(exeDir, "catalog")

	// Only create the fixture if it doesn't already exist, and only clean up
	// what we created — this directory is shared with the test binary itself.
	if _, statErr := os.Stat(catalogDir); statErr == nil {
		t.Skip("executable sibling catalog/ already exists; skipping to avoid clobbering it")
	}
	writeCatalogFixture(t, exeDir)
	t.Cleanup(func() { _ = os.RemoveAll(catalogDir) })

	catalogRoot, targetsRoot, _, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths returned err: %v", err)
	}
	if catalogRoot != catalogDir {
		t.Fatalf("catalogRoot = %q, want %q", catalogRoot, catalogDir)
	}
	wantTargets := filepath.Join(exeDir, "targets")
	if targetsRoot != wantTargets {
		t.Fatalf("targetsRoot = %q, want %q", targetsRoot, wantTargets)
	}
}

func TestResolvePaths_CWDWalkFallback(t *testing.T) {
	isolateHome(t)
	resetRootFlags(t)

	root := t.TempDir()
	writeCatalogFixture(t, root)

	nested := filepath.Join(root, "a", "b", "c")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	chdir(t, nested)

	catalogRoot, targetsRoot, repoRoot, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths returned err: %v", err)
	}
	wantCatalog := filepath.Join(root, "catalog")
	if catalogRoot != wantCatalog {
		t.Fatalf("catalogRoot = %q, want %q", catalogRoot, wantCatalog)
	}
	wantTargets := filepath.Join(root, "targets")
	if targetsRoot != wantTargets {
		t.Fatalf("targetsRoot = %q, want %q", targetsRoot, wantTargets)
	}
	if repoRoot != nested {
		t.Fatalf("repoRoot = %q, want %q (repoRoot is always CWD)", repoRoot, nested)
	}
}

func TestResolvePaths_ErrorWhenNothingFound(t *testing.T) {
	isolateHome(t)
	resetRootFlags(t)

	// An empty, isolated directory tree with no catalog/ anywhere above it,
	// and no config override.
	chdir(t, t.TempDir())

	_, _, _, err := resolvePaths()
	if err == nil {
		t.Fatal("expected error when no catalog can be located")
	}
}

func TestResolvePaths_ConfigDirOverride_MissingFallsThrough(t *testing.T) {
	isolateHome(t)
	resetRootFlags(t)

	// Point catalog.dir at a directory that does NOT contain a catalog —
	// resolution should fall through to later rungs instead of erroring
	// immediately.
	badDir := t.TempDir()
	if _, err := config.SetCatalogDir(badDir, config.Path()); err != nil {
		t.Fatalf("SetCatalogDir: %v", err)
	}

	root := t.TempDir()
	writeCatalogFixture(t, root)
	chdir(t, root)

	catalogRoot, _, _, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths returned err: %v", err)
	}
	wantCatalog := filepath.Join(root, "catalog")
	if catalogRoot != wantCatalog {
		t.Fatalf("catalogRoot = %q, want %q (expected fallthrough to CWD walk)", catalogRoot, wantCatalog)
	}
}

func TestResolvePaths_RemoteSourceMissingURL_FallsThrough(t *testing.T) {
	isolateHome(t)
	resetRootFlags(t)
	source = config.CatalogSourceRemote

	root := t.TempDir()
	writeCatalogFixture(t, root)
	chdir(t, root)

	// remote.url is unset, so SyncRemoteCacheDefault errors and resolution
	// must fall through to the CWD walk rather than hard-failing.
	catalogRoot, _, _, err := resolvePaths()
	if err != nil {
		t.Fatalf("resolvePaths returned err: %v", err)
	}
	wantCatalog := filepath.Join(root, "catalog")
	if catalogRoot != wantCatalog {
		t.Fatalf("catalogRoot = %q, want %q", catalogRoot, wantCatalog)
	}
}
