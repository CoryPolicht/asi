package agnostic

import (
	"os"
	"path/filepath"
	"testing"
)

// ---------------------------------------------------------------------------
// ScriptDestinations
// ---------------------------------------------------------------------------

func TestScriptDestinationsLocal(t *testing.T) {
	repoRoot := t.TempDir()
	dests := ScriptDestinations("local", repoRoot)
	if len(dests) != 1 {
		t.Fatalf("expected 1 dest, got %d", len(dests))
	}
	if dests[0] != filepath.Join(repoRoot, ".claude", "scripts") {
		t.Errorf("dest = %q, want %q", dests[0], filepath.Join(repoRoot, ".claude", "scripts"))
	}
}

func TestScriptDestinationsGlobal(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)
	repoRoot := t.TempDir()
	dests := ScriptDestinations("global", repoRoot)
	if len(dests) != 1 {
		t.Fatalf("expected 1 dest, got %d", len(dests))
	}
	if dests[0] != filepath.Join(fakeHome, ".claude", "scripts") {
		t.Errorf("dest = %q, want %q", dests[0], filepath.Join(fakeHome, ".claude", "scripts"))
	}
}

func TestScriptDestinationsBoth(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)
	repoRoot := t.TempDir()
	dests := ScriptDestinations("both", repoRoot)
	if len(dests) != 2 {
		t.Fatalf("expected 2 dest, got %d", len(dests))
	}
}

// ---------------------------------------------------------------------------
// InstallScripts
// ---------------------------------------------------------------------------

func TestInstallScriptsEmptyIDs(t *testing.T) {
	repoRoot := t.TempDir()
	assets, err := InstallScripts(t.TempDir(), repoRoot, "local", []string{}, false)
	if err != nil {
		t.Fatalf("InstallScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets, got %d", len(assets))
	}
}

func TestInstallScriptsMissingCatalogScriptsDir(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	_ = os.MkdirAll(catalogRoot, 0o755)
	repoRoot := t.TempDir()

	assets, err := InstallScripts(catalogRoot, repoRoot, "local", []string{"foo"}, false)
	if err != nil {
		t.Fatalf("InstallScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for missing scripts dir, got %d", len(assets))
	}
}

func TestInstallScriptsMissingScriptDir(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	scriptsDir := filepath.Join(catalogRoot, "scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	repoRoot := t.TempDir()

	assets, err := InstallScripts(catalogRoot, repoRoot, "local", []string{"nonexistent"}, false)
	if err != nil {
		t.Fatalf("InstallScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for missing script dir, got %d", len(assets))
	}
}

func TestInstallScriptsCopiesFiles(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	scriptsDir := filepath.Join(catalogRoot, "scripts", "test-scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptsDir, "run.ps1"), []byte("#!/usr/bin/env pwsh\necho hi"), 0o644)
	_ = os.WriteFile(filepath.Join(scriptsDir, "run.py"), []byte("#!/usr/bin/env python\nprint('hi')"), 0o644)

	// Subdirectory.
	subDir := filepath.Join(scriptsDir, "sub")
	_ = os.MkdirAll(subDir, 0o755)
	_ = os.WriteFile(filepath.Join(subDir, "nested.txt"), []byte("nested"), 0o644)

	repoRoot := t.TempDir()

	assets, err := InstallScripts(catalogRoot, repoRoot, "local", []string{"test-scripts"}, false)
	if err != nil {
		t.Fatalf("InstallScripts: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if assets[0].Type != "scripts" || assets[0].ID != "test-scripts" {
		t.Errorf("unexpected asset: %+v", assets[0])
	}

	dest := filepath.Join(repoRoot, ".claude", "scripts", "test-scripts")
	if !fileExists(t, dest) {
		t.Errorf("expected dest dir %s to exist", dest)
	}
	if !fileExists(t, filepath.Join(dest, "run.ps1")) {
		t.Error("expected run.ps1 to exist")
	}
	if !fileExists(t, filepath.Join(dest, "run.py")) {
		t.Error("expected run.py to exist")
	}
	if !fileExists(t, filepath.Join(dest, "sub", "nested.txt")) {
		t.Error("expected sub/nested.txt to exist")
	}
}

func TestInstallScriptsDryRun(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	scriptsDir := filepath.Join(catalogRoot, "scripts", "test-scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptsDir, "run.ps1"), []byte("#!/usr/bin/env pwsh\necho hi"), 0o644)

	repoRoot := t.TempDir()

	assets, err := InstallScripts(catalogRoot, repoRoot, "local", []string{"test-scripts"}, true)
	if err != nil {
		t.Fatalf("InstallScripts: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if assets[0].Type != "scripts" {
		t.Errorf("expected type scripts, got %s", assets[0].Type)
	}

	dest := filepath.Join(repoRoot, ".claude", "scripts", "test-scripts")
	if fileExists(t, dest) {
		t.Errorf("expected dest dir %s NOT to exist in dry-run", dest)
	}
}

func TestInstallScriptsBothScope(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	scriptsDir := filepath.Join(catalogRoot, "scripts", "test-scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptsDir, "run.ps1"), []byte("#!/usr/bin/env pwsh\necho hi"), 0o644)

	fakeHome := filepath.Join(tmp, "home")
	_ = os.MkdirAll(fakeHome, 0o755)
	t.Setenv("HOME", fakeHome)

	repoRoot := t.TempDir()

	assets, err := InstallScripts(catalogRoot, repoRoot, "both", []string{"test-scripts"}, false)
	if err != nil {
		t.Fatalf("InstallScripts: %v", err)
	}

	if len(assets) != 2 {
		t.Fatalf("expected 2 assets (local + global), got %d", len(assets))
	}

	// Check local dest.
	localDest := filepath.Join(repoRoot, ".claude", "scripts", "test-scripts")
	if !fileExists(t, localDest) {
		t.Errorf("expected local dest %s to exist", localDest)
	}
	// Check global dest.
	globalDest := filepath.Join(fakeHome, ".claude", "scripts", "test-scripts")
	if !fileExists(t, globalDest) {
		t.Errorf("expected global dest %s to exist", globalDest)
	}
}

// ---------------------------------------------------------------------------
// UninstallScripts
// ---------------------------------------------------------------------------

func TestUninstallScriptsEmptyIDs(t *testing.T) {
	destBase := filepath.Join(t.TempDir(), ".claude", "scripts")
	_ = os.MkdirAll(destBase, 0o755)
	assets, err := UninstallScripts([]string{}, destBase, false)
	if err != nil {
		t.Fatalf("UninstallScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets, got %d", len(assets))
	}
}

func TestUninstallScriptsRemovesDir(t *testing.T) {
	tmp := t.TempDir()
	destBase := filepath.Join(tmp, ".claude", "scripts")
	scriptDir := filepath.Join(destBase, "test-scripts")
	_ = os.MkdirAll(scriptDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptDir, "run.ps1"), []byte("#!/usr/bin/env pwsh\necho hi"), 0o644)

	assets, err := UninstallScripts([]string{"test-scripts"}, destBase, false)
	if err != nil {
		t.Fatalf("UninstallScripts: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if fileExists(t, scriptDir) {
		t.Errorf("expected %s to be removed", scriptDir)
	}
}

func TestUninstallScriptsDryRun(t *testing.T) {
	tmp := t.TempDir()
	destBase := filepath.Join(tmp, ".claude", "scripts")
	scriptDir := filepath.Join(destBase, "test-scripts")
	_ = os.MkdirAll(scriptDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptDir, "run.ps1"), []byte("#!/usr/bin/env pwsh\necho hi"), 0o644)

	assets, err := UninstallScripts([]string{"test-scripts"}, destBase, true)
	if err != nil {
		t.Fatalf("UninstallScripts: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if !fileExists(t, scriptDir) {
		t.Errorf("expected %s to exist in dry-run", scriptDir)
	}
}

func TestUninstallScriptsMissingDir(t *testing.T) {
	destBase := filepath.Join(t.TempDir(), ".claude", "scripts")
	_ = os.MkdirAll(destBase, 0o755)

	assets, err := UninstallScripts([]string{"nonexistent"}, destBase, false)
	if err != nil {
		t.Fatalf("UninstallScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for missing dir, got %d", len(assets))
	}
}

func TestUninstallScriptsMissingDestBase(t *testing.T) {
	destBase := filepath.Join(t.TempDir(), "nonexistent")
	assets, err := UninstallScripts([]string{"test-scripts"}, destBase, false)
	if err != nil {
		t.Fatalf("UninstallScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for missing dest base, got %d", len(assets))
	}
}
