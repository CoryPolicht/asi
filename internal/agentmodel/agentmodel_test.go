package agentmodel_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/corypolicht/asi/internal/agentmodel"
	"github.com/corypolicht/asi/internal/config"
)

// writeGatewayCache writes a fixture gateway model cache and returns its path.
func writeGatewayCache(t *testing.T, ids ...string) string {
	t.Helper()
	body := `{"baseUrl":"http://127.0.0.1:1235","models":[`
	for i, id := range ids {
		if i > 0 {
			body += ","
		}
		body += `{"id":"` + id + `","display_name":"x"}`
	}
	body += `]}`
	path := filepath.Join(t.TempDir(), "gateway-models.json")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func realisticSet(t *testing.T) agentmodel.ModelSet {
	t.Helper()
	path := writeGatewayCache(t,
		"claude-opus-5", "claude-sonnet-5", "claude-haiku-4-5-20251001",
		"claude-fable-5[1m]", "claude-opus-4-8",
		"lm-qwen/qwen3.8-27b", "lm-qwen/qwen3.6-35b-a3b",
	)
	set, err := agentmodel.KnownModels(path)
	if err != nil {
		t.Fatalf("KnownModels: %v", err)
	}
	if !set.CacheFound {
		t.Fatal("CacheFound = false; want true for an existing fixture")
	}
	return set
}

func TestResolve(t *testing.T) {
	am := config.AgentModels{
		Global:  "opus",
		Exclude: []string{"qwen-9b-fast"},
		Agents:  map[string]string{"explore": "sonnet"},
	}

	tests := []struct {
		name       string
		agentID    string
		ephemeral  map[string]string
		wantModel  string
		wantSource string
		wantOK     bool
	}{
		{
			name: "ephemeral flag beats per-agent pin", agentID: "explore",
			ephemeral: map[string]string{"explore": "haiku"},
			wantModel: "haiku", wantSource: agentmodel.SourceFlag, wantOK: true,
		},
		{
			name: "per-agent pin beats global", agentID: "explore",
			wantModel: "sonnet", wantSource: agentmodel.SourceAgents, wantOK: true,
		},
		{
			name: "global applies to unpinned agent", agentID: "code-reviewer",
			wantModel: "opus", wantSource: agentmodel.SourceGlobal, wantOK: true,
		},
		{
			name: "exclude shields agent from global", agentID: "qwen-9b-fast",
			wantSource: agentmodel.SourceCatalog, wantOK: false,
		},
		{
			name: "blank ephemeral entry does not win", agentID: "explore",
			ephemeral: map[string]string{"explore": "   "},
			wantModel: "sonnet", wantSource: agentmodel.SourceAgents, wantOK: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			model, source, ok := agentmodel.Resolve(tc.agentID, am, tc.ephemeral)
			if ok != tc.wantOK || model != tc.wantModel || source != tc.wantSource {
				t.Errorf("Resolve(%q) = (%q, %q, %v); want (%q, %q, %v)",
					tc.agentID, model, source, ok, tc.wantModel, tc.wantSource, tc.wantOK)
			}
		})
	}
}

func TestResolve_noGlobalLeavesAgentToCatalog(t *testing.T) {
	am := config.AgentModels{Agents: map[string]string{}}
	if _, _, ok := agentmodel.Resolve("explore", am, nil); ok {
		t.Error("Resolve returned ok=true with an empty local layer; want catalog fallthrough")
	}
}

func TestBuildOverrides(t *testing.T) {
	am := config.AgentModels{
		Global:  "opus",
		Exclude: []string{"qwen-9b-fast"},
		Agents:  map[string]string{"explore": "sonnet"},
	}
	ids := []string{"explore", "code-reviewer", "qwen-9b-fast"}

	got := agentmodel.BuildOverrides(am, nil, "", ids)
	want := map[string]string{"explore": "sonnet", "code-reviewer": "opus"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("BuildOverrides = %v; want %v", got, want)
	}
}

func TestBuildOverrides_globalAllFlagOutranksConfigGlobal(t *testing.T) {
	am := config.AgentModels{
		Global:  "opus",
		Exclude: []string{"qwen-9b-fast"},
		Agents:  map[string]string{"explore": "sonnet"},
	}
	ids := []string{"explore", "code-reviewer", "qwen-9b-fast"}

	got := agentmodel.BuildOverrides(am, nil, "haiku", ids)
	want := map[string]string{"explore": "sonnet", "code-reviewer": "haiku"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("BuildOverrides = %v; want %v (exclude still honored, per-agent still wins)", got, want)
	}
}

func TestBuildOverrides_emptyLayerYieldsEmptyMap(t *testing.T) {
	got := agentmodel.BuildOverrides(config.AgentModels{}, nil, "", []string{"a", "b"})
	if len(got) != 0 {
		t.Errorf("BuildOverrides = %v; want empty so render falls through to catalog", got)
	}
}

func TestParsePairs(t *testing.T) {
	got, err := agentmodel.ParsePairs("explore=sonnet, code-reviewer=opus ,")
	if err != nil {
		t.Fatalf("ParsePairs: %v", err)
	}
	want := map[string]string{"explore": "sonnet", "code-reviewer": "opus"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParsePairs = %v; want %v", got, want)
	}

	for _, bad := range []string{"explore", "=sonnet", "explore="} {
		if _, err := agentmodel.ParsePairs(bad); err == nil {
			t.Errorf("ParsePairs(%q) = nil error; want a parse error", bad)
		}
	}
}

func TestValidate(t *testing.T) {
	set := realisticSet(t)

	valid := []string{
		"sonnet", "opus", "haiku", "inherit", // builtin aliases
		"OPUS",                     // aliases are case-insensitive
		"opus[1m]",                 // context suffix stripped
		"claude-opus-5",            // exact gateway ID
		"qwen",                     // substring of lm-qwen/... — already used by the catalog
		"lm-qwen/qwen3.8-27b",      // exact local model ID
		"claude-haiku-4-5-2025100", // prefix of a real ID
	}
	for _, m := range valid {
		if err := agentmodel.Validate(m, set); err != nil {
			t.Errorf("Validate(%q) = %v; want nil", m, err)
		}
	}

	invalid := []string{"", "   ", "gpt-5", "not-a-real-model", "sonnett"}
	for _, m := range invalid {
		if err := agentmodel.Validate(m, set); err == nil {
			t.Errorf("Validate(%q) = nil; want an error", m)
		}
	}
}

func TestValidate_shortValueDoesNotSubstringMatch(t *testing.T) {
	set := realisticSet(t)
	if err := agentmodel.Validate("q", set); err == nil {
		t.Error(`Validate("q") = nil; want rejection (below the substring floor)`)
	}
}

func TestKnownModels_missingCacheDegradesToWarnOnly(t *testing.T) {
	set, err := agentmodel.KnownModels(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatalf("KnownModels on a missing cache = %v; want nil error", err)
	}
	if set.CacheFound {
		t.Error("CacheFound = true; want false")
	}
	// Aliases still validate, and unknown values are accepted rather than
	// wrongly rejected — this is what keeps `asi validate` green in CI.
	if err := agentmodel.Validate("sonnet", set); err != nil {
		t.Errorf("Validate(sonnet) = %v; want nil", err)
	}
	if err := agentmodel.Validate("some-unknown-model", set); err != nil {
		t.Errorf("Validate on a missing cache = %v; want nil (warn-only)", err)
	}
}

func TestKnownModels_malformedCacheIsAnError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gateway-models.json")
	if err := os.WriteFile(path, []byte(`{"models": [`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := agentmodel.KnownModels(path); err == nil {
		t.Error("KnownModels on malformed JSON = nil error; want a parse error")
	}
}

func TestStripContextSuffix(t *testing.T) {
	tests := map[string]string{
		"opus[1m]":           "opus",
		"claude-fable-5[1m]": "claude-fable-5",
		"opus":               "opus",
		"  sonnet  ":         "sonnet",
		"[1m]":               "[1m]", // no name before the bracket — left alone
	}
	for in, want := range tests {
		if got := agentmodel.StripContextSuffix(in); got != want {
			t.Errorf("StripContextSuffix(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestCandidatesSortedAndDeduped(t *testing.T) {
	set := agentmodel.ModelSet{
		Aliases:    []string{"opus", "sonnet", "opus"},
		GatewayIDs: []string{"claude-opus-5", "sonnet"},
	}
	got := set.Candidates()
	want := []string{"claude-opus-5", "opus", "sonnet"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Candidates = %v; want %v", got, want)
	}
}
