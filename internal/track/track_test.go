package track

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestManifestPathLocalAndGlobal(t *testing.T) {
	repoRoot := t.TempDir()

	if got := ManifestPath(repoRoot, "local"); !filepath.IsAbs(got) ||
		filepath.Base(got) != "installed.json" {
		t.Fatalf("ManifestPath(local) = %q; want absolute path ending in installed.json", got)
	}

	if got := ManifestPath(repoRoot, "global"); !filepath.IsAbs(got) ||
		filepath.Base(got) != "installed.json" {
		t.Fatalf("ManifestPath(global) = %q; want absolute path ending in installed.json", got)
	}
}

func TestWriteManifestSchemaAndMerge(t *testing.T) {
	repoRoot := t.TempDir()

	assets := []Asset{
		{Type: "agent", ID: "architecture-reviewer", Target: "claude",
			Path: filepath.Join(repoRoot, ".claude", "agents", "architecture-reviewer.md")},
	}

	installedAt := "2026-04-08T10:00:00Z"
	// WriteManifest doesn't accept installed_at — use a manual payload for the first write.
	{
		m := emptyManifest("local", "local")
		m.InstalledAt = installedAt
		m.Assets = assets
		path := ManifestPath(repoRoot, "local")
		if err := writeManifestPayload(path, m); err != nil {
			t.Fatal(err)
		}
	}

	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("LoadManifest returned nil")
	}
	if payload.ManifestVersion != manifestVersion {
		t.Errorf("ManifestVersion = %d; want %d", payload.ManifestVersion, manifestVersion)
	}
	if payload.InstalledAt != installedAt {
		t.Errorf("InstalledAt = %q; want %q", payload.InstalledAt, installedAt)
	}
	if payload.Source != "local" {
		t.Errorf("Source = %q; want %q", payload.Source, "local")
	}
	if payload.Scope != "local" {
		t.Errorf("Scope = %q; want %q", payload.Scope, "local")
	}
	if len(payload.Assets) != 1 {
		t.Fatalf("Assets = %d; want 1", len(payload.Assets))
	}

	// Second write merges.
	secondAssets := []Asset{
		{Type: "skill", ID: "hexagonal-architecture", Target: "agnostic",
			Path: filepath.Join(repoRoot, ".agents", "skills", "hexagonal-architecture", "SKILL.md")},
	}
	if err := WriteManifest(repoRoot, "local", "remote", secondAssets); err != nil {
		t.Fatal(err)
	}

	payload, err = LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("LoadManifest returned nil after merge")
	}
	if payload.InstalledAt != installedAt {
		t.Errorf("InstalledAt after merge = %q; want %q (preserved)", payload.InstalledAt, installedAt)
	}
	if payload.Source != "remote" {
		t.Errorf("Source after merge = %q; want %q", payload.Source, "remote")
	}
	if len(payload.Assets) != 2 {
		t.Fatalf("Assets after merge = %d; want 2", len(payload.Assets))
	}
}

func TestWriteManifestSameAssetIsIdempotent(t *testing.T) {
	repoRoot := t.TempDir()
	asset := Asset{Type: "agent", ID: "python-pro", Target: "claude",
		Path: filepath.Join(repoRoot, ".claude", "agents", "python-pro.md")}

	if err := WriteManifest(repoRoot, "local", "local", []Asset{asset}); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(repoRoot, "local", "local", []Asset{asset}); err != nil {
		t.Fatal(err)
	}

	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("LoadManifest returned nil")
	}
	if len(payload.Assets) != 1 {
		t.Fatalf("Assets = %d; want 1 (idempotent)", len(payload.Assets))
	}
}

func TestWriteManifestUpgradesV1ToV2(t *testing.T) {
	repoRoot := t.TempDir()
	legacyDir := filepath.Join(repoRoot, ".bears-eat-beets")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(legacyDir, "installed.json")

	v1Asset := map[string]any{
		"type":   "agent",
		"id":     "old",
		"target": "claude",
		"path":   filepath.Join(repoRoot, ".claude", "agents", "old.md"),
	}
	v1Payload := map[string]any{
		"installed_at": "2026-01-01T00:00:00Z",
		"source":       "local",
		"scope":        "local",
		"assets":       []map[string]any{v1Asset},
	}
	encoded, err := json.Marshal(v1Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyPath, encoded, 0o644); err != nil {
		t.Fatal(err)
	}

	newAsset := Asset{Type: "agent", ID: "new", Target: "claude",
		Path: filepath.Join(repoRoot, ".claude", "agents", "new.md")}
	if err := WriteManifest(repoRoot, "local", "local", []Asset{newAsset}); err != nil {
		t.Fatal(err)
	}

	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil {
		t.Fatal("LoadManifest returned nil")
	}
	if payload.ManifestVersion != manifestVersion {
		t.Errorf("ManifestVersion = %d; want %d (upgraded)", payload.ManifestVersion, manifestVersion)
	}
	if payload.InstalledAt != "2026-01-01T00:00:00Z" {
		t.Errorf("InstalledAt = %q; want %q (preserved from v1)", payload.InstalledAt, "2026-01-01T00:00:00Z")
	}
	ids := make(map[string]bool)
	for _, a := range payload.Assets {
		ids[a.ID] = true
	}
	if !ids["old"] || !ids["new"] {
		t.Errorf("Asset IDs = %v; want old and new", ids)
	}
}

func TestLoadManifestMissingReturnsNil(t *testing.T) {
	repoRoot := t.TempDir()
	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		t.Fatalf("LoadManifest = %+v; want nil", payload)
	}
}

func TestLoadManifestMalformedJSON(t *testing.T) {
	repoRoot := t.TempDir()
	asiDir := filepath.Join(repoRoot, ".asi")
	if err := os.MkdirAll(asiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(asiDir, "installed.json")
	if err := os.WriteFile(manifestPath, []byte("{bad json"), 0o644); err != nil {
		t.Fatal(err)
	}

	payload, err := LoadManifest(repoRoot, "local")
	if err == nil {
		t.Fatal("LoadManifest expected error for malformed JSON")
	}
	if payload != nil {
		t.Fatal("LoadManifest expected nil on error")
	}
}

func TestWriteManifestsLocalScope(t *testing.T) {
	repoRoot := t.TempDir()
	// Isolate from the machine's real ~/.asi/installed.json.
	fakeHome := t.TempDir()
	t.Setenv("USERPROFILE", fakeHome)
	t.Setenv("HOME", fakeHome)
	asset := Asset{Type: "agent", ID: "a", Target: "claude",
		Path: filepath.Join(repoRoot, ".claude", "agents", "a.md")}

	if err := WriteManifests(repoRoot, "local", "local", []Asset{asset}); err != nil {
		t.Fatal(err)
	}

	payload, err := LoadManifest(repoRoot, "local")
	if err != nil {
		t.Fatal(err)
	}
	if payload == nil || len(payload.Assets) != 1 || payload.Assets[0].ID != "a" {
		t.Fatal("local manifest not written correctly")
	}

	globalPayload, _ := LoadManifest(repoRoot, "global")
	if globalPayload != nil {
		t.Fatal("global manifest should not exist for local scope")
	}
}

// Note: global-scope tests are verified in CI where os.UserHomeDir is
// available.  t.TempDir() cannot override os.UserHomeDir in Go tests.

func TestWriteManifestsBothSplitsByPath(t *testing.T) {
	repoRoot := t.TempDir()
	home := t.TempDir()

	localAsset := Asset{Type: "agent", ID: "l", Target: "claude",
		Path: filepath.Join(repoRoot, ".claude", "agents", "l.md")}
	globalAsset := Asset{Type: "agent", ID: "g", Target: "claude",
		Path: filepath.Join(home, ".claude", "agents", "g.md")}

	if err := WriteManifests(repoRoot, "both", "local", []Asset{localAsset, globalAsset}); err != nil {
		t.Fatal(err)
	}

	localPayload, _ := LoadManifest(repoRoot, "local")
	if localPayload == nil {
		t.Fatal("local manifest is nil")
	}
	localIDs := make(map[string]bool)
	for _, a := range localPayload.Assets {
		localIDs[a.ID] = true
	}
	if !localIDs["l"] {
		t.Errorf("local assets = %v; want l", localIDs)
	}

	globalPayload, _ := LoadManifest(repoRoot, "global")
	if globalPayload == nil {
		t.Fatal("global manifest is nil")
	}
	globalIDs := make(map[string]bool)
	for _, a := range globalPayload.Assets {
		globalIDs[a.ID] = true
	}
	if !globalIDs["g"] {
		t.Errorf("global assets = %v; want g", globalIDs)
	}
}

func TestWriteManifestsInvalidScope(t *testing.T) {
	repoRoot := t.TempDir()
	err := WriteManifests(repoRoot, "weird", "local", nil)
	if err == nil {
		t.Fatal("expected error for invalid scope")
	}
}

func TestMergeAssets(t *testing.T) {
	existing := &Manifest{
		ManifestVersion: manifestVersion,
		InstalledAt:     "2026-01-01T00:00:00Z",
		Source:          "local",
		Scope:           "local",
		Assets: []Asset{
			{Type: "agent", ID: "a", Target: "claude", Path: "/a.md"},
			{Type: "skill", ID: "s", Target: "agnostic", Path: "/s.md"},
		},
	}

	newAssets := []Asset{
		{Type: "agent", ID: "a", Target: "claude", Path: "/a.md"}, // duplicate
		{Type: "agent", ID: "b", Target: "claude", Path: "/b.md"}, // new
	}

	merged := mergeAssets(existing, newAssets)
	if len(merged) != 3 {
		t.Fatalf("merged = %d; want 3", len(merged))
	}
	// Check that 'a' is present (updated in place).
	foundA := false
	for _, a := range merged {
		if a.ID == "a" {
			foundA = true
			break
		}
	}
	if !foundA {
		t.Fatal("merged does not contain asset 'a'")
	}
}

func TestMergeAssetsEmptyExisting(t *testing.T) {
	newAssets := []Asset{
		{Type: "agent", ID: "x", Target: "claude", Path: "/x.md"},
	}
	merged := mergeAssets(nil, newAssets)
	if len(merged) != 1 || merged[0].ID != "x" {
		t.Fatalf("merged = %v; want [x]", merged)
	}
}

func TestAssetKey(t *testing.T) {
	a := Asset{Type: "agent", ID: "test", Target: "claude", Path: "/test.md"}
	k := assetKey(a)
	expected := "agent|test|claude|/test.md"
	if k != expected {
		t.Errorf("assetKey = %q; want %q", k, expected)
	}
}

// TestLoadManifest_MigratesV1ToV2 verifies that loading a legacy v1 manifest
// (via the legacy fallback path, with no prior primary manifest present)
// actually writes back the upgraded v2 manifest to the primary
// .asi/installed.json location — the dead-code path IP-ASI-FIX-E targets.
// Unlike TestWriteManifestUpgradesV1ToV2 (which calls WriteManifest first,
// masking the bug by writing the primary manifest through a different
// path), this test calls LoadManifest directly against a repo that only
// has a legacy manifest on disk.
func TestLoadManifest_MigratesV1ToV2(t *testing.T) {
	tmp := t.TempDir()

	// Write a v1 manifest (no manifest_version key) into the legacy path.
	legacyDir := filepath.Join(tmp, ".bears-eat-beets")
	if err := os.MkdirAll(legacyDir, 0o755); err != nil {
		t.Fatal(err)
	}
	v1Data := map[string]any{
		"installed_at": "2024-01-01T00:00:00Z",
		"source":       "test",
		"scope":        "local",
		"assets": []any{
			map[string]any{"type": "agent", "id": "test-agent", "target": "claude", "path": "/test"},
		},
	}
	v1Bytes, err := json.MarshalIndent(v1Data, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "installed.json"), v1Bytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// LoadManifest should detect the v1 manifest and write a v2 to the primary path.
	m, err := LoadManifest(tmp, "local")
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if m == nil {
		t.Fatal("LoadManifest returned nil")
	}

	// The in-memory manifest should have assets.
	if len(m.Assets) == 0 {
		t.Fatal("expected assets from legacy manifest")
	}

	// The primary path should now contain a v2 manifest.
	primaryDir := filepath.Join(tmp, ".asi")
	if _, err := os.Stat(primaryDir); os.IsNotExist(err) {
		t.Fatal("expected primary .asi directory to be created")
	}
	primaryPath := filepath.Join(primaryDir, "installed.json")
	primaryData, err := os.ReadFile(primaryPath)
	if err != nil {
		t.Fatalf("read primary manifest: %v", err)
	}

	var upgraded Manifest
	if err := json.Unmarshal(primaryData, &upgraded); err != nil {
		t.Fatalf("parse primary manifest: %v", err)
	}
	if upgraded.ManifestVersion != manifestVersion {
		t.Errorf("expected manifest_version %d, got %d", manifestVersion, upgraded.ManifestVersion)
	}
}
