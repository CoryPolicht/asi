package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// _spec builds a CategorySpec for tests.
func _spec(name string, opts ...catOpt) CategorySpec {
	c := &catConfig{name: name}
	for _, o := range opts {
		o(c)
	}
	return CategorySpec{
		Name:            c.name,
		Description:     c.desc,
		Fragment:        c.fragment,
		Agents:          c.agents,
		Skills:          c.skills,
		Hooks:           c.hooks,
		SlashCommands:   c.slashCommands,
		MCPServers:      c.mcpServers,
		Watchers:        c.watchers,
		ClaudeInjection: c.claudeInjection,
	}
}

type catOpt func(*catConfig)

type catConfig struct {
	name            string
	desc            string
	fragment        string
	agents          []string
	skills          []string
	hooks           []string
	slashCommands   []string
	mcpServers      []string
	watchers        []string
	claudeInjection bool
}

func withAgents(ids ...string) catOpt {
	return func(c *catConfig) { c.agents = ids }
}

func withSkills(ids ...string) catOpt {
	return func(c *catConfig) { c.skills = ids }
}

func withHooks(ids ...string) catOpt {
	return func(c *catConfig) { c.hooks = ids }
}

func withSlashCommands(ids ...string) catOpt {
	return func(c *catConfig) { c.slashCommands = ids }
}

func withMCPServers(ids ...string) catOpt {
	return func(c *catConfig) { c.mcpServers = ids }
}

func withClaudeInjection(val bool) catOpt {
	return func(c *catConfig) { c.claudeInjection = val }
}

// ---------------------------------------------------------------------------
// SelectedSpecs
// ---------------------------------------------------------------------------

func TestSelectedSpecs_returnsInSelectionOrder(t *testing.T) {
	specs := map[string]CategorySpec{
		"a": _spec("a"),
		"b": _spec("b"),
		"c": _spec("c"),
	}
	result, err := SelectedSpecs(specs, []string{"c", "a"})
	if err != nil {
		t.Fatalf("SelectedSpecs: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("len = %d, want 2", len(result))
	}
	if result[0].Name != "c" || result[1].Name != "a" {
		t.Errorf("names = %v, want [c, a]", []string{result[0].Name, result[1].Name})
	}
}

func TestSelectedSpecs_caseInsensitive(t *testing.T) {
	specs := map[string]CategorySpec{"obsidian": _spec("obsidian")}
	result, err := SelectedSpecs(specs, []string{"OBSIDIAN"})
	if err != nil {
		t.Fatalf("SelectedSpecs: %v", err)
	}
	if len(result) != 1 || result[0].Name != "obsidian" {
		t.Errorf("got %v, want [obsidian]", result)
	}
}

func TestSelectedSpecs_emptySelection(t *testing.T) {
	specs := map[string]CategorySpec{"a": _spec("a")}
	result, err := SelectedSpecs(specs, []string{})
	if err != nil {
		t.Fatalf("SelectedSpecs: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("got %d, want 0", len(result))
	}
}

func TestSelectedSpecs_stripsWhitespaceAndBlanks(t *testing.T) {
	specs := map[string]CategorySpec{"a": _spec("a")}
	result, err := SelectedSpecs(specs, []string{"  a  ", "", "   "})
	if err != nil {
		t.Fatalf("SelectedSpecs: %v", err)
	}
	if len(result) != 1 || result[0].Name != "a" {
		t.Errorf("got %v, want [a]", result)
	}
}

func TestSelectedSpecs_unknownNameRaises(t *testing.T) {
	specs := map[string]CategorySpec{"a": _spec("a")}
	_, err := SelectedSpecs(specs, []string{"mystery"})
	if err == nil {
		t.Fatal("expected error for unknown name")
	}
}

func TestSelectedSpecs_deduplicates(t *testing.T) {
	specs := map[string]CategorySpec{"a": _spec("a"), "b": _spec("b")}
	result, err := SelectedSpecs(specs, []string{"a", "b", "a"})
	if err != nil {
		t.Fatalf("SelectedSpecs: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("len = %d, want 2", len(result))
	}
}

// ---------------------------------------------------------------------------
// UnionIDs
// ---------------------------------------------------------------------------

func TestUnionIDs_emptySpecs(t *testing.T) {
	if got := UnionIDs([]CategorySpec{}, "agents"); len(got) != 0 {
		t.Errorf("got %v, want empty", got)
	}
}

func TestUnionIDs_agentsField(t *testing.T) {
	s1 := _spec("a", withAgents("x", "y"))
	s2 := _spec("b", withAgents("y", "z"))
	got := UnionIDs([]CategorySpec{s1, s2}, "agents")
	want := map[string]bool{"x": true, "y": true, "z": true}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k := range want {
		if !got[k] {
			t.Errorf("missing %q", k)
		}
	}
}

func TestUnionIDs_skillsField(t *testing.T) {
	s1 := _spec("a", withSkills("s1"))
	s2 := _spec("b", withSkills("s2", "s3"))
	got := UnionIDs([]CategorySpec{s1, s2}, "skills")
	if len(got) != 3 {
		t.Errorf("got %d, want 3", len(got))
	}
}

func TestUnionIDs_hooksField(t *testing.T) {
	s1 := _spec("a", withHooks("h1"))
	got := UnionIDs([]CategorySpec{s1}, "hooks")
	if len(got) != 1 || !got["h1"] {
		t.Errorf("got %v, want {h1}", got)
	}
}

func TestUnionIDs_slashCommandsField(t *testing.T) {
	s1 := _spec("a", withSlashCommands("c1"))
	got := UnionIDs([]CategorySpec{s1}, "slash_commands")
	if len(got) != 1 || !got["c1"] {
		t.Errorf("got %v, want {c1}", got)
	}
}

func TestUnionIDs_mcpServersField(t *testing.T) {
	s1 := _spec("a", withMCPServers("m1"))
	got := UnionIDs([]CategorySpec{s1}, "mcp_servers")
	if len(got) != 1 || !got["m1"] {
		t.Errorf("got %v, want {m1}", got)
	}
}

func TestUnionIDs_unknownFieldRaises(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic for unknown field")
		}
	}()
	UnionIDs([]CategorySpec{_spec("a")}, "not_a_field")
}

// ---------------------------------------------------------------------------
// ShouldInjectForTarget
// ---------------------------------------------------------------------------

func TestShouldInjectForTarget_nonClaudeAlwaysInject(t *testing.T) {
	specNoInject := _spec("x", withClaudeInjection(false))
	for _, target := range []string{"copilot", "openai", "gemini", "agnostic"} {
		if !ShouldInjectForTarget(target, []CategorySpec{specNoInject}) {
			t.Errorf("target %q: expected true, got false", target)
		}
	}
}

func TestShouldInjectForTarget_claudeAllInjectFalse(t *testing.T) {
	specNoInject := _spec("x", withClaudeInjection(false))
	if ShouldInjectForTarget("claude", []CategorySpec{specNoInject}) {
		t.Error("expected false when all ClaudeInjection=false")
	}
}

func TestShouldInjectForTarget_claudeAnyInjectTrue(t *testing.T) {
	a := _spec("a", withClaudeInjection(false))
	b := _spec("b", withClaudeInjection(true))
	if !ShouldInjectForTarget("claude", []CategorySpec{a, b}) {
		t.Error("expected true when any ClaudeInjection=true")
	}
}

func TestShouldInjectForTarget_claudeEmptySpecs(t *testing.T) {
	if !ShouldInjectForTarget("claude", []CategorySpec{}) {
		t.Error("expected true when no specs selected")
	}
}

func TestShouldInjectForTarget_unknownTarget(t *testing.T) {
	specNoInject := _spec("x", withClaudeInjection(false))
	if !ShouldInjectForTarget("mystery", []CategorySpec{specNoInject}) {
		t.Error("unknown target treated as non-claude → inject")
	}
}

// ---------------------------------------------------------------------------
// ResolveClaudeInjection
// ---------------------------------------------------------------------------

func TestResolveClaudeInjection_explicitFalse(t *testing.T) {
	got, err := ResolveClaudeInjection(map[string]interface{}{"claudeInjection": false, "hooks": []interface{}{}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got {
		t.Error("expected false")
	}
}

func TestResolveClaudeInjection_explicitTrue(t *testing.T) {
	got, err := ResolveClaudeInjection(map[string]interface{}{"claudeInjection": true, "hooks": []interface{}{"h"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got {
		t.Error("expected true")
	}
}

func TestResolveClaudeInjection_defaultsTrueNoAddons(t *testing.T) {
	for _, raw := range []map[string]interface{}{
		{},
		{"fragment": "x.md"},
		{"agents": []interface{}{"a"}, "skills": []interface{}{"s"}},
	} {
		got, err := ResolveClaudeInjection(raw)
		if err != nil {
			t.Fatalf("unexpected error for %v: %v", raw, err)
		}
		if !got {
			t.Errorf("%v: expected true, got false", raw)
		}
	}
}

func TestResolveClaudeInjection_defaultsFalseWithHooks(t *testing.T) {
	got, err := ResolveClaudeInjection(map[string]interface{}{"hooks": []interface{}{"h"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got {
		t.Error("expected false with hooks")
	}
}

func TestResolveClaudeInjection_defaultsFalseWithSlashCommands(t *testing.T) {
	got, err := ResolveClaudeInjection(map[string]interface{}{"slashCommands": []interface{}{"c"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got {
		t.Error("expected false with slashCommands")
	}
}

func TestResolveClaudeInjection_defaultsFalseWithMCP(t *testing.T) {
	got, err := ResolveClaudeInjection(map[string]interface{}{"mcpServers": []interface{}{"m"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got {
		t.Error("expected false with mcpServers")
	}
}

func TestResolveClaudeInjection_rejectsNonBool(t *testing.T) {
	_, err := ResolveClaudeInjection(map[string]interface{}{"claudeInjection": "yes"})
	if err == nil {
		t.Fatal("expected error for non-bool claudeInjection")
	}
	if !strings.Contains(err.Error(), "claudeInjection must be bool") {
		t.Errorf("expected 'claudeInjection must be bool' in error, got: %v", err)
	}
}

// ---------------------------------------------------------------------------
// LoadCategories malformed-input tests
// ---------------------------------------------------------------------------

func TestLoadCategories_nonStringArrayEntry(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":[123]}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for non-string array entry in agents")
	}
	if !strings.Contains(err.Error(), "must be string") {
		t.Errorf("expected 'must be string' in error, got: %v", err)
	}
}

func TestLoadCategories_nonListArrayField(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":"not-a-list"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for non-list array field in agents")
	}
}

func TestLoadCategories_nonBoolClaudeInjection(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","claudeInjection":"yes"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for non-bool claudeInjection")
	}
	if !strings.Contains(err.Error(), "claudeInjection must be bool") {
		t.Errorf("expected 'claudeInjection must be bool' in error, got: %v", err)
	}
}

func TestLoadCategories_missingName(t *testing.T) {
	cats := []byte(`[{"description":"no name"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for missing category name")
	}
}

func TestLoadCategories_missingDescription(t *testing.T) {
	cats := []byte(`[{"name":"x"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for missing category description")
	}
}

func TestLoadCategories_duplicateNames(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d"},{"name":"x","description":"d2"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for duplicate category names")
	}
}

func TestLoadCategories_emptyName(t *testing.T) {
	cats := []byte(`[{"name":"","description":"d"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for empty category name")
	}
}

func TestLoadCategories_emptyDescription(t *testing.T) {
	cats := []byte(`[{"name":"x","description":""}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for empty category description")
	}
}

func TestLoadCategories_nonArrayCategoriesJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for non-array categories.json")
	}
}

func TestLoadCategories_missingFileReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("expected no error for missing file, got: %v", err)
	}
	if specs == nil {
		t.Error("expected non-nil map for missing file")
	}
	if len(specs) != 0 {
		t.Errorf("expected empty map, got %d entries", len(specs))
	}
}

func TestLoadCategories_validCategoryWithAllFields(t *testing.T) {
	cats := []byte(`[{"name":"codebase","description":"Inject codebase context.","fragment":"x.md","hooks":["h1"],"slashCommands":["s1"],"mcpServers":["m1"],"watchers":["w1"]}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("LoadCategories: %v", err)
	}
	if len(specs) != 1 {
		t.Fatalf("expected 1 category, got %d", len(specs))
	}
	cat := specs["codebase"]
	if cat.Name != "codebase" {
		t.Errorf("Name = %q, want %q", cat.Name, "codebase")
	}
	if cat.Fragment != "x.md" {
		t.Errorf("Fragment = %q, want %q", cat.Fragment, "x.md")
	}
	if len(cat.Hooks) != 1 || cat.Hooks[0] != "h1" {
		t.Errorf("Hooks = %v, want [h1]", cat.Hooks)
	}
	if len(cat.SlashCommands) != 1 || cat.SlashCommands[0] != "s1" {
		t.Errorf("SlashCommands = %v, want [s1]", cat.SlashCommands)
	}
	if len(cat.MCPServers) != 1 || cat.MCPServers[0] != "m1" {
		t.Errorf("MCPServers = %v, want [m1]", cat.MCPServers)
	}
	if len(cat.Watchers) != 1 || cat.Watchers[0] != "w1" {
		t.Errorf("Watchers = %v, want [w1]", cat.Watchers)
	}
}

func TestLoadCategories_blankIdsFiltered(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":["good","","  ","also-good"]}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("LoadCategories: %v", err)
	}
	want := []string{"good", "also-good"}
	if len(specs["x"].Agents) != len(want) {
		t.Fatalf("Agents = %v, want %v", specs["x"].Agents, want)
	}
	for i, w := range want {
		if specs["x"].Agents[i] != w {
			t.Errorf("Agents[%d] = %q, want %q", i, specs["x"].Agents[i], w)
		}
	}
}

func TestLoadCategories_nonStringFragment(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","fragment":123}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for non-string fragment")
	}
}

func TestLoadCategories_claudeInjectionDefaultsFalseWithHooks(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","hooks":["h1"]}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("LoadCategories: %v", err)
	}
	if specs["x"].ClaudeInjection {
		t.Error("category with hooks should have ClaudeInjection=false by default")
	}
}

func TestLoadCategories_claudeInjectionDefaultsTrueNoAddons(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"x"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("LoadCategories: %v", err)
	}
	if !specs["x"].ClaudeInjection {
		t.Error("category without addons should have ClaudeInjection=true by default")
	}
}

func TestLoadCategories_explicitClaudeInjectionWins(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","hooks":["h1"],"claudeInjection":true}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("LoadCategories: %v", err)
	}
	if !specs["x"].ClaudeInjection {
		t.Error("explicit claudeInjection:true should win over addon default")
	}
}

func TestLoadCategories_nameLowercasedKey(t *testing.T) {
	cats := []byte(`[{"name":"MixedCase","description":"d"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	specs, err := LoadCategories(dir)
	if err != nil {
		t.Fatalf("LoadCategories: %v", err)
	}
	if _, ok := specs["mixedcase"]; !ok {
		t.Error("category name should be lowercased as key")
	}
}

func TestLoadCategories_malformedJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

func TestLoadCategories_camelCaseFieldNames(t *testing.T) {
	// Verify that the raw JSON field names (camelCase) are preserved in error messages.
	cats := []byte(`[{"name":"x","description":"d","slashCommands":"not-a-list"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for non-list field")
	}
	if !strings.Contains(err.Error(), "slashCommands") {
		t.Errorf("error should mention 'slashCommands', got: %v", err)
	}
}

func TestLoadCategories_caseInsensitiveCategoryName(t *testing.T) {
	cats := []byte(`[{"name":"CODEBASE","description":"d"},{"name":"codebase","description":"d2"}]`)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), cats, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadCategories(dir)
	if err == nil {
		t.Fatal("expected error for duplicate category names (case-insensitive)")
	}
}
