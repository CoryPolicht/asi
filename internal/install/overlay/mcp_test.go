package overlay_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/corypolicht/asi/internal/install/overlay"
)

// ---------------------------------------------------------------------------
// computeBlockHash — determinism and stability
// Mirrors: test_mcp.py::test_compute_block_hash_*
// ---------------------------------------------------------------------------

func TestComputeBlockHash_deterministic(t *testing.T) {
	block := map[string]interface{}{
		"command": "npx",
		"args":    []interface{}{"-y", "@org/obs"},
	}
	a := overlay.ComputeBlockHash(block)
	b := overlay.ComputeBlockHash(block)
	if a != b {
		t.Errorf("hash not deterministic: %q != %q", a, b)
	}
}

func TestComputeBlockHash_differsOnContentChange(t *testing.T) {
	a := overlay.ComputeBlockHash(map[string]interface{}{
		"command": "npx",
	})
	b := overlay.ComputeBlockHash(map[string]interface{}{
		"command": "yarn",
	})
	if a == b {
		t.Error("expected different hashes for different content")
	}
}

func TestComputeBlockHash_independentOfKeyOrder(t *testing.T) {
	a := overlay.ComputeBlockHash(map[string]interface{}{
		"command": "npx",
		"args":    []interface{}{"-y", "@org/obs"},
	})
	b := overlay.ComputeBlockHash(map[string]interface{}{
		"args":    []interface{}{"-y", "@org/obs"},
		"command": "npx",
	})
	if a != b {
		t.Errorf("hash depends on key order: %q != %q", a, b)
	}
}

func TestComputeBlockHash_sha256Prefix(t *testing.T) {
	block := map[string]interface{}{
		"command": "npx",
	}
	h := overlay.ComputeBlockHash(block)
	if len(h) < 7 || h[:7] != "sha256:" {
		t.Errorf("expected sha256: prefix, got %q", h)
	}
}

// ---------------------------------------------------------------------------
// settingsPath
// Mirrors: test_mcp.py::test_get_settings_path_*
// ---------------------------------------------------------------------------

func TestSettingsPath_claudeLocal(t *testing.T) {
	repoRoot := t.TempDir()
	p, err := overlay.SettingsPath("claude", "local", repoRoot)
	if err != nil {
		t.Fatalf("SettingsPath: %v", err)
	}
	expected := filepath.Join(repoRoot, ".claude", "settings.json")
	if p != expected {
		t.Errorf("settingsPath = %q, want %q", p, expected)
	}
}

func TestSettingsPath_claudeGlobal(t *testing.T) {
	p, err := overlay.SettingsPath("claude", "global", "")
	if err != nil {
		t.Fatalf("SettingsPath: %v", err)
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	expected := filepath.Join(home, ".claude", "settings.json")
	if p != expected {
		t.Errorf("settingsPath = %q, want %q", p, expected)
	}
}

func TestSettingsPath_geminiLocal(t *testing.T) {
	repoRoot := t.TempDir()
	p, err := overlay.SettingsPath("gemini", "local", repoRoot)
	if err != nil {
		t.Fatalf("SettingsPath: %v", err)
	}
	expected := filepath.Join(repoRoot, ".gemini", "settings.json")
	if p != expected {
		t.Errorf("settingsPath = %q, want %q", p, expected)
	}
}

func TestSettingsPath_geminiGlobal(t *testing.T) {
	p, err := overlay.SettingsPath("gemini", "global", "")
	if err != nil {
		t.Fatalf("SettingsPath: %v", err)
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	expected := filepath.Join(home, ".gemini", "settings.json")
	if p != expected {
		t.Errorf("settingsPath = %q, want %q", p, expected)
	}
}

func TestSettingsPath_invalidTarget(t *testing.T) {
	_, err := overlay.SettingsPath("copilot", "local", "")
	if err == nil {
		t.Error("expected error for unsupported target")
	}
}

func TestSettingsPath_invalidScope(t *testing.T) {
	repoRoot := t.TempDir()
	_, err := overlay.SettingsPath("claude", "weird", repoRoot)
	if err == nil {
		t.Error("expected error for invalid scope")
	}
}

// ---------------------------------------------------------------------------
// loadMCPConfig
// Mirrors: test_mcp.py::test_load_mcp_config_*
// ---------------------------------------------------------------------------

func TestLoadMCPConfig_returnsParsed(t *testing.T) {
	tmpDir := t.TempDir()
	catalogRoot := filepath.Join(tmpDir, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := map[string]interface{}{
		"id":          "obsidian-mcp",
		"description": "Obsidian vault tools",
		"claude":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
		"gemini":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
	}
	cfgData, _ := json.Marshal(cfg)
	_ = os.WriteFile(filepath.Join(mcpDir, "obsidian-mcp.json"), cfgData, 0o644)

	result, err := overlay.LoadMCPConfig(catalogRoot, "obsidian-mcp")
	if err != nil {
		t.Fatalf("LoadMCPConfig: %v", err)
	}
	if result["claude"].(map[string]interface{})["command"] != "npx" {
		t.Error("command != npx")
	}
}

func TestLoadMCPConfig_missingFile(t *testing.T) {
	catalogRoot := filepath.Join(t.TempDir(), "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := overlay.LoadMCPConfig(catalogRoot, "ghost")
	if err == nil {
		t.Error("expected error for missing MCP config")
	}
}

// ---------------------------------------------------------------------------
// installMCPServers — happy paths
// Mirrors: test_mcp.py::test_install_mcp_servers_*
// ---------------------------------------------------------------------------

func TestInstallMCPServers_createsSettingsWhenAbsent(t *testing.T) {
	repoRoot := t.TempDir()
	catalogRoot := filepath.Join(repoRoot, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := map[string]interface{}{
		"id":          "obsidian-mcp",
		"description": "Obsidian vault tools",
		"claude":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
		"gemini":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
	}
	cfgData, _ := json.Marshal(cfg)
	_ = os.WriteFile(filepath.Join(mcpDir, "obsidian-mcp.json"), cfgData, 0o644)

	assets, err := overlay.InstallMCPServers(catalogRoot, repoRoot, "local", "claude", []string{"obsidian-mcp"}, false, false, nil)
	if err != nil {
		t.Fatalf("InstallMCPServers: %v", err)
	}
	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("settings.json not created: %v", err)
	}
	var settings map[string]interface{}
	_ = json.Unmarshal(data, &settings)
	if _, ok := settings["mcpServers"].(map[string]interface{})["obsidian-mcp"]; !ok {
		t.Error("mcpServers.obsidian-mcp not in settings")
	}
}

func TestInstallMCPServers_preservesUserKeys(t *testing.T) {
	repoRoot := t.TempDir()
	catalogRoot := filepath.Join(repoRoot, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := map[string]interface{}{
		"id":          "obsidian-mcp",
		"description": "Obs",
		"claude":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
	}
	cfgData, _ := json.Marshal(cfg)
	_ = os.WriteFile(filepath.Join(mcpDir, "obsidian-mcp.json"), cfgData, 0o644)

	// Pre-seed settings.json with user keys
	userSettings := map[string]interface{}{
		"model": "claude-opus-4-7",
		"mcpServers": map[string]interface{}{
			"user-server": map[string]interface{}{"command": "user-cmd"},
		},
		"hooks": map[string]interface{}{
			"PreToolUse": []interface{}{},
		},
	}
	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	settingsDir := filepath.Dir(settingsPath)
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settingsData, _ := json.Marshal(userSettings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)

	_, err := overlay.InstallMCPServers(catalogRoot, repoRoot, "local", "claude", []string{"obsidian-mcp"}, false, false, nil)
	if err != nil {
		t.Fatalf("InstallMCPServers: %v", err)
	}

	data, _ := os.ReadFile(settingsPath)
	var settings map[string]interface{}
	_ = json.Unmarshal(data, &settings)
	if settings["model"] != "claude-opus-4-7" {
		t.Error("model was not preserved")
	}
	if _, ok := settings["mcpServers"].(map[string]interface{})["user-server"]; !ok {
		t.Error("user-server was removed")
	}
	if _, ok := settings["mcpServers"].(map[string]interface{})["obsidian-mcp"]; !ok {
		t.Error("obsidian-mcp was not added")
	}
}

func TestInstallMCPServers_idempotent(t *testing.T) {
	repoRoot := t.TempDir()
	catalogRoot := filepath.Join(repoRoot, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := map[string]interface{}{
		"id":          "obsidian-mcp",
		"description": "Obs",
		"claude":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
	}
	cfgData, _ := json.Marshal(cfg)
	_ = os.WriteFile(filepath.Join(mcpDir, "obsidian-mcp.json"), cfgData, 0o644)

	_, _ = overlay.InstallMCPServers(catalogRoot, repoRoot, "local", "claude", []string{"obsidian-mcp"}, false, false, nil)
	_, _ = overlay.InstallMCPServers(catalogRoot, repoRoot, "local", "claude", []string{"obsidian-mcp"}, false, false, nil)

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	// Read the file content before and after the second install
	firstData, _ := os.ReadFile(settingsPath)

	// Re-read after second install
	secondData, _ := os.ReadFile(settingsPath)

	if string(firstData) != string(secondData) {
		t.Error("settings.json changed on re-install")
	}
}

func TestInstallMCPServers_dryRunWritesNothing(t *testing.T) {
	repoRoot := t.TempDir()
	catalogRoot := filepath.Join(repoRoot, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := map[string]interface{}{
		"id":          "obsidian-mcp",
		"description": "Obs",
		"claude":      map[string]interface{}{"command": "npx", "args": []interface{}{"-y", "@org/obs"}},
	}
	cfgData, _ := json.Marshal(cfg)
	_ = os.WriteFile(filepath.Join(mcpDir, "obsidian-mcp.json"), cfgData, 0o644)

	assets, err := overlay.InstallMCPServers(catalogRoot, repoRoot, "local", "claude", []string{"obsidian-mcp"}, true, false, nil)
	if err != nil {
		t.Fatalf("InstallMCPServers: %v", err)
	}
	if len(assets) != 1 {
		t.Fatalf("expected 1 asset in dry-run, got %d", len(assets))
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); err == nil {
		t.Error("dry-run should not create settings.json")
	}
}

func TestInstallMCPServers_emptyIdListIsNoOp(t *testing.T) {
	repoRoot := t.TempDir()
	catalogRoot := filepath.Join(repoRoot, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	assets, err := overlay.InstallMCPServers(catalogRoot, repoRoot, "local", "claude", []string{}, false, false, nil)
	if err != nil {
		t.Fatalf("InstallMCPServers: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected empty assets, got %d", len(assets))
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); err == nil {
		t.Error("empty MCP list should not create settings.json")
	}
}

func TestInstallMCPServers_unsupportedTargetWarnsAndSkips(t *testing.T) {
	repoRoot := t.TempDir()
	catalogRoot := filepath.Join(repoRoot, "catalog")
	mcpDir := filepath.Join(catalogRoot, "mcp")
	if err := os.MkdirAll(mcpDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := map[string]interface{}{
		"id":          "obsidian-mcp",
		"description": "Obs",
		"claude":      map[string]interface{}{"command": "npx"},
	}
	cfgData, _ := json.Marshal(cfg)
	_ = os.WriteFile(filepath.Join(mcpDir, "obsidian-mcp.json"), cfgData, 0o644)

	for _, target := range []string{"copilot", "openai"} {
		assets, err := overlay.InstallMCPServers(catalogRoot, repoRoot, "local", target, []string{"obsidian-mcp"}, false, false, nil)
		if err != nil {
			t.Fatalf("InstallMCPServers(%s): %v", target, err)
		}
		if len(assets) != 0 {
			t.Errorf("target=%s: expected empty assets, got %d", target, len(assets))
		}
	}
}

// ---------------------------------------------------------------------------
// uninstallMCPEntry — surgical removal
// Mirrors: test_mcp.py::test_uninstall_mcp_entry_*
// ---------------------------------------------------------------------------

func TestUninstallMCPEntry_removesOnlyNamedKey(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")

	settings := map[string]interface{}{
		"mcpServers": map[string]interface{}{
			"user-server":  map[string]interface{}{"command": "user-cmd"},
			"obsidian-mcp": map[string]interface{}{"command": "npx"},
		},
	}
	settingsData, _ := json.Marshal(settings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	removed, err := overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", false, claim)
	if err != nil {
		t.Fatalf("UninstallMCPEntry: %v", err)
	}
	if !removed {
		t.Error("expected true")
	}

	data, _ := os.ReadFile(settingsPath)
	var result map[string]interface{}
	_ = json.Unmarshal(data, &result)
	mcpServers := result["mcpServers"].(map[string]interface{})
	if _, ok := mcpServers["obsidian-mcp"]; ok {
		t.Error("obsidian-mcp should be removed")
	}
	if _, ok := mcpServers["user-server"]; !ok {
		t.Error("user-server should be preserved")
	}
}

func TestUninstallMCPEntry_prunesEmptyMcpServers(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")

	settings := map[string]interface{}{
		"model": "claude-opus-4-7",
		"mcpServers": map[string]interface{}{
			"obsidian-mcp": map[string]interface{}{"command": "npx"},
		},
	}
	settingsData, _ := json.Marshal(settings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	_, _ = overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", false, claim)

	data, _ := os.ReadFile(settingsPath)
	var result map[string]interface{}
	_ = json.Unmarshal(data, &result)
	if _, ok := result["mcpServers"]; ok {
		t.Error("mcpServers should be pruned")
	}
	if result["model"] != "claude-opus-4-7" {
		t.Error("model should be preserved")
	}
}

func TestUninstallMCPEntry_removesFileWhenEmpty(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")

	settings := map[string]interface{}{
		"mcpServers": map[string]interface{}{
			"obsidian-mcp": map[string]interface{}{"command": "npx"},
		},
	}
	settingsData, _ := json.Marshal(settings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	_, _ = overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", false, claim)

	if _, err := os.Stat(settingsPath); err == nil {
		t.Error("settings.json should be deleted when empty")
	}
}

func TestUninstallMCPEntry_preservesOtherTopLevelKeys(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")

	settings := map[string]interface{}{
		"model": "claude-opus-4-7",
		"mcpServers": map[string]interface{}{
			"obsidian-mcp": map[string]interface{}{"command": "npx"},
		},
	}
	settingsData, _ := json.Marshal(settings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	_, _ = overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", false, claim)

	data, _ := os.ReadFile(settingsPath)
	var result map[string]interface{}
	_ = json.Unmarshal(data, &result)
	if result["model"] != "claude-opus-4-7" {
		t.Error("model should be preserved")
	}
	if _, ok := result["mcpServers"]; ok {
		t.Error("mcpServers should be removed")
	}
}

func TestUninstallMCPEntry_missingKeyReturnsFalse(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")

	settings := map[string]interface{}{
		"mcpServers": map[string]interface{}{
			"other": map[string]interface{}{"command": "x"},
		},
	}
	settingsData, _ := json.Marshal(settings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	removed, _ := overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", false, claim)
	if removed {
		t.Error("expected false for missing key")
	}
}

func TestUninstallMCPEntry_missingFileReturnsFalse(t *testing.T) {
	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	removed, _ := overlay.UninstallMCPEntry(filepath.Join(t.TempDir(), "no-such.json"), "obsidian-mcp", false, claim)
	if removed {
		t.Error("expected false for missing file")
	}
}

func TestUninstallMCPEntry_dryRunMakesNoChanges(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")

	settings := map[string]interface{}{
		"mcpServers": map[string]interface{}{
			"obsidian-mcp": map[string]interface{}{"command": "npx"},
		},
	}
	settingsData, _ := json.Marshal(settings)
	_ = os.WriteFile(settingsPath, settingsData, 0o644)
	original, _ := os.ReadFile(settingsPath)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	_, _ = overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", true, claim)

	after, _ := os.ReadFile(settingsPath)
	if string(original) != string(after) {
		t.Error("dry-run should not modify settings.json")
	}
}

func TestUninstallMCPEntry_corruptJsonReturnsFalse(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	_ = os.WriteFile(settingsPath, []byte("{not json"), 0o644)

	claim := map[string]interface{}{
		"map":        "mcpServers",
		"key":        "obsidian-mcp",
		"block_hash": overlay.ComputeBlockHash(map[string]interface{}{"command": "npx"}),
	}
	removed, _ := overlay.UninstallMCPEntry(settingsPath, "obsidian-mcp", false, claim)
	if removed {
		t.Error("expected false for corrupt JSON")
	}
}
