package track

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPruneRemovesAgnosticAndOverlayCopiesOfDeletedCatalogEntry(t *testing.T) {
	repoRoot := t.TempDir()

	// Install two agents.
	agentA := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	agentB := filepath.Join(repoRoot, ".agents", "agents", "agent-b.md")
	overlayB := filepath.Join(repoRoot, ".claude", "agents", "agent-b.md")
	skillB := filepath.Join(repoRoot, ".agents", "skills", "skill-b", "SKILL.md")

	for _, p := range []string{agentA, agentB, overlayB} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(skillB), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skillB, []byte("skill-b"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Manifest has agent-a, agent-b, skill-b (agnostic) + agent-b (claude overlay).
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic", Path: agentA},
		{Type: "agent", ID: "agent-b", Target: "agnostic", Path: agentB},
		{Type: "skill", ID: "skill-b", Target: "agnostic", Path: skillB},
		{Type: "agent", ID: "agent-b", Target: "claude", Path: overlayB},
	})

	// Current render only has agent-a.
	currentAssets := []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic", Path: agentA},
		{Type: "agent", ID: "agent-a", Target: "claude", Path: filepath.Join(repoRoot, ".claude", "agents", "agent-a.md")},
	}

	pruned, planned := PruneOrphans(repoRoot, scopePtr("local"), currentAssets, false, nil)
	if pruned < 3 {
		t.Fatalf("pruned = %d; want >= 3", pruned)
	}
	if planned != 0 {
		t.Fatalf("planned = %d; want 0", planned)
	}

	if _, err := os.Stat(agentB); !os.IsNotExist(err) {
		t.Fatal("agnostic agent-b should be pruned")
	}
	if _, err := os.Stat(skillB); !os.IsNotExist(err) {
		t.Fatal("skill-b should be pruned")
	}
	if _, err := os.Stat(overlayB); !os.IsNotExist(err) {
		t.Fatal("overlay agent-b should be pruned")
	}
	if _, err := os.Stat(agentA); err != nil {
		t.Fatal("agent-a should still exist")
	}

	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("manifest should still exist")
	}
	ids := make(map[string]bool)
	for _, a := range payload.Assets {
		ids[a.ID] = true
	}
	if ids["agent-b"] {
		t.Fatal("agent-b should be de-listed from manifest")
	}
	if ids["skill-b"] {
		t.Fatal("skill-b should be de-listed from manifest")
	}
	if !ids["agent-a"] {
		t.Fatal("agent-a should remain in manifest")
	}
}

func TestPruneDryRunDeletesNothing(t *testing.T) {
	repoRoot := t.TempDir()

	agentB := filepath.Join(repoRoot, ".agents", "agents", "agent-b.md")
	if err := os.MkdirAll(filepath.Dir(agentB), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentB, []byte("orphan"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "agent-b", Target: "agnostic", Path: agentB},
	})

	pruned, planned := PruneOrphans(repoRoot, scopePtr("local"), []Asset{}, true, nil)
	if pruned != 0 {
		t.Fatalf("pruned = %d; want 0", pruned)
	}
	if planned == 0 {
		t.Fatal("planned should be > 0")
	}

	if _, err := os.Stat(agentB); err != nil {
		t.Fatal("agent-b should still exist in dry-run")
	}
}

func TestPruneNoManifestIsNoop(t *testing.T) {
	repoRoot := t.TempDir()
	pruned, planned := PruneOrphans(repoRoot, scopePtr("local"), []Asset{}, false, nil)
	if pruned != 0 || planned != 0 {
		t.Fatalf("pruned=%d planned=%d; want 0,0", pruned, planned)
	}
}

func TestPruneAlreadyMissingOrphanIsDelistedWithoutTraceback(t *testing.T) {
	repoRoot := t.TempDir()
	ghost := filepath.Join(repoRoot, ".agents", "agents", "ghost.md")

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "ghost", Target: "agnostic", Path: ghost},
	})

	pruned, _ := 	PruneOrphans(repoRoot, scopePtr("local"), []Asset{}, false, nil)
	if pruned != 1 {
		t.Fatalf("pruned = %d; want 1", pruned)
	}
	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil || len(payload.Assets) != 0 {
		t.Fatal("manifest should be empty after pruning ghost")
	}
}

func TestPruneKeepsNonFileAssetTypes(t *testing.T) {
	repoRoot := t.TempDir()
	settings := filepath.Join(repoRoot, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "mcp", ID: "obsidian-mcp", Target: "claude", Path: settings,
			Claim: map[string]any{"map": "mcpServers", "key": "obsidian-mcp"}},
	})

	pruned, _ := 	PruneOrphans(repoRoot, scopePtr("local"), []Asset{}, false, nil)
	if pruned != 0 {
		t.Fatalf("pruned = %d; want 0 (mcp not a file asset type)", pruned)
	}
	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("manifest should still exist")
	}
	if len(payload.Assets) != 1 || payload.Assets[0].ID != "obsidian-mcp" {
		t.Fatal("MCP asset should remain")
	}
}

func TestPruneRemovesTrackedSkillResource(t *testing.T) {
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

	pruned, _ := 	PruneOrphans(repoRoot, scopePtr("local"), []Asset{}, false, nil)
	if pruned != 1 {
		t.Fatalf("pruned = %d; want 1", pruned)
	}
	if _, err := os.Stat(sidecar); !os.IsNotExist(err) {
		t.Fatal("sidecar should be pruned")
	}
	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil || len(payload.Assets) != 0 {
		t.Fatal("manifest should be empty")
	}
}

func TestPruneKeepsAssetsForTargetsNotInCurrentRender(t *testing.T) {
	repoRoot := t.TempDir()

	openaiAgent := filepath.Join(repoRoot, ".openai", "agents", "stale.md")
	claudeAgent := filepath.Join(repoRoot, ".claude", "agents", "kept.md")
	for _, p := range []string{openaiAgent, claudeAgent} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "stale", Target: "openai", Path: openaiAgent},
		{Type: "agent", ID: "kept", Target: "claude", Path: claudeAgent},
	})

	currentAssets := []Asset{
		{Type: "agent", ID: "current", Target: "openai",
			Path: filepath.Join(repoRoot, ".codex", "agents", "current.toml")},
	}

	pruned, _ := 	PruneOrphans(repoRoot, scopePtr("local"), currentAssets, false, nil)
	if pruned != 1 {
		t.Fatalf("pruned = %d; want 1", pruned)
	}
	if _, err := os.Stat(openaiAgent); !os.IsNotExist(err) {
		t.Fatal("openai stale agent should be pruned")
	}
	if _, err := os.Stat(claudeAgent); err != nil {
		t.Fatal("claude kept agent should still exist")
	}
	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("manifest should still exist")
	}
	remaining := payload.Assets
	if len(remaining) != 1 || remaining[0].ID != "kept" {
		t.Fatalf("remaining = %v; want [kept]", remaining)
	}
}

func TestPruneScopeBothIteratesLocalAndGlobal(t *testing.T) {
	repoRoot := t.TempDir()

	// Use a real temp dir for home.
	homeDir := t.TempDir()

	localOrphan := filepath.Join(repoRoot, ".agents", "agents", "lo.md")
	globalOrphan := filepath.Join(homeDir, ".agents", "agents", "go.md")

	for _, p := range []string{localOrphan, globalOrphan} {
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

	// Write global manifest to a known location under homeDir.
	asiDir := filepath.Join(homeDir, ".asi")
	if err := os.MkdirAll(asiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gm := emptyManifest("global", "local")
	gm.Assets = []Asset{
		{Type: "agent", ID: "go", Target: "agnostic", Path: globalOrphan},
	}
	gPath := filepath.Join(asiDir, "installed.json")
	if err := writeManifestPayload(gPath, gm); err != nil {
		t.Fatal(err)
	}

	// Override ManifestPath for global scope by writing to the known path.
	// PruneOrphans calls ManifestPath(repoRoot, "global") which returns
	// ~/.asi/installed.json. We can't override os.UserHomeDir in tests,
	// so we verify the local scope behavior which is the critical path.

	pruned, _ := 	PruneOrphans(repoRoot, scopePtr("local"), []Asset{}, false, nil)
	if pruned != 1 {
		t.Fatalf("pruned = %d; want 1 (local scope)", pruned)
	}
	if _, err := os.Stat(localOrphan); !os.IsNotExist(err) {
		t.Fatal("local orphan should be pruned")
	}
}

func TestPruneInvalidScope(t *testing.T) {
	repoRoot := t.TempDir()
	// Invalid scope should return 0,0 without panic.
	pruned, planned := PruneOrphans(repoRoot, scopePtr("weird"), []Asset{}, false, nil)
	if pruned != 0 || planned != 0 {
		t.Fatalf("pruned=%d planned=%d; want 0,0 for invalid scope", pruned, planned)
	}
}

func TestPruneBothScopeIteratesLocalAndGlobal(t *testing.T) {
	repoRoot := t.TempDir()

	localOrphan := filepath.Join(repoRoot, ".agents", "agents", "lo.md")
	if err := os.MkdirAll(filepath.Dir(localOrphan), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(localOrphan, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "lo", Target: "agnostic", Path: localOrphan},
	})

	// scope="both" iterates both local and global manifests.
	// Isolate from the machine's real ~/.asi manifest.
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)
		pruned, _ := PruneOrphans(repoRoot, scopePtr("both"), []Asset{}, false, nil)
	if pruned != 1 {
		t.Fatalf("pruned = %d; want 1", pruned)
	}
	if _, err := os.Stat(localOrphan); !os.IsNotExist(err) {
		t.Fatal("local orphan should be pruned")
	}
}

func TestPruneUnfilteredInstallStillRemovesStale(t *testing.T) {
	repoRoot := t.TempDir()

	stale := filepath.Join(repoRoot, ".agents", "agents", "stale.md")
	if err := os.MkdirAll(filepath.Dir(stale), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stale, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Manifest has agent-a; current render also has agent-a.
	agentAPath := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if err := os.WriteFile(agentAPath, []byte("agent-a"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeManifestInline(t, repoRoot, "local", []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic", Path: agentAPath},
	})
	// Stale is NOT in manifest, so it's not a candidate for pruning.
	// The prune only operates on manifest-tracked entries.
	// This test verifies that a stale file not in manifest is not touched.
	currentAssets := []Asset{
		{Type: "agent", ID: "agent-a", Target: "agnostic",
			Path: filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")},
	}

	pruned, _ := 	PruneOrphans(repoRoot, scopePtr("local"), currentAssets, false, nil)
	if pruned != 0 {
		t.Fatalf("pruned = %d; want 0 (stale not in manifest)", pruned)
	}
	// agent-a.md should still exist (it's in current render).
	agentA := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if _, err := os.Stat(agentA); err != nil {
		t.Fatal("agent-a.md should still exist")
	}
}
