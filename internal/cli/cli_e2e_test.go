package cli_test

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// copyCatalogBeside replicates what the build scripts do — bundle catalog/
// as a sibling of the binary — so E2E-built binaries resolve their catalog
// via the shipped-layout rung (executable sibling) instead of relying on
// ASI_HOME or a CWD walk into the real repo.
func copyCatalogBeside(t *testing.T, repoRoot, binDir string) {
	t.Helper()
	src := filepath.Join(repoRoot, "catalog")
	dst := filepath.Join(binDir, "catalog")
	if err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		defer func() { _ = out.Close() }()
		_, err = io.Copy(out, in)
		return err
	}); err != nil {
		t.Fatalf("failed to copy catalog/ beside test binary: %v", err)
	}
}

func TestCLI_E2E(t *testing.T) {
	// 1. Find repository root
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get wd: %v", err)
	}
	repoRoot := wd
	for {
		if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(repoRoot)
		if parent == repoRoot {
			t.Fatalf("Could not find repo root containing go.mod from %s", wd)
		}
		repoRoot = parent
	}

	// 2. Build the Go binary
	tempBinDir, err := os.MkdirTemp("", "asi-bin-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp bin dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tempBinDir) }()

	binName := "asi"
	if runtime.GOOS == "windows" {
		binName = "asi.exe"
	}
	binPath := filepath.Join(tempBinDir, binName)

	t.Logf("Building test binary: %s", binPath)
	buildCmd := exec.Command("go", "build", "-o", binPath, filepath.Join(repoRoot, "cmd", "asi", "main.go"))
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		t.Fatalf("Failed to build Go binary: %v", err)
	}
	copyCatalogBeside(t, repoRoot, tempBinDir)

	// 3. Create a temporary target repo workspace
	targetWorkspace, err := os.MkdirTemp("", "asi-target-repo-*")
	if err != nil {
		t.Fatalf("Failed to create target workspace: %v", err)
	}
	defer func() { _ = os.RemoveAll(targetWorkspace) }()
	t.Logf("Target workspace created at: %s", targetWorkspace)

	// Helper to run the test binary in the target workspace
	runASI := func(args ...string) (string, string, error) {
		cmd := exec.Command(binPath, args...)
		cmd.Dir = targetWorkspace
		cmd.Env = append(os.Environ(),
			// Mocks the tui schtasks check AND suppresses all real service
			// mutations in internal/runtime/service — without it, install
			// re-registers the developer's real asi-daemon task against this
			// test's temp binary and uninstall deletes the task outright.
			"ASI_MOCK_SCHEDULER_CHECK=1",
		)

		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	// --- STEP 1: Run sync ---
	t.Log("E2E Step 1: Running sync")
	stdout, stderr, err := runASI("sync", "claude")
	t.Logf("Sync Stdout: %s\nSync Stderr: %s", stdout, stderr)
	if err != nil {
		t.Fatalf("asi sync failed: %v", err)
	}

	// --- STEP 2: Run install ---
	t.Log("E2E Step 2: Running install")
	stdout, stderr, err = runASI("install", "agnostic,claude", "--scope", "local", "--non-interactive", "--install-schedules")
	t.Logf("Install Stdout: %s\nInstall Stderr: %s", stdout, stderr)
	if err != nil {
		t.Fatalf("asi install failed: %v", err)
	}

	// Verify that assets exist
	agentsDir := filepath.Join(targetWorkspace, ".agents")
	claudeDir := filepath.Join(targetWorkspace, ".claude")
	manifestPath := filepath.Join(targetWorkspace, ".asi", "installed.json")

	if _, err := os.Stat(agentsDir); os.IsNotExist(err) {
		t.Error("Expected .agents/ directory to be installed")
	}
	if _, err := os.Stat(claudeDir); os.IsNotExist(err) {
		t.Error("Expected .claude/ directory to be installed")
	}
	if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
		t.Error("Expected installed.json manifest file to exist")
	} else {
		// Verify manifest contents
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatalf("Failed to read manifest: %v", err)
		}
		var manifest struct {
			Assets []struct {
				Type string `json:"type"`
				Path string `json:"path"`
			} `json:"assets"`
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			t.Fatalf("Failed to parse manifest: %v", err)
		}
		if len(manifest.Assets) == 0 {
			t.Error("Manifest contains no assets")
		}
	}

	// --- STEP 3: Run status ---
	t.Log("E2E Step 3: Running status")
	stdout, stderr, err = runASI("status", "--scope", "local")
	if err != nil {
		t.Fatalf("asi status failed: %v\nStdout: %s\nStderr: %s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "Scope: local") {
		t.Errorf("Expected status report to contain 'Scope: local', got: %s", stdout)
	}

	// --- STEP 4: Run list ---
	t.Log("E2E Step 4: Running list")
	stdout, stderr, err = runASI("list")
	if err != nil {
		t.Fatalf("asi list failed: %v\nStdout: %s\nStderr: %s", err, stdout, stderr)
	}
	if !strings.Contains(stdout, "=== Agents ===") {
		t.Errorf("Expected list to contain '=== Agents ===', got: %s", stdout)
	}

	// --- STEP 4b: Run wezterm-status with an invalid state ---
	t.Log("E2E Step 4b: Running wezterm-status with an invalid state")
	stdout, stderr, err = runASI("wezterm-status", "BOGUS")
	if err == nil {
		t.Fatalf("expected asi wezterm-status BOGUS to fail, got stdout: %s stderr: %s", stdout, stderr)
	}
	if !strings.Contains(stderr, "invalid wezterm agent_status") {
		t.Errorf("expected stderr to explain the invalid state, got: %s", stderr)
	}

	// --- STEP 5: Run uninstall ---
	t.Log("E2E Step 5: Running uninstall")
	stdout, stderr, err = runASI("uninstall", "--scope", "local")
	t.Logf("Uninstall Stdout: %s\nUninstall Stderr: %s", stdout, stderr)
	if err != nil {
		t.Fatalf("asi uninstall failed: %v", err)
	}

	// Verify cleanup
	if _, err := os.Stat(claudeDir); err == nil {
		// Verify if files inside are removed
		files, _ := filepath.Glob(filepath.Join(claudeDir, "*"))
		if len(files) > 0 {
			t.Errorf("Expected .claude/ to be cleaned up, found files: %v", files)
		}
	}
	if _, err := os.Stat(manifestPath); err == nil {
		t.Error("Expected installed.json manifest file to be deleted")
	}
}

// TestCLI_InstallScopeBoth_ManifestIsolation proves that `install --scope
// both` writes a global manifest containing only global-scope assets — no
// repo-local paths (IP-ASI-FIX-J deliverable 1). Must fail against the
// pre-fix code, which accumulates installedAssets across both scope
// iterations and hands the combined (local+global) slice to the global
// WriteManifests/PruneOrphans call.
func TestCLI_InstallScopeBoth_ManifestIsolation(t *testing.T) {
	// 1. Find repository root.
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get wd: %v", err)
	}
	repoRoot := wd
	for {
		if _, err := os.Stat(filepath.Join(repoRoot, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(repoRoot)
		if parent == repoRoot {
			t.Fatalf("Could not find repo root containing go.mod from %s", wd)
		}
		repoRoot = parent
	}

	// 2. Build the Go binary.
	tempBinDir, err := os.MkdirTemp("", "asi-bin-scope-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp bin dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(tempBinDir) }()

	binName := "asi"
	if runtime.GOOS == "windows" {
		binName = "asi.exe"
	}
	binPath := filepath.Join(tempBinDir, binName)

	buildCmd := exec.Command("go", "build", "-o", binPath, filepath.Join(repoRoot, "cmd", "asi", "main.go"))
	buildCmd.Stdout = os.Stdout
	buildCmd.Stderr = os.Stderr
	if err := buildCmd.Run(); err != nil {
		t.Fatalf("Failed to build Go binary: %v", err)
	}
	copyCatalogBeside(t, repoRoot, tempBinDir)

	// 3. Isolated local ("repo") workspace and fake global home — neither
	// is the developer's real home directory, so a bug that mis-scopes
	// assets is detectable without touching real user state.
	targetWorkspace, err := os.MkdirTemp("", "asi-scope-both-repo-*")
	if err != nil {
		t.Fatalf("Failed to create target workspace: %v", err)
	}
	defer func() { _ = os.RemoveAll(targetWorkspace) }()

	fakeHome, err := os.MkdirTemp("", "asi-scope-both-home-*")
	if err != nil {
		t.Fatalf("Failed to create fake home dir: %v", err)
	}
	defer func() { _ = os.RemoveAll(fakeHome) }()

	runASI := func(args ...string) (string, string, error) {
		cmd := exec.Command(binPath, args...)
		cmd.Dir = targetWorkspace
		cmd.Env = append(os.Environ(),
			"ASI_MOCK_SCHEDULER_CHECK=1",
			// Redirect "global" scope resolution into an isolated fake home
			// so this test can never touch the developer's real ~/.claude
			// or ~/.asi.
			"HOME="+fakeHome,
			"USERPROFILE="+fakeHome,
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		err := cmd.Run()
		return stdout.String(), stderr.String(), err
	}

	stdout, stderr, err := runASI("sync", "claude")
	if err != nil {
		t.Fatalf("asi sync failed: %v\nStdout: %s\nStderr: %s", err, stdout, stderr)
	}

	stdout, stderr, err = runASI("install", "agnostic,claude", "--scope", "both", "--non-interactive")
	if err != nil {
		t.Fatalf("asi install --scope both failed: %v\nStdout: %s\nStderr: %s", err, stdout, stderr)
	}

	globalManifestPath := filepath.Join(fakeHome, ".asi", "installed.json")
	data, err := os.ReadFile(globalManifestPath)
	if err != nil {
		t.Fatalf("failed to read global manifest %s: %v", globalManifestPath, err)
	}
	var manifest struct {
		Assets []struct {
			Type string `json:"type"`
			Path string `json:"path"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("failed to parse global manifest: %v", err)
	}
	if len(manifest.Assets) == 0 {
		t.Fatal("global manifest contains no assets")
	}

	repoAbs, err := filepath.Abs(targetWorkspace)
	if err != nil {
		t.Fatalf("failed to resolve target workspace abs path: %v", err)
	}
	for _, a := range manifest.Assets {
		p := a.Path
		if !filepath.IsAbs(p) {
			p = filepath.Join(targetWorkspace, p)
		}
		rel, err := filepath.Rel(repoAbs, p)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Errorf("global manifest contains a repo-local asset: type=%s path=%s", a.Type, a.Path)
		}
	}
}
