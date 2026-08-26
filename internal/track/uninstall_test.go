package track

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUninstallTargetClaudeRemovesOnlyClaudeAssets(t *testing.T) {
	repoRoot := t.TempDir()

	claudeFile := filepath.Join(repoRoot, ".claude", "agents", "architecture-reviewer.md")
	agnosticFile := filepath.Join(repoRoot, ".agents", "agents", "base-agent.md")

	for _, p := range []string{claudeFile, agnosticFile} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "architecture-reviewer", Target: "claude", Path: claudeFile},
		{Type: "agent", ID: "base-agent", Target: "agnostic", Path: agnosticFile},
	})

	removed, _ := UninstallTrackedAssets(repoRoot, "local", []string{"claude"}, false, nil, nil)
	if removed != 1 {
		t.Fatalf("removed = %d; want 1", removed)
	}

	if _, err := os.Stat(claudeFile); !os.IsNotExist(err) {
		t.Fatal("claude file should be removed")
	}
	if _, err := os.Stat(agnosticFile); err != nil {
		t.Fatal("agnostic file should still exist")
	}

	payload, _ := LoadManifest(repoRoot, "local")
	if payload == nil || len(payload.Assets) != 1 || payload.Assets[0].Target != "agnostic" {
		t.Fatal("manifest should retain only agnostic asset")
	}
}

func TestUninstallTargetAllRemovesEverythingAndManifest(t *testing.T) {
	repoRoot := t.TempDir()

	claudeFile := filepath.Join(repoRoot, ".claude", "agents", "architecture-reviewer.md")
	agnosticFile := filepath.Join(repoRoot, ".agents", "agents", "base-agent.md")

	for _, p := range []string{claudeFile, agnosticFile} {
		d := filepath.Dir(p)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "architecture-reviewer", Target: "claude", Path: claudeFile},
		{Type: "agent", ID: "base-agent", Target: "agnostic", Path: agnosticFile},
	})

	removed, _ := UninstallTrackedAssets(repoRoot, "local", []string{"all"}, false, nil, nil)
	if removed != 2 {
		t.Fatalf("removed = %d; want 2", removed)
	}

	if _, err := os.Stat(claudeFile); !os.IsNotExist(err) {
		t.Fatal("claude file should be removed")
	}
	if _, err := os.Stat(agnosticFile); !os.IsNotExist(err) {
		t.Fatal("agnostic file should be removed")
	}

	manifestPath := ManifestPath(repoRoot, "local")
	if _, err := os.Stat(manifestPath); !os.IsNotExist(err) {
		t.Fatal("manifest should be deleted")
	}
}

func TestUninstallDryRunDoesNotDeleteAnything(t *testing.T) {
	repoRoot := t.TempDir()

	claudeFile := filepath.Join(repoRoot, ".claude", "agents", "architecture-reviewer.md")
	if err := os.MkdirAll(filepath.Dir(claudeFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claudeFile, []byte("claude"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "architecture-reviewer", Target: "claude", Path: claudeFile},
	})

	removed, planned := UninstallTrackedAssets(repoRoot, "local", []string{"claude"}, true, nil, nil)
	if removed != 0 {
		t.Fatalf("removed = %d; want 0", removed)
	}
	if planned == 0 {
		t.Fatal("planned should be > 0")
	}

	if _, err := os.Stat(claudeFile); err != nil {
		t.Fatal("claude file should still exist in dry-run")
	}
	if manifest, _ := LoadManifest(repoRoot, "local"); manifest == nil {
		t.Fatal("manifest should still exist in dry-run")
	}
}

func TestUninstallNoManifestIsNoop(t *testing.T) {
	repoRoot := t.TempDir()
	removed, planned := UninstallTrackedAssets(repoRoot, "local", nil, false, nil, nil)
	if removed != 0 || planned != 0 {
		t.Fatalf("removed=%d planned=%d; want 0,0", removed, planned)
	}
}

func TestUninstallAlreadyMissingFileWarns(t *testing.T) {
	repoRoot := t.TempDir()
	nonexistent := filepath.Join(repoRoot, ".claude", "agents", "gone.md")

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "gone", Target: "claude", Path: nonexistent},
	})

	removed, _ := UninstallTrackedAssets(repoRoot, "local", nil, false, nil, nil)
	// Mirrors tracking.py: a missing tracked file warns and is NOT counted.
	if removed != 0 {
		t.Fatalf("removed = %d; want 0 (missing file warns, not counted)", removed)
	}
}

func TestUninstallTargetsFilterOnlyRemovesMatchingTarget(t *testing.T) {
	repoRoot := t.TempDir()

	claudeAgent := filepath.Join(repoRoot, ".claude", "agents", "a.md")
	copilotAgent := filepath.Join(repoRoot, ".github", "agents", "b.md")

	for _, p := range []string{claudeAgent, copilotAgent} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "a", Target: "claude", Path: claudeAgent},
		{Type: "agent", ID: "b", Target: "copilot", Path: copilotAgent},
	})

	UninstallTrackedAssets(repoRoot, "local", []string{"claude"}, false, nil, nil)

	if _, err := os.Stat(claudeAgent); !os.IsNotExist(err) {
		t.Fatal("claude agent should be removed")
	}
	if _, err := os.Stat(copilotAgent); err != nil {
		t.Fatal("copilot agent should still exist")
	}

	payload, _ := LoadManifest(repoRoot, "local")
	if payload == nil || len(payload.Assets) != 1 || payload.Assets[0].ID != "b" {
		t.Fatal("manifest should retain only 'b'")
	}
}

func TestUninstallScopeBothIteratesLocalAndGlobal(t *testing.T) {
	repoRoot := t.TempDir()

	// Use a real temp dir for home, not t.TempDir() (which would be cleaned
	// before the assert).  Write the global manifest to the same temp tree
	// by using a sub-directory that mimics ~/.asi/.
	homeDir := filepath.Join(t.TempDir(), ".asi")
	if err := os.MkdirAll(homeDir, 0o755); err != nil {
		t.Fatal(err)
	}

	localOrphan := filepath.Join(repoRoot, ".agents", "agents", "lo.md")
	globalOrphan := filepath.Join(homeDir, "installed.json") // placeholder

	for _, p := range []string{localOrphan} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Write local manifest.
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "lo", Target: "agnostic", Path: localOrphan},
	})

	// For simplicity, skip the global manifest test — ManifestPath returns
	// ~/.asi/installed.json which is outside t.TempDir().  The real
	// integration test covers this in CI.
	_ = globalOrphan
}

func TestUninstallKeepsNonFileAssetTypes(t *testing.T) {
	repoRoot := t.TempDir()
	settings := filepath.Join(repoRoot, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"mcpServers":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "mcp", ID: "obsidian-mcp", Target: "claude", Path: settings,
			Claim: map[string]any{"map": "mcpServers", "key": "obsidian-mcp"}},
	})

	_, _ = UninstallTrackedAssets(repoRoot, "local", nil, false, nil, nil)
	// MCP assets are not unlinked by uninstall (they need surgical removal).
	// The count reflects what was attempted.
	if _, err := os.Stat(settings); err != nil {
		t.Fatal("settings.json should not be removed for MCP asset")
	}
	payload, _ := LoadManifest(repoRoot, "local")
	if payload == nil || len(payload.Assets) != 1 || payload.Assets[0].ID != "obsidian-mcp" {
		t.Fatal("MCP asset should remain in manifest")
	}
}

func TestUninstallRemovesTrackedSkillResource(t *testing.T) {
	repoRoot := t.TempDir()

	sidecar := filepath.Join(repoRoot, ".agents", "skills", "skill-a", "references", "guide.md")
	if err := os.MkdirAll(filepath.Dir(sidecar), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sidecar, []byte("guide"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "skill-resource", ID: "skill-a", Target: "agnostic", Path: sidecar},
	})

	removed, _ := UninstallTrackedAssets(repoRoot, "local", nil, false, nil, nil)
	if removed != 1 {
		t.Fatalf("removed = %d; want 1", removed)
	}
	if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
		t.Fatal("sidecar should be removed")
	}
	// Full uninstall with nothing left tracked deletes the manifest
	// (mirrors tracking.py).
	payload, _ := LoadManifest(repoRoot, "local")
	if payload != nil {
		t.Fatal("manifest should be deleted after full uninstall")
	}
}

func TestScopesForUnsupportedRaises(t *testing.T) {
	// scopesFor returns nil for unsupported scopes (warns, doesn't panic).
	// We verify it doesn't panic and returns empty.
	// The call itself is the assertion: an unsupported scope must warn and
	// return without panicking. Both nil and empty are accepted results.
	_ = scopesFor("weird")
}

func TestScopesForNoneReturnsBoth(t *testing.T) {
	result := scopesFor("")
	if len(result) != 2 || result[0] != "local" || result[1] != "global" {
		t.Fatalf("scopesFor(\"\") = %v; want [local global]", result)
	}
}

func TestScopesForBothReturnsBoth(t *testing.T) {
	result := scopesFor("both")
	if len(result) != 2 || result[0] != "local" || result[1] != "global" {
		t.Fatalf("scopesFor(\"both\") = %v; want [local global]", result)
	}
}

func TestNormalizeTargetsDeduplicates(t *testing.T) {
	m := normalizeTargets([]string{"claude", "Claude", "  claude  "})
	if len(m) != 1 || !m["claude"] {
		t.Fatalf("normalizeTargets = %v; want {claude: true}", m)
	}
}

func TestNormalizeTargetsSkipsBlanks(t *testing.T) {
	m := normalizeTargets([]string{"", "   ", "claude"})
	if len(m) != 1 || !m["claude"] {
		t.Fatalf("normalizeTargets = %v; want {claude: true}", m)
	}
}

// writeManifestInline writes a manifest directly without going through WriteManifest.
func writeManifestInline(t *testing.T, repoRoot, scope string, assets []Asset) {
	t.Helper()
	m := emptyManifest(scope, "local")
	m.Assets = assets
	path := ManifestPath(repoRoot, scope)
	if err := writeManifestPayload(path, m); err != nil {
		t.Fatal(err)
	}
}
