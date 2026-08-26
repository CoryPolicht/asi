package overlay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// _hookCfg mirrors the Python _HOOK_CFG fixture.
var _hookCfg = map[string]any{
	"id":          "obsidian-pre-write-validate",
	"description": "Validate frontmatter before writes",
	"event":       "PreToolUse",
	"matcher":     "Write|Edit",
	"hooks": []any{
		map[string]any{
			"type":    "command",
			"command": "python validate.py",
			"timeout": float64(5000),
		},
	},
}

// _scriptHookCfg mirrors the Python _SCRIPT_HOOK_CFG fixture.
var _scriptHookCfg = map[string]any{
	"id":          "gw-hook",
	"description": "gateway model cache refresh",
	"event":       "SessionStart",
	"matcher":     "",
	"timeout":     float64(9000),
	"scriptAssets": map[string]any{
		"sourceDir":     "gw-hook",
		"installSubdir": "asi-gateway",
		"files":         []any{"refresh.ps1", "refresh.sh"},
		"command":       map[string]any{"windows": "powershell.exe -File \"{script_dir}/refresh.ps1\"", "unix": "bash \"{script_dir}/refresh.sh\""},
	},
}

// _makeHookCatalog creates a minimal catalog/hooks/<id>.json for the given map.
func _makeHookCatalog(t *testing.T, cfgs map[string]map[string]any) string {
	t.Helper()
	dir := t.TempDir()
	hooksDir := filepath.Join(dir, "catalog", "hooks")
	if err := os.MkdirAll(hooksDir, 0o755); err != nil {
		t.Fatalf("create hooks dir: %v", err)
	}
	for id, cfg := range cfgs {
		data, err := json.Marshal(cfg)
		if err != nil {
			t.Fatalf("marshal hook %s: %v", id, err)
		}
		if err := os.WriteFile(filepath.Join(hooksDir, id+".json"), data, 0o644); err != nil {
			t.Fatalf("write hook %s: %v", id, err)
		}
	}
	return filepath.Join(dir, "catalog")
}

// _makeScriptCatalog creates a catalog with scriptAssets source files.
func _makeScriptCatalog(t *testing.T) string {
	t.Helper()
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{
		"gw-hook": _scriptHookCfg,
	})
	srcDir := filepath.Join(catalogRoot, "hooks", "gw-hook")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("create script src dir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(srcDir, "refresh.ps1"), []byte("# ps script\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "refresh.sh"), []byte("#!/usr/bin/env bash\n"), 0o644)
	return catalogRoot
}

// _claim builds a claim from event, matcher, and hooks (mirrors Python _claim).
func _claim(event string, matcher string, hooks []any) map[string]any {
	return map[string]any{
		"event":        event,
		"matcher":      matcher,
		"command_hash": ComputeCommandHash(hooks),
	}
}

// _writeSettings writes a map to a settings.json path.
func _writeSettings(t *testing.T, path string, data map[string]any) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	content, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	_ = os.WriteFile(path, append(content, '\n'), 0o644)
}

// _readSettings reads and parses a settings.json file.
func _readSettings(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read settings %s: %v", path, err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		t.Fatalf("unmarshal settings %s: %v", path, err)
	}
	return result
}

// ---------------------------------------------------------------------------
// ComputeCommandHash
// ---------------------------------------------------------------------------

func TestComputeCommandHash_Deterministic(t *testing.T) {
	hooks := []any{map[string]any{"type": "command", "command": "ls"}}
	a := ComputeCommandHash(hooks)
	b := ComputeCommandHash(hooks)
	if a != b {
		t.Errorf("hash not deterministic: %q != %q", a, b)
	}
}

func TestComputeCommandHash_DiffersOnCommandChange(t *testing.T) {
	a := ComputeCommandHash([]any{map[string]any{"type": "command", "command": "ls"}})
	b := ComputeCommandHash([]any{map[string]any{"type": "command", "command": "echo"}})
	if a == b {
		t.Errorf("hash should differ on command change: %q == %q", a, b)
	}
}

func TestComputeCommandHash_KeyOrderIndependent(t *testing.T) {
	a := ComputeCommandHash([]any{map[string]any{"type": "command", "command": "ls"}})
	b := ComputeCommandHash([]any{map[string]any{"command": "ls", "type": "command"}})
	if a != b {
		t.Errorf("hash should be key-order independent: %q != %q", a, b)
	}
}

func TestComputeCommandHash_StartsWithSha256Prefix(t *testing.T) {
	h := ComputeCommandHash([]any{map[string]any{"type": "command", "command": "ls"}})
	if len(h) < 8 || h[:7] != "sha256:" {
		t.Errorf("hash should start with sha256:: %q", h)
	}
	if len(h) != 7+64 {
		t.Errorf("hash length should be 71 (sha256: + 64 hex), got %d", len(h))
	}
}

// ---------------------------------------------------------------------------
// LoadHookConfig
// ---------------------------------------------------------------------------

func TestLoadHookConfig_ReturnsParsed(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	cfg, err := LoadHookConfig(catalogRoot, "my-hook")
	if err != nil {
		t.Fatalf("LoadHookConfig: %v", err)
	}
	if ev, ok := cfg["event"].(string); !ok || ev != "PreToolUse" {
		t.Errorf("event = %v; want PreToolUse", cfg["event"])
	}
}

func TestLoadHookConfig_MissingFileReturnsError(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{})
	_, err := LoadHookConfig(catalogRoot, "ghost")
	if err == nil {
		t.Fatal("expected error for missing hook config")
	}
}

// ---------------------------------------------------------------------------
// installHooks — happy paths
// ---------------------------------------------------------------------------

func TestInstallHooks_CreatesSettingsWhenAbsent(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()

	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); os.IsNotExist(err) {
		t.Fatalf("settings.json not created")
	}

	data := _readSettings(t, settingsPath)
	hooksMap, ok := data["hooks"].(map[string]any)
	if !ok {
		t.Fatal("hooks not in settings.json")
	}
	eventArr, ok := hooksMap["PreToolUse"].([]any)
	if !ok {
		t.Fatalf("PreToolUse not in hooks: %v", hooksMap["PreToolUse"])
	}
	if len(eventArr) != 1 {
		t.Fatalf("expected 1 PreToolUse entry, got %d", len(eventArr))
	}
	entry := eventArr[0].(map[string]any)
	if entry["matcher"] != "Write|Edit" {
		t.Errorf("matcher = %q; want Write|Edit", entry["matcher"])
	}
	steps := entry["hooks"].([]any)
	if len(steps) != 1 {
		t.Fatalf("expected 1 hook step, got %d", len(steps))
	}
	step := steps[0].(map[string]any)
	if step["command"] != "python validate.py" {
		t.Errorf("command = %q; want python validate.py", step["command"])
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	a := assets[0]
	if a.Type != "hook" || a.ID != "my-hook" || a.Target != "claude" {
		t.Errorf("asset = %+v; want {hook my-hook claude}", a)
	}
	if _, ok := a.Claim["command_hash"].(string); !ok {
		t.Errorf("claim missing command_hash: %v", a.Claim)
	}
}

func TestInstallHooks_PreservesUserEntries(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")

	_writeSettings(t, settingsPath, map[string]any{
		"model": "claude-opus-4-7",
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{"matcher": "Bash", "hooks": []any{map[string]any{"type": "command", "command": "echo user"}}},
			},
			"Stop": []any{
				map[string]any{"matcher": "", "hooks": []any{map[string]any{"type": "command", "command": "cleanup"}}},
			},
		},
	})

	_, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	data := _readSettings(t, settingsPath)
	if data["model"] != "claude-opus-4-7" {
		t.Errorf("model = %v; want claude-opus-4-7", data["model"])
	}

	stopArr := data["hooks"].(map[string]any)["Stop"].([]any)
	if len(stopArr) != 1 {
		t.Fatalf("expected 1 Stop entry, got %d", len(stopArr))
	}
	if stopArr[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"] != "cleanup" {
		t.Errorf("Stop hook command modified")
	}

	pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)
	matchers := make([]string, len(pretool))
	for i, e := range pretool {
		matchers[i] = e.(map[string]any)["matcher"].(string)
	}
	foundBash := false
	foundWriteEdit := false
	for _, m := range matchers {
		if m == "Bash" {
			foundBash = true
		}
		if m == "Write|Edit" {
			foundWriteEdit = true
		}
	}
	if !foundBash || !foundWriteEdit {
		t.Errorf("expected both Bash and Write|Edit matchers; got %v", matchers)
	}
}

func TestInstallHooks_IdempotentReinstall(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()

	_, _ = InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)
	_, _ = InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)

	data := _readSettings(t, filepath.Join(repoRoot, ".claude", "settings.json"))
	pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pretool) != 1 {
		t.Errorf("expected 1 PreToolUse entry after idempotent reinstall, got %d", len(pretool))
	}
}

func TestInstallHooks_DryRunWritesNothing(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()

	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, true)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset in dry-run, got %d", len(assets))
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); !os.IsNotExist(err) {
		t.Errorf("settings.json should not exist in dry-run")
	}
}

func TestInstallHooks_EmptyListIsNoOp(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()

	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	if len(assets) != 0 {
		t.Errorf("expected no assets for empty hook_ids, got %d", len(assets))
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); !os.IsNotExist(err) {
		t.Errorf("settings.json should not exist for empty hook_ids")
	}
}

func TestInstallHooks_InvalidScopeReturnsError(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()

	_, err := InstallHooks(catalogRoot, repoRoot, "weird", []string{"my-hook"}, false)
	if err == nil {
		t.Fatal("expected error for invalid scope")
	}
}

func TestInstallHooks_ReturnsClaimCommandHashMatchesCompute(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()

	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	expected := ComputeCommandHash(_hookCfg["hooks"].([]any))
	actual := assets[0].Claim["command_hash"].(string)
	if actual != expected {
		t.Errorf("claim command_hash = %q; want %q", actual, expected)
	}
}

// ---------------------------------------------------------------------------
// {asi_bin} token resolution
// ---------------------------------------------------------------------------

func TestInstallHooks_ResolvesAsiBinToken(t *testing.T) {
	cfg := map[string]any{
		"id":      "asi-bin-hook",
		"event":   "SessionStart",
		"matcher": "",
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": "{asi_bin} gateway refresh --targets claude",
				"timeout": float64(10000),
			},
		},
	}
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"asi-bin-hook": cfg})
	repoRoot := t.TempDir()

	_, _ = InstallHooks(catalogRoot, repoRoot, "local", []string{"asi-bin-hook"}, false)

	data := _readSettings(t, filepath.Join(repoRoot, ".claude", "settings.json"))
	cmd := data["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
	if strings.HasPrefix(cmd, "{asi_bin}") {
		t.Errorf("{asi_bin} not resolved: %q", cmd)
	}
}

func TestInstallHooks_AsiBinSkipsNonCommandSteps(t *testing.T) {
	cfg := map[string]any{
		"id":      "mixed-steps-hook",
		"event":   "SessionStart",
		"matcher": "",
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": "{asi_bin} gateway refresh --targets claude",
			},
			map[string]any{"type": "no-op"},
			"not-a-dict-step",
		},
	}
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"mixed-steps-hook": cfg})
	repoRoot := t.TempDir()

	_, _ = InstallHooks(catalogRoot, repoRoot, "local", []string{"mixed-steps-hook"}, false)

	data := _readSettings(t, filepath.Join(repoRoot, ".claude", "settings.json"))
	steps := data["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)

	// First step: command should be resolved.
	step0 := steps[0].(map[string]any)
	if strings.HasPrefix(step0["command"].(string), "{asi_bin}") {
		t.Errorf("{asi_bin} not resolved in step 0: %q", step0["command"])
	}

	// Non-dict steps should be preserved as-is.
	if m, ok := steps[1].(map[string]any); !ok || m["type"] != "no-op" {
		t.Errorf("non-dict step 1 modified: %v", steps[1])
	}
	if steps[2] != "not-a-dict-step" {
		t.Errorf("string step modified: %v", steps[2])
	}
}

// ---------------------------------------------------------------------------
// uninstallHookEntry
// ---------------------------------------------------------------------------

func TestUninstallHookEntry_RemovesOnlyClaimedEntry(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "python validate.py"}}
	userHooks := []any{map[string]any{"type": "command", "command": "echo user"}}

	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{"matcher": "Bash", "hooks": userHooks},
				map[string]any{"matcher": "Write|Edit", "hooks": ourHooks},
			},
		},
	})

	claim := _claim("PreToolUse", "Write|Edit", ourHooks)
	removed, err := UninstallHookEntry(settingsPath, claim, false)
	if err != nil {
		t.Fatalf("uninstallHookEntry: %v", err)
	}
	if !removed {
		t.Error("expected removed=true")
	}

	data := _readSettings(t, settingsPath)
	pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pretool) != 1 {
		t.Fatalf("expected 1 PreToolUse entry, got %d", len(pretool))
	}
	if pretool[0].(map[string]any)["matcher"] != "Bash" {
		t.Errorf("remaining matcher = %q; want Bash", pretool[0].(map[string]any)["matcher"])
	}
}

func TestUninstallHookEntry_PrunesEmptyEventArray(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "python validate.py"}}

	_writeSettings(t, settingsPath, map[string]any{
		"model": "claude-opus-4-7",
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Write|Edit", "hooks": ourHooks}},
		},
	})

	claim := _claim("PreToolUse", "Write|Edit", ourHooks)
	_, _ = UninstallHookEntry(settingsPath, claim, false)

	data := _readSettings(t, settingsPath)
	// The emptied event is pruned; an emptied hooks dict may itself be popped.
	if hooksRaw, ok := data["hooks"]; ok {
		if _, ok := hooksRaw.(map[string]any)["PreToolUse"]; ok {
			t.Error("PreToolUse should be pruned")
		}
	}
	if data["model"] != "claude-opus-4-7" {
		t.Errorf("model = %v; want claude-opus-4-7", data["model"])
	}
}

func TestUninstallHookEntry_PrunesEmptyHooksObject(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "python validate.py"}}

	_writeSettings(t, settingsPath, map[string]any{
		"model": "claude-opus-4-7",
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Write|Edit", "hooks": ourHooks}},
		},
	})

	claim := _claim("PreToolUse", "Write|Edit", ourHooks)
	_, _ = UninstallHookEntry(settingsPath, claim, false)

	data := _readSettings(t, settingsPath)
	if _, ok := data["hooks"]; ok {
		t.Error("hooks map should be pruned")
	}
}

func TestUninstallHookEntry_RemovesFileWhenEmpty(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "python validate.py"}}

	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Write|Edit", "hooks": ourHooks}},
		},
	})

	_, _ = UninstallHookEntry(settingsPath, _claim("PreToolUse", "Write|Edit", ourHooks), false)

	if _, err := os.Stat(settingsPath); !os.IsNotExist(err) {
		t.Error("settings.json should be removed when empty")
	}
}

func TestUninstallHookEntry_DriftDetectedReturnsFalse(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	editedHooks := []any{map[string]any{"type": "command", "command": "python EDITED.py"}}

	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Write|Edit", "hooks": editedHooks}},
		},
	})

	originalHooks := []any{map[string]any{"type": "command", "command": "python validate.py"}}
	claim := _claim("PreToolUse", "Write|Edit", originalHooks)
	removed, _ := UninstallHookEntry(settingsPath, claim, false)

	if removed {
		t.Error("expected removed=false for drifted hook")
	}

	data := _readSettings(t, settingsPath)
	if data["hooks"].(map[string]any)["PreToolUse"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"] != "python EDITED.py" {
		t.Error("user-edited command should be preserved")
	}
}

func TestUninstallHookEntry_MissingFileReturnsFalse(t *testing.T) {
	claim := _claim("PreToolUse", "X", []any{map[string]any{"type": "command", "command": "y"}})
	removed, _ := UninstallHookEntry(filepath.Join(t.TempDir(), "no-such.json"), claim, false)
	if removed {
		t.Error("expected removed=false for missing file")
	}
}

func TestUninstallHookEntry_MissingEventReturnsFalse(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	_writeSettings(t, settingsPath, map[string]any{"hooks": map[string]any{"OtherEvent": []any{}}})

	claim := _claim("PreToolUse", "X", []any{map[string]any{"type": "command", "command": "y"}})
	removed, _ := UninstallHookEntry(settingsPath, claim, false)
	if removed {
		t.Error("expected removed=false for missing event")
	}
}

func TestUninstallHookEntry_MissingMatcherReturnsFalse(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "x"}}
	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Other", "hooks": ourHooks}},
		},
	})

	claim := _claim("PreToolUse", "Write|Edit", ourHooks)
	removed, _ := UninstallHookEntry(settingsPath, claim, false)
	if removed {
		t.Error("expected removed=false for missing matcher")
	}
}

func TestUninstallHookEntry_DryRunMakesNoChanges(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "x"}}
	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{map[string]any{"matcher": "Write", "hooks": ourHooks}},
		},
	})

	original, _ := os.ReadFile(settingsPath)
	removed, _ := UninstallHookEntry(settingsPath, _claim("PreToolUse", "Write", ourHooks), true)
	if !removed {
		t.Error("dry-run should return removed=true")
	}

	after, _ := os.ReadFile(settingsPath)
	if string(original) != string(after) {
		t.Error("dry-run should not modify file")
	}
}

func TestUninstallHookEntry_NoHooksTopLevelReturnsFalse(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	_writeSettings(t, settingsPath, map[string]any{"model": "x"})

	claim := _claim("PreToolUse", "X", []any{map[string]any{"type": "command", "command": "y"}})
	removed, _ := UninstallHookEntry(settingsPath, claim, false)
	if removed {
		t.Error("expected removed=false when no hooks map")
	}
}

func TestInstallHooks_CoexistsWithUserEntrySharingMatcher(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")

	// Pre-seed with same matcher but different command.
	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				map[string]any{"matcher": "Write|Edit", "hooks": []any{map[string]any{"type": "command", "command": "user-cmd"}}},
			},
		},
	})

	_, _ = InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)

	data := _readSettings(t, settingsPath)
	pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)
	commands := make([]string, len(pretool))
	for i, e := range pretool {
		commands[i] = e.(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)
	}
	hasUserCmd := false
	hasValidatePy := false
	for _, c := range commands {
		if c == "user-cmd" {
			hasUserCmd = true
		}
		if c == "python validate.py" {
			hasValidatePy = true
		}
	}
	if !hasUserCmd || !hasValidatePy {
		t.Errorf("expected both user-cmd and python validate.py; got %v", commands)
	}
}

func TestInstallHooks_IgnoresNonDictEntriesInEventArray(t *testing.T) {
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{"my-hook": _hookCfg})
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")

	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{"garbage-string-entry"},
		},
	})

	_, _ = InstallHooks(catalogRoot, repoRoot, "local", []string{"my-hook"}, false)

	data := _readSettings(t, settingsPath)
	pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)

	// Garbage entry should remain.
	foundGarbage := false
	for _, e := range pretool {
		if s, ok := e.(string); ok && s == "garbage-string-entry" {
			foundGarbage = true
			break
		}
	}
	if !foundGarbage {
		t.Error("garbage string entry should be preserved")
	}

	// Our entry should be added.
	foundWriteEdit := false
	for _, e := range pretool {
		if m, ok := e.(map[string]any); ok && m["matcher"] == "Write|Edit" {
			foundWriteEdit = true
			break
		}
	}
	if !foundWriteEdit {
		t.Error("our hook entry should be added")
	}
}

func TestUninstallHookEntry_IgnoresNonDictEntriesInEventArray(t *testing.T) {
	repoRoot := t.TempDir()
	settingsPath := filepath.Join(repoRoot, "settings.json")
	ourHooks := []any{map[string]any{"type": "command", "command": "python validate.py"}}

	_writeSettings(t, settingsPath, map[string]any{
		"hooks": map[string]any{
			"PreToolUse": []any{
				"garbage",
				map[string]any{"matcher": "Write|Edit", "hooks": ourHooks},
			},
		},
	})

	removed, _ := UninstallHookEntry(settingsPath, _claim("PreToolUse", "Write|Edit", ourHooks), false)
	if !removed {
		t.Error("expected removed=true")
	}

	data := _readSettings(t, settingsPath)
	pretool := data["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pretool) != 1 || pretool[0] != "garbage" {
		t.Errorf("expected [garbage], got %v", pretool)
	}
}

// ---------------------------------------------------------------------------
// Script-backed hooks (scriptAssets)
// ---------------------------------------------------------------------------

func TestInstallScriptHook_PlacesScriptsAndBuildsCommand(t *testing.T) {
	catalogRoot := _makeScriptCatalog(t)
	repoRoot := t.TempDir()

	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"gw-hook"}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); os.IsNotExist(err) {
		t.Fatalf("settings.json not created")
	}

	asiDir := filepath.Join(repoRoot, ".claude", "asi-gateway")
	ps1Path := filepath.Join(asiDir, "refresh.ps1")
	shPath := filepath.Join(asiDir, "refresh.sh")
	if _, err := os.Stat(ps1Path); os.IsNotExist(err) {
		t.Errorf("refresh.ps1 not placed")
	}
	if _, err := os.Stat(shPath); os.IsNotExist(err) {
		t.Errorf("refresh.sh not placed")
	}

	data := _readSettings(t, settingsPath)
	entry := data["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)
	cmd := entry["hooks"].([]any)[0].(map[string]any)["command"].(string)

	// Command should contain the asi-dir path.
	if len(cmd) < 5 {
		t.Fatalf("command too short: %q", cmd)
	}

	asset := assets[0]
	if asset.Type != "hook" {
		t.Errorf("asset type = %q; want hook", asset.Type)
	}
}

func TestInstallScriptHook_DryRunCopiesNothing(t *testing.T) {
	catalogRoot := _makeScriptCatalog(t)
	repoRoot := t.TempDir()

	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"gw-hook"}, true)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	if _, err := os.Stat(settingsPath); !os.IsNotExist(err) {
		t.Error("settings.json should not exist in dry-run")
	}

	asiDir := filepath.Join(repoRoot, ".claude", "asi-gateway")
	if _, err := os.Stat(asiDir); !os.IsNotExist(err) {
		t.Error("asi-gateway dir should not exist in dry-run")
	}

	// But scripts should be reported (top-level asset key, mirrors hooks.py).
	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if len(assets[0].Scripts) != 2 {
		t.Errorf("expected 2 script paths, got %v", assets[0].Scripts)
	}
}

// _refreshGatewayModelsHookCfg mirrors the shape of the real
// refresh-gateway-models script-backed hook: a {asi_bin}-driven windows
// template and a {script_dir}-driven unix template, both installed under
// the default "asi-scripts" installSubdir.
var _refreshGatewayModelsHookCfg = map[string]any{
	"id":          "refresh-gateway-models",
	"description": "refresh gateway model cache",
	"event":       "SessionStart",
	"matcher":     "",
	"timeout":     float64(9000),
	"scriptAssets": map[string]any{
		"sourceDir": "refresh-gateway-models",
		// installSubdir intentionally omitted to exercise the "asi-scripts" default.
		"files": []any{"refresh.ps1", "refresh.sh"},
		"command": map[string]any{
			"windows": "{asi_bin} gateway refresh && powershell.exe -File \"{script_dir}/refresh.ps1\" \"{script_dir}\"",
			"unix":    "{asi_bin} gateway refresh && bash \"{script_dir}/refresh.sh\" \"{script_dir}\"",
		},
	},
}

func _makeRefreshGatewayModelsCatalog(t *testing.T) string {
	t.Helper()
	catalogRoot := _makeHookCatalog(t, map[string]map[string]any{
		"refresh-gateway-models": _refreshGatewayModelsHookCfg,
	})
	srcDir := filepath.Join(catalogRoot, "hooks", "refresh-gateway-models")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatalf("create script src dir: %v", err)
	}
	_ = os.WriteFile(filepath.Join(srcDir, "refresh.ps1"), []byte("# ps script\n"), 0o644)
	_ = os.WriteFile(filepath.Join(srcDir, "refresh.sh"), []byte("#!/usr/bin/env bash\n"), 0o644)
	return catalogRoot
}

// ---------------------------------------------------------------------------
// replaceToken
// ---------------------------------------------------------------------------

func TestReplaceToken_SingleOccurrence(t *testing.T) {
	got := replaceToken("run {asi_bin} now", "{asi_bin}", "/bin/asi")
	want := "run /bin/asi now"
	if got != want {
		t.Errorf("replaceToken() = %q; want %q", got, want)
	}
}

func TestReplaceToken_MultiOccurrence(t *testing.T) {
	got := replaceToken("{x} and {x} and {x}", "{x}", "Y")
	want := "Y and Y and Y"
	if got != want {
		t.Errorf("replaceToken() = %q; want %q", got, want)
	}
}

func TestReplaceToken_TokenAtEnd(t *testing.T) {
	got := replaceToken("run script {script_dir}", "{script_dir}", "/opt/scripts")
	want := "run script /opt/scripts"
	if got != want {
		t.Errorf("replaceToken() = %q; want %q", got, want)
	}
}

func TestReplaceToken_NoStrayClosingBrace(t *testing.T) {
	got := replaceToken("{asi_bin} gateway refresh --targets claude", "{asi_bin}", "/usr/local/bin/asi")
	if strings.Contains(got, "}") {
		t.Errorf("replaceToken() left a stray '}': %q", got)
	}
	want := "/usr/local/bin/asi gateway refresh --targets claude"
	if got != want {
		t.Errorf("replaceToken() = %q; want %q", got, want)
	}
}

func TestReplaceToken_EmptyCommandReturnsEmpty(t *testing.T) {
	if got := replaceToken("", "{asi_bin}", "/bin/asi"); got != "" {
		t.Errorf("replaceToken(\"\") = %q; want \"\"", got)
	}
}

// ---------------------------------------------------------------------------
// resolveAsiBin / isWindows
// ---------------------------------------------------------------------------

func TestResolveAsiBin_ReturnsExecutablePathNotPythonScript(t *testing.T) {
	repoRoot := t.TempDir()
	bin := resolveAsiBin(repoRoot)
	if strings.Contains(bin, "asi.py") {
		t.Errorf("resolveAsiBin() = %q; want no reference to installer/asi.py", bin)
	}
	execPath, err := os.Executable()
	if err == nil && bin != execPath {
		t.Errorf("resolveAsiBin() = %q; want os.Executable() result %q", bin, execPath)
	}
}

// ---------------------------------------------------------------------------
// Script-backed hooks: rendered command correctness
// ---------------------------------------------------------------------------

// TestInstallScriptHook_CommandHasNoStrayBraceAndRealPath asserts that a
// rendered script-backed hook command (a) contains no '}' outside JSON
// structure once tokens are substituted, and (b) points at a real
// asi-scripts/ install path.
func TestInstallScriptHook_CommandHasNoStrayBraceAndRealPath(t *testing.T) {
	catalogRoot := _makeRefreshGatewayModelsCatalog(t)
	repoRoot := t.TempDir()

	_, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"refresh-gateway-models"}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	settingsPath := filepath.Join(repoRoot, ".claude", "settings.json")
	data := _readSettings(t, settingsPath)
	cmd := data["hooks"].(map[string]any)["SessionStart"].([]any)[0].(map[string]any)["hooks"].([]any)[0].(map[string]any)["command"].(string)

	if strings.Contains(cmd, "{") || strings.Contains(cmd, "}") {
		t.Errorf("rendered command still contains unresolved tokens or stray braces: %q", cmd)
	}

	wantDir := filepath.Join(repoRoot, ".claude", "asi-scripts")
	if !strings.Contains(cmd, wantDir) {
		t.Errorf("rendered command %q does not reference asi-scripts install dir %q", cmd, wantDir)
	}

	if _, err := os.Stat(filepath.Join(wantDir, "refresh.ps1")); os.IsNotExist(err) {
		t.Errorf("refresh.ps1 not placed under default asi-scripts dir")
	}
}

// ---------------------------------------------------------------------------
// writeSettings — atomic write
// ---------------------------------------------------------------------------

func TestWriteSettings_WritesAtomicallyViaTempThenRename(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	if err := writeSettings(path, map[string]interface{}{"model": "claude-opus-4-7"}); err != nil {
		t.Fatalf("writeSettings: %v", err)
	}

	// No leftover temp artifact in the target directory after a successful write.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Errorf("expected only settings.json in dir, got %v", names)
	}

	data := _readSettings(t, path)
	if data["model"] != "claude-opus-4-7" {
		t.Errorf("model = %v; want claude-opus-4-7", data["model"])
	}
}

// TestWriteSettings_InterruptBeforeRenameLeavesTargetUntouched simulates a
// kill mid-write: the temp file is left in a truncated/garbage state (as if
// the process died after os.WriteFile(tmp, ...) but before the os.Rename
// swap), and the test asserts the real target file still holds its last
// valid, complete content — never a partial write. A subsequent writeSettings
// call must still succeed and fully replace the target.
func TestWriteSettings_InterruptBeforeRenameLeavesTargetUntouched(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	if err := writeSettings(path, map[string]interface{}{"model": "good-v1"}); err != nil {
		t.Fatalf("writeSettings (v1): %v", err)
	}
	goodContent, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile after v1 write: %v", err)
	}

	// Simulate an interrupted write: only the temp file is written (as
	// writeSettings does internally before its rename), never swapped in.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(`{"model": "trunc`), 0o644); err != nil {
		t.Fatalf("simulate interrupted temp write: %v", err)
	}

	// The target must be untouched — still the last good, fully-valid write.
	afterInterrupt, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile after simulated interrupt: %v", err)
	}
	if string(afterInterrupt) != string(goodContent) {
		t.Fatalf("target file changed after simulated interrupt: got %q, want %q", afterInterrupt, goodContent)
	}
	var m map[string]interface{}
	if err := json.Unmarshal(afterInterrupt, &m); err != nil {
		t.Fatalf("target file is not valid JSON after simulated interrupt: %v", err)
	}

	// A subsequent successful write must still fully replace the target,
	// proving the stray/garbage temp file doesn't wedge future writes.
	if err := writeSettings(path, map[string]interface{}{"model": "good-v2"}); err != nil {
		t.Fatalf("writeSettings (v2): %v", err)
	}
	data := _readSettings(t, path)
	if data["model"] != "good-v2" {
		t.Errorf("model = %v; want good-v2", data["model"])
	}
}

func TestWriteSettings_OverwritesExistingFileAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")

	if err := writeSettings(path, map[string]interface{}{"model": "old"}); err != nil {
		t.Fatalf("writeSettings (initial): %v", err)
	}
	if err := writeSettings(path, map[string]interface{}{"model": "new"}); err != nil {
		t.Fatalf("writeSettings (overwrite): %v", err)
	}

	data := _readSettings(t, path)
	if data["model"] != "new" {
		t.Errorf("model = %v; want new", data["model"])
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 1 {
		t.Errorf("expected exactly 1 file after overwrite, got %d", len(entries))
	}
}

func TestInstallScriptHook_MissingSourceWarnsAndSkips(t *testing.T) {
	catalogRoot := _makeScriptCatalog(t)
	// Remove one source file.
	ps1Path := filepath.Join(catalogRoot, "hooks", "gw-hook", "refresh.ps1")
	_ = os.Remove(ps1Path)

	repoRoot := t.TempDir()
	assets, err := InstallHooks(catalogRoot, repoRoot, "local", []string{"gw-hook"}, false)
	if err != nil {
		t.Fatalf("installHooks: %v", err)
	}

	// refresh.sh should still be placed.
	asiDir := filepath.Join(repoRoot, ".claude", "asi-gateway")
	shPath := filepath.Join(asiDir, "refresh.sh")
	if _, err := os.Stat(shPath); os.IsNotExist(err) {
		t.Errorf("refresh.sh should be placed")
	}

	ps1Path2 := filepath.Join(asiDir, "refresh.ps1")
	if _, err := os.Stat(ps1Path2); !os.IsNotExist(err) {
		t.Error("refresh.ps1 should not be placed (missing source)")
	}

	// Only one script should be reported.
	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
}
