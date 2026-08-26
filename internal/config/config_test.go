package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// ---------------------------------------------------------------------------
// default round-trip — mirrors test_config.py::test_load_config_returns_defaults_when_missing
// and test_set_remote_url_creates_file_and_sets_defaults
// ---------------------------------------------------------------------------

func TestDefaultRoundTrip(t *testing.T) {
	// Isolate from real HOME so no legacy config interferes.
	origHome := os.Getenv("HOME")
	t.Cleanup(func() { _ = os.Setenv("HOME", origHome) })
	_ = os.Setenv("HOME", t.TempDir())

	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	// Load from non-existent path returns defaults.
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Remote.URL != "" {
		t.Fatalf("expected empty URL, got %q", cfg.Remote.URL)
	}
	if cfg.Remote.Branch != DefaultBranch {
		t.Fatalf("expected branch %q, got %q", DefaultBranch, cfg.Remote.Branch)
	}
	if cfg.CacheDir != DefaultCacheDir {
		t.Fatalf("expected cache_dir %q, got %q", DefaultCacheDir, cfg.CacheDir)
	}

	// Save and reload.
	cfg.Remote.URL = "https://github.com/user/repo.git"
	cfg.Remote.Branch = "develop"
	cfg.CacheDir = "~/.cache/custom"

	_, err = Save(cfg, cfgPath)
	if err != nil {
		t.Fatalf("Save returned err: %v", err)
	}

	cfg2, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg2.Remote.URL != "https://github.com/user/repo.git" {
		t.Fatalf("expected URL %q, got %q", "https://github.com/user/repo.git", cfg2.Remote.URL)
	}
	if cfg2.Remote.Branch != "develop" {
		t.Fatalf("expected branch %q, got %q", "develop", cfg2.Remote.Branch)
	}
	if cfg2.CacheDir != "~/.cache/custom" {
		t.Fatalf("expected cache_dir %q, got %q", "~/.cache/custom", cfg2.CacheDir)
	}
}

func TestLoad_doesNotCreateFile(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	_, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if _, err := os.Stat(cfgPath); !os.IsNotExist(err) {
		t.Fatal("Load should not create the config file")
	}
}

// ---------------------------------------------------------------------------
// fallback read order — mirrors test_config.py::test_load_config_reads_legacy_when_new_path_absent
// ---------------------------------------------------------------------------

func TestLoad_fallbackToLegacy(t *testing.T) {
	// Save original HOME.
	origHome := os.Getenv("HOME")
	t.Cleanup(func() { _ = os.Setenv("HOME", origHome) })

	// Also set USERPROFILE so os.UserHomeDir() resolves to tmp on Windows.
	origUserProfile := os.Getenv("USERPROFILE")
	t.Cleanup(func() { _ = os.Setenv("USERPROFILE", origUserProfile) })
	tmp := t.TempDir()
	_ = os.Setenv("USERPROFILE", tmp)
	_ = os.Setenv("HOME", tmp)

	// Write legacy config.
	legacyDir := filepath.Join(tmp, ".config", "bears-eat-beets")
	_ = os.MkdirAll(legacyDir, 0o755)
	legacyPath := filepath.Join(legacyDir, "config.json")
	legacyCfg := map[string]any{
		"remote": map[string]any{
			"url":    "https://gitea.example/homelab/asi.git",
			"branch": "main",
		},
		"cache_dir": "~/.cache/bears-eat-beets",
	}
	legacyData, _ := json.Marshal(legacyCfg)
	_ = os.WriteFile(legacyPath, legacyData, 0o644)

	// Ensure new path does not exist.
	_ = filepath.Join(tmp, ".asi", "config.json")

	cfg, err := Load("")
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Remote.URL != "https://gitea.example/homelab/asi.git" {
		t.Fatalf("expected legacy URL %q, got %q", "https://gitea.example/homelab/asi.git", cfg.Remote.URL)
	}
	if cfg.Remote.Branch != "main" {
		t.Fatalf("expected branch %q, got %q", "main", cfg.Remote.Branch)
	}
}

func TestLoad_newPathWins(t *testing.T) {
	origHome := os.Getenv("HOME")
	t.Cleanup(func() { _ = os.Setenv("HOME", origHome) })

	tmp := t.TempDir()
	_ = os.Setenv("HOME", tmp)

	// Write new config.
	newDir := filepath.Join(tmp, ".asi")
	_ = os.MkdirAll(newDir, 0o755)
	newPath := filepath.Join(newDir, "config.json")
	newCfg := map[string]any{
		"remote": map[string]any{
			"url":    "https://new.example.com/repo.git",
			"branch": "main",
		},
		"cache_dir": "~/.cache/bears-eat-beets",
	}
	newData, _ := json.Marshal(newCfg)
	_ = os.WriteFile(newPath, newData, 0o644)

	// Write legacy config too.
	legacyDir := filepath.Join(tmp, ".config", "bears-eat-beets")
	_ = os.MkdirAll(legacyDir, 0o755)
	legacyPath := filepath.Join(legacyDir, "config.json")
	legacyCfg := map[string]any{
		"remote": map[string]any{
			"url": "https://old.example.com/",
		},
	}
	legacyData, _ := json.Marshal(legacyCfg)
	_ = os.WriteFile(legacyPath, legacyData, 0o644)

	cfg, err := Load(newPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Remote.URL != "https://new.example.com/repo.git" {
		t.Fatalf("expected new URL %q, got %q", "https://new.example.com/repo.git", cfg.Remote.URL)
	}
}

// ---------------------------------------------------------------------------
// unknown-field preservation — mirrors test_config.py concept: unknown fields
// in JSON should be preserved through the round-trip.
// ---------------------------------------------------------------------------

func TestLoad_preservesUnknownFields(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	// Write config with extra fields.
	rawCfg := map[string]any{
		"remote": map[string]any{
			"url":    "https://example.com/repo.git",
			"branch": "main",
		},
		"cache_dir":     "~/.cache/bears-eat-beets",
		"unknown_field": "should be preserved",
		"nested_extra": map[string]any{
			"key": "value",
		},
	}
	rawData, _ := json.Marshal(rawCfg)
	_ = os.WriteFile(cfgPath, rawData, 0o644)

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Extra == nil {
		t.Fatal("expected Extra to be populated")
	}
	if len(cfg.Extra) == 0 {
		t.Fatal("expected at least one extra field")
	}
	if s, ok := cfg.Extra["unknown_field"].(string); !ok || s != "should be preserved" {
		t.Fatalf("expected unknown_field preserved, got %v (type %T)", cfg.Extra["unknown_field"], cfg.Extra["unknown_field"])
	}

	// Save and reload — extra fields should survive.
	_, err = Save(cfg, cfgPath)
	if err != nil {
		t.Fatalf("Save returned err: %v", err)
	}
	cfg2, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg2.Extra == nil {
		t.Fatal("extra fields not preserved through round-trip: nil")
	}
	if s, ok := cfg2.Extra["unknown_field"].(string); !ok || s != "should be preserved" {
		t.Fatalf("extra fields not preserved through round-trip: got %v (type %T)", cfg2.Extra["unknown_field"], cfg2.Extra["unknown_field"])
	}
}

func TestExpandedCacheDir(t *testing.T) {
	cfg := Config{
		CacheDir: DefaultCacheDir,
	}
	result := ExpandedCacheDir(cfg)
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	if home == "" {
		t.Skip("HOME and USERPROFILE not set")
	}
	expected := filepath.Join(home, ".asi", "cache", "catalog-repo")
	if result != expected {
		t.Fatalf("expected %s, got %s", expected, result)
	}
}

func TestSetRemoteURL(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	_, err := SetRemoteURL("https://github.com/user/repo.git", cfgPath)
	if err != nil {
		t.Fatalf("SetRemoteURL returned err: %v", err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Remote.URL != "https://github.com/user/repo.git" {
		t.Fatalf("expected URL %q, got %q", "https://github.com/user/repo.git", cfg.Remote.URL)
	}
	if cfg.Remote.Branch != DefaultBranch {
		t.Fatalf("expected default branch, got %q", cfg.Remote.Branch)
	}
}

func TestSetRemoteBranch(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	// First set a URL (creates the file).
	_, _ = SetRemoteURL("https://github.com/user/repo.git", cfgPath)

	// Then set a branch.
	_, err := SetRemoteBranch("develop", cfgPath)
	if err != nil {
		t.Fatalf("SetRemoteBranch returned err: %v", err)
	}

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Remote.Branch != "develop" {
		t.Fatalf("expected branch %q, got %q", "develop", cfg.Remote.Branch)
	}
}

func TestCatalogDefaults(t *testing.T) {
	cfg := Default()
	if cfg.Catalog.Source != CatalogSourceLocal {
		t.Fatalf("expected default catalog source %q, got %q", CatalogSourceLocal, cfg.Catalog.Source)
	}
	if cfg.Catalog.Dir != "" {
		t.Fatalf("expected empty default catalog dir, got %q", cfg.Catalog.Dir)
	}
}

func TestCatalogRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	cfg.Catalog.Source = CatalogSourceRemote
	cfg.Catalog.Dir = "/opt/asi/catalog"
	if _, err := Save(cfg, cfgPath); err != nil {
		t.Fatalf("Save returned err: %v", err)
	}

	cfg2, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg2.Catalog.Source != CatalogSourceRemote {
		t.Fatalf("expected catalog source %q, got %q", CatalogSourceRemote, cfg2.Catalog.Source)
	}
	if cfg2.Catalog.Dir != "/opt/asi/catalog" {
		t.Fatalf("expected catalog dir %q, got %q", "/opt/asi/catalog", cfg2.Catalog.Dir)
	}
}

func TestAgentModelsRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	cfg.AgentModels.Global = "opus"
	cfg.AgentModels.Exclude = []string{"qwen-9b-fast"}
	cfg.AgentModels.Agents = map[string]string{"explore": "sonnet"}
	if _, err := Save(cfg, cfgPath); err != nil {
		t.Fatalf("Save returned err: %v", err)
	}

	cfg2, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg2.AgentModels.Global != "opus" {
		t.Errorf("global = %q; want opus", cfg2.AgentModels.Global)
	}
	if len(cfg2.AgentModels.Exclude) != 1 || cfg2.AgentModels.Exclude[0] != "qwen-9b-fast" {
		t.Errorf("exclude = %v; want [qwen-9b-fast]", cfg2.AgentModels.Exclude)
	}
	if cfg2.AgentModels.Agents["explore"] != "sonnet" {
		t.Errorf("agents[explore] = %q; want sonnet", cfg2.AgentModels.Agents["explore"])
	}
	// agent_models must be handled by the typed switch in mergeConfig, not fall
	// through to the untyped Extra map (which would double-write it on Save).
	if _, leaked := cfg2.Extra["agent_models"]; leaked {
		t.Error("agent_models leaked into Extra; add a case to mergeConfig's switch")
	}
}

func TestAgentModelsDefaultsAreNonNil(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	// A config file with no agent_models key at all must still yield usable
	// (non-nil) collections, so setters can write without a nil-map panic.
	if err := os.WriteFile(cfgPath, []byte(`{"cache_dir":"/x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.AgentModels.Agents == nil {
		t.Error("AgentModels.Agents is nil; want an initialized map")
	}
	if cfg.AgentModels.Global != "" {
		t.Errorf("global = %q; want empty", cfg.AgentModels.Global)
	}
}

func TestSetAgentModelAndUnset(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	if _, err := SetAgentModel("explore", "sonnet", cfgPath); err != nil {
		t.Fatalf("SetAgentModel: %v", err)
	}
	if _, err := SetAgentModel("code-reviewer", "opus", cfgPath); err != nil {
		t.Fatalf("SetAgentModel: %v", err)
	}
	cfg, _ := Load(cfgPath)
	if cfg.AgentModels.Agents["explore"] != "sonnet" || cfg.AgentModels.Agents["code-reviewer"] != "opus" {
		t.Fatalf("agents = %v; want both pins present", cfg.AgentModels.Agents)
	}

	if _, err := UnsetAgentModel("explore", cfgPath); err != nil {
		t.Fatalf("UnsetAgentModel: %v", err)
	}
	cfg, _ = Load(cfgPath)
	if _, still := cfg.AgentModels.Agents["explore"]; still {
		t.Error("explore pin survived UnsetAgentModel")
	}
	if cfg.AgentModels.Agents["code-reviewer"] != "opus" {
		t.Error("UnsetAgentModel removed an unrelated pin")
	}

	// Unsetting an absent pin is a no-op, not an error.
	if _, err := UnsetAgentModel("never-pinned", cfgPath); err != nil {
		t.Errorf("UnsetAgentModel on an absent pin = %v; want nil", err)
	}
	// An empty agent id is rejected rather than silently written.
	if _, err := SetAgentModel("  ", "sonnet", cfgPath); err == nil {
		t.Error("SetAgentModel with a blank id = nil error; want rejection")
	}
}

func TestSetGlobalAgentModelAndExclude(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	if _, err := SetGlobalAgentModel("opus", cfgPath); err != nil {
		t.Fatalf("SetGlobalAgentModel: %v", err)
	}
	if _, err := SetAgentModelExclude([]string{"qwen-9b-fast", "  ", "local-explore"}, cfgPath); err != nil {
		t.Fatalf("SetAgentModelExclude: %v", err)
	}
	cfg, _ := Load(cfgPath)
	if cfg.AgentModels.Global != "opus" {
		t.Errorf("global = %q; want opus", cfg.AgentModels.Global)
	}
	if len(cfg.AgentModels.Exclude) != 2 {
		t.Errorf("exclude = %v; want blanks stripped to 2 entries", cfg.AgentModels.Exclude)
	}

	// Clearing the global override.
	if _, err := SetGlobalAgentModel("", cfgPath); err != nil {
		t.Fatalf("SetGlobalAgentModel(\"\"): %v", err)
	}
	cfg, _ = Load(cfgPath)
	if cfg.AgentModels.Global != "" {
		t.Errorf("global = %q; want cleared", cfg.AgentModels.Global)
	}
	if len(cfg.AgentModels.Exclude) != 2 {
		t.Error("clearing the global override also dropped the exclude list")
	}
}

func TestAgentModelsPreservedAlongsideUnknownFields(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	seed := `{"cache_dir":"/x","future_key":{"a":1},"agent_models":{"global":"opus","exclude":["z"],"agents":{"explore":"sonnet"}}}`
	if err := os.WriteFile(cfgPath, []byte(seed), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, err := Save(cfg, cfgPath); err != nil {
		t.Fatalf("Save: %v", err)
	}
	cfg2, _ := Load(cfgPath)

	if cfg2.AgentModels.Global != "opus" || cfg2.AgentModels.Agents["explore"] != "sonnet" {
		t.Errorf("agent_models lost across round trip: %+v", cfg2.AgentModels)
	}
	if _, ok := cfg2.Extra["future_key"]; !ok {
		t.Error("unknown field future_key was dropped")
	}
}

func TestSetCatalogSource(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	if _, err := SetCatalogSource(CatalogSourceRemote, cfgPath); err != nil {
		t.Fatalf("SetCatalogSource returned err: %v", err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Catalog.Source != CatalogSourceRemote {
		t.Fatalf("expected catalog source %q, got %q", CatalogSourceRemote, cfg.Catalog.Source)
	}

	if _, err := SetCatalogSource("bogus", cfgPath); err == nil {
		t.Fatal("expected error for invalid catalog source")
	}
}

func TestSetCatalogDir(t *testing.T) {
	tmp := t.TempDir()
	cfgPath := filepath.Join(tmp, "config.json")

	if _, err := SetCatalogDir("/opt/asi/catalog", cfgPath); err != nil {
		t.Fatalf("SetCatalogDir returned err: %v", err)
	}
	cfg, err := Load(cfgPath)
	if err != nil {
		t.Fatalf("Load returned err: %v", err)
	}
	if cfg.Catalog.Dir != "/opt/asi/catalog" {
		t.Fatalf("expected catalog dir %q, got %q", "/opt/asi/catalog", cfg.Catalog.Dir)
	}
}

func TestExpandedCatalogDir(t *testing.T) {
	if got := ExpandedCatalogDir(Config{}); got != "" {
		t.Fatalf("expected empty string when catalog.dir unset, got %q", got)
	}
	cfg := Config{Catalog: Catalog{Dir: "/opt/asi/catalog"}}
	if got := ExpandedCatalogDir(cfg); got != "/opt/asi/catalog" {
		t.Fatalf("expected %q, got %q", "/opt/asi/catalog", got)
	}
}

func TestMergeConfig_noRemotePreservesCacheDir(t *testing.T) {
	cfg, err := mergeConfig([]byte(`{"cache_dir":"/custom/cache"}`))
	if err != nil {
		t.Fatalf("mergeConfig returned err: %v", err)
	}
	if cfg.CacheDir != "/custom/cache" {
		t.Errorf("cache_dir not preserved when remote absent: got %q, want %q", cfg.CacheDir, "/custom/cache")
	}
}
