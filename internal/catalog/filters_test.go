package catalog

import (
	"slices"
	"testing"
)

// _agentEntries returns the test fixture entries used across filter tests.
func _agentEntries() []Agent {
	return []Agent{
		{ID: "agent-a", ProjectDomains: []string{"AI-Dev-Platform", "Echo-Agent-Orchestration"}},
		{ID: "agent-b", ProjectDomains: []string{"Admin-Dashboard"}},
		{ID: "agent-c", ProjectDomains: []string{"AI-Dev-Platform"}},
		{ID: "agent-d", ProjectDomains: []string{}},
		{ID: "agent-e"}, // missing projectDomains
		{ID: "agent-f", ProjectDomains: nil},
	}
}

func _skillEntries() []Skill {
	return []Skill{
		{ID: "task-create"},
		{ID: "vault-review"},
		{ID: "grpc-service-design"},
	}
}

// ---------------------------------------------------------------------------
// FilterByDomains
// ---------------------------------------------------------------------------

func TestFilterByDomains_emptyReturnsAll(t *testing.T) {
	result := FilterByDomains(_agentEntries(), []string{})
	if len(result) != len(_agentEntries()) {
		t.Errorf("expected all entries, got %d", len(result))
	}
}

func TestFilterByDomains_singleMatch(t *testing.T) {
	result := FilterByDomains(_agentEntries(), []string{"Admin-Dashboard"})
	if len(result) != 1 || result[0].ID != "agent-b" {
		t.Errorf("expected [agent-b], got %v", result)
	}
}

func TestFilterByDomains_multiDomainUnion(t *testing.T) {
	result := FilterByDomains(_agentEntries(), []string{"AI-Dev-Platform", "Admin-Dashboard"})
	ids := make([]string, len(result))
	for i, a := range result {
		ids[i] = a.ID
	}
	want := []string{"agent-a", "agent-b", "agent-c"}
	slices.Sort(ids)
	slices.Sort(want)
	if len(ids) != len(want) {
		t.Errorf("length: got %d, want %d", len(ids), len(want))
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Errorf("ids[%d] = %q, want %q", i, ids[i], want[i])
		}
	}
}

func TestFilterByDomains_caseInsensitive(t *testing.T) {
	result := FilterByDomains(_agentEntries(), []string{"ai-dev-platform"})
	ids := make([]string, len(result))
	for i, a := range result {
		ids[i] = a.ID
	}
	if len(ids) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(ids))
	}
	if (ids[0] != "agent-a" || ids[1] != "agent-c") && (ids[0] != "agent-c" || ids[1] != "agent-a") {
		t.Errorf("got %v, want [agent-a, agent-c]", ids)
	}

	resultUpper := FilterByDomains(_agentEntries(), []string{"ADMIN-DASHBOARD"})
	if len(resultUpper) != 1 || resultUpper[0].ID != "agent-b" {
		t.Errorf("upper case: got %v, want [agent-b]", resultUpper)
	}
}

func TestFilterByDomains_handlesMissingProjectDomains(t *testing.T) {
	result := FilterByDomains(_agentEntries(), []string{"AI-Dev-Platform"})
	ids := make([]string, len(result))
	for i, a := range result {
		ids[i] = a.ID
	}
	for _, skip := range []string{"agent-d", "agent-e", "agent-f"} {
		for _, id := range ids {
			if id == skip {
				t.Errorf("unexpected match for %s", skip)
			}
		}
	}
}

func TestFilterByDomains_stripsWhitespace(t *testing.T) {
	result := FilterByDomains(_agentEntries(), []string{"  AI-Dev-Platform  ", "", "   "})
	ids := make([]string, len(result))
	for i, a := range result {
		ids[i] = a.ID
	}
	if len(ids) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(ids))
	}
}

// ---------------------------------------------------------------------------
// CollectKnownDomains
// ---------------------------------------------------------------------------

func TestCollectKnownDomains(t *testing.T) {
	known := CollectKnownDomains(_agentEntries())
	want := map[string]bool{
		"AI-Dev-Platform":          true,
		"Echo-Agent-Orchestration": true,
		"Admin-Dashboard":          true,
	}
	if len(known) != len(want) {
		t.Fatalf("len(known) = %d, want %d", len(known), len(want))
	}
	for k := range want {
		if !known[k] {
			t.Errorf("known missing %q", k)
		}
	}
}

func TestCollectKnownDomains_empty(t *testing.T) {
	if got := CollectKnownDomains([]Agent{}); len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}
}

func TestCollectKnownDomains_allMissing(t *testing.T) {
	entries := []Agent{{ID: "x"}, {ID: "y", ProjectDomains: nil}}
	if got := CollectKnownDomains(entries); len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}
}

// ---------------------------------------------------------------------------
// FindUnknownDomains
// ---------------------------------------------------------------------------

func TestFindUnknownDomains_caseInsensitive(t *testing.T) {
	known := []string{"AI-Dev-Platform", "Admin-Dashboard"}
	unknown := FindUnknownDomains([]string{"ai-dev-platform", "ADMIN-DASHBOARD", "Mystery-Domain"}, known)
	if len(unknown) != 1 || unknown[0] != "Mystery-Domain" {
		t.Errorf("unknown = %v, want [Mystery-Domain]", unknown)
	}
}

func TestFindUnknownDomains_allKnown(t *testing.T) {
	if got := FindUnknownDomains([]string{"ai-dev-platform"}, []string{"AI-Dev-Platform"}); len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}
}

func TestFindUnknownDomains_allUnknown(t *testing.T) {
	got := FindUnknownDomains([]string{"foo", "bar"}, []string{"AI-Dev-Platform"})
	if len(got) != 2 {
		t.Fatalf("got %d, want 2", len(got))
	}
}

func TestFindUnknownDomains_skipsBlank(t *testing.T) {
	got := FindUnknownDomains([]string{"", "   ", "AI-Dev-Platform"}, []string{"AI-Dev-Platform"})
	if len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}
}

// ---------------------------------------------------------------------------
// FilterByCategories
// ---------------------------------------------------------------------------

func _catSpec(name string, agents, skills []string) CategorySpec {
	return CategorySpec{
		Name:            name,
		Description:     name,
		Fragment:        "",
		Agents:          agents,
		Skills:          skills,
		Hooks:           nil,
		SlashCommands:   nil,
		MCPServers:      nil,
		Watchers:        nil,
		ClaudeInjection: true,
	}
}

func TestFilterByCategories_emptySpecsReturnsAll(t *testing.T) {
	entries := []Agent{{ID: "a"}, {ID: "b"}}
	result := FilterByCategories(entries, nil, "agents")
	if len(result) != 2 {
		t.Errorf("expected all, got %d", len(result))
	}
}

func TestFilterByCategories_singleCategoryAgents(t *testing.T) {
	entries := []Agent{{ID: "obsidian-curator"}, {ID: "go-mcp-engineer"}, {ID: "agent-z"}}
	spec := _catSpec("obsidian", []string{"obsidian-curator"}, nil)
	result := FilterByCategories(entries, []CategorySpec{spec}, "agents")
	if len(result) != 1 || result[0].ID != "obsidian-curator" {
		t.Errorf("got %v, want [obsidian-curator]", result)
	}
}

func TestFilterByCategories_singleCategorySkills(t *testing.T) {
	entries := _skillEntries()
	spec := _catSpec("obsidian", nil, []string{"task-create", "vault-review"})
	result := FilterByCategories(entries, []CategorySpec{spec}, "skills")
	if len(result) != 2 {
		t.Fatalf("expected 2, got %d", len(result))
	}
}

func TestFilterByCategories_unionAcrossSpecs(t *testing.T) {
	entries := _skillEntries()
	s1 := _catSpec("obsidian", nil, []string{"task-create"})
	s2 := _catSpec("infra", nil, []string{"grpc-service-design"})
	result := FilterByCategories(entries, []CategorySpec{s1, s2}, "skills")
	ids := make([]string, len(result))
	for i, s := range result {
		ids[i] = s.ID
	}
	if len(ids) != 2 {
		t.Errorf("got %d, want 2", len(ids))
	}
}

func TestFilterByCategories_excludesUnlisted(t *testing.T) {
	entries := []Agent{{ID: "obsidian-curator"}, {ID: "go-mcp-engineer"}, {ID: "agent-z"}}
	spec := _catSpec("obsidian", []string{"obsidian-curator"}, nil)
	result := FilterByCategories(entries, []CategorySpec{spec}, "agents")
	ids := make(map[string]bool)
	for _, a := range result {
		ids[a.ID] = true
	}
	if ids["go-mcp-engineer"] || ids["agent-z"] {
		t.Error("unlisted agents should be excluded")
	}
}

func TestFilterByCategories_preservesEntryOrder(t *testing.T) {
	entries := []Agent{{ID: "agent-z"}, {ID: "obsidian-curator"}}
	spec := _catSpec("x", []string{"agent-z", "obsidian-curator"}, nil)
	result := FilterByCategories(entries, []CategorySpec{spec}, "agents")
	ids := make([]string, len(result))
	for i, a := range result {
		ids[i] = a.ID
	}
	if ids[0] != "agent-z" || ids[1] != "obsidian-curator" {
		t.Errorf("order = %v, want [agent-z, obsidian-curator]", ids)
	}
}

func TestFilterByCategories_unknownFieldRaises(t *testing.T) {
	entries := []Agent{{ID: "a"}}
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic for unknown field")
		}
	}()
	FilterByCategories(entries, []CategorySpec{_catSpec("x", nil, nil)}, "not_a_field")
}

func TestFilterByCategories_emptyMembershipIsNeutral(t *testing.T) {
	entries := []Agent{{ID: "a"}, {ID: "b"}}
	spec := _catSpec("x", []string{}, nil)
	result := FilterByCategories(entries, []CategorySpec{spec}, "agents")
	if len(result) != 2 {
		t.Errorf("expected all, got %d", len(result))
	}
}

func TestFilterByCategories_oneListingOneNeutral(t *testing.T) {
	entries := []Agent{{ID: "obsidian-curator"}, {ID: "agent-z"}}
	listing := _catSpec("a", []string{"obsidian-curator"}, nil)
	neutral := _catSpec("b", nil, nil)
	result := FilterByCategories(entries, []CategorySpec{listing, neutral}, "agents")
	if len(result) != 1 || result[0].ID != "obsidian-curator" {
		t.Errorf("got %v, want [obsidian-curator]", result)
	}
}

// ---------------------------------------------------------------------------
// NormalizeIDs
// ---------------------------------------------------------------------------

func TestNormalizeIDs_emptyInput(t *testing.T) {
	if got := NormalizeIDs(""); len(got) != 0 {
		t.Errorf("got %v, want []", got)
	}
}

func TestNormalizeIDs_nilInput(t *testing.T) {
	if got := NormalizeIDs(""); len(got) != 0 {
		t.Errorf("got %v, want []", got)
	}
}

func TestNormalizeIDs_deduplicates(t *testing.T) {
	got := NormalizeIDs("a,b,a,c,b")
	want := []string{"a", "b", "c"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestNormalizeIDs_stripsWhitespace(t *testing.T) {
	got := NormalizeIDs("  a  , ,  b  ")
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Errorf("got %v, want [a, b]", got)
	}
}

func TestNormalizeIDs_skipsBlank(t *testing.T) {
	got := NormalizeIDs("a,,b, ,c")
	if len(got) != 3 {
		t.Errorf("got %d, want 3", len(got))
	}
}
