package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// _fixtureCatalog builds a minimal catalog tree under t.TempDir() with
// agents.json, skills.json, and categories.json.
func _fixtureCatalog(t *testing.T, agents, skills, cats []byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range map[string][]byte{
		"agents.json":     agents,
		"skills.json":     skills,
		"categories.json": cats,
	} {
		if content != nil {
			if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
				t.Fatalf("write fixture %s: %v", name, err)
			}
		}
	}
	return dir
}

func TestLoad_emptyCatalog(t *testing.T) {
	emptyArr := []byte("[]")
	dir := _fixtureCatalog(t, emptyArr, emptyArr, nil)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Agents) != 0 {
		t.Errorf("expected 0 agents, got %d", len(c.Agents))
	}
	if len(c.Skills) != 0 {
		t.Errorf("expected 0 skills, got %d", len(c.Skills))
	}
}

func TestLoad_missingFile(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load with missing files: %v", err)
	}
	if len(c.Agents) != 0 || len(c.Skills) != 0 {
		t.Error("expected empty catalog when no JSON files exist")
	}
}

func TestLoad_malformedJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for malformed JSON, got nil")
	}
}

func TestLoad_validAgent(t *testing.T) {
	agents := []byte(`[{"id":"python-pro","displayName":"Python Pro","description":"Senior Python dev.","projectDomains":["AI","Logging"],"skills":["verify"],"toolMappings":{"claudeTools":"Read, Write"}}]`)
	dir := _fixtureCatalog(t, agents, nil, nil)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Agents) != 1 {
		t.Fatalf("expected 1 agent, got %d", len(c.Agents))
	}
	a := c.Agents[0]
	if a.ID != "python-pro" {
		t.Errorf("ID = %q, want %q", a.ID, "python-pro")
	}
	if a.DisplayName != "Python Pro" {
		t.Errorf("DisplayName = %q, want %q", a.DisplayName, "Python Pro")
	}
	if a.Description != "Senior Python dev." {
		t.Errorf("Description = %q, want %q", a.Description, "Senior Python dev.")
	}
	if len(a.ProjectDomains) != 2 || a.ProjectDomains[0] != "AI" {
		t.Errorf("ProjectDomains = %v, want [AI Logging]", a.ProjectDomains)
	}
	if len(a.Skills) != 1 || a.Skills[0] != "verify" {
		t.Errorf("Skills = %v, want [verify]", a.Skills)
	}
	// toolMappings is an open map — check raw JSON preserved.
	if len(a.ToolMappings) != 1 {
		t.Errorf("ToolMappings length = %d, want 1", len(a.ToolMappings))
	}
}

func TestLoad_validSkill(t *testing.T) {
	skills := []byte(`[{"id":"verify","description":"Verify a change.","projectDomains":["General"]}]`)
	dir := _fixtureCatalog(t, nil, skills, nil)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Skills) != 1 {
		t.Fatalf("expected 1 skill, got %d", len(c.Skills))
	}
	s := c.Skills[0]
	if s.ID != "verify" {
		t.Errorf("ID = %q, want %q", s.ID, "verify")
	}
	if s.Description != "Verify a change." {
		t.Errorf("Description = %q, want %q", s.Description, "Verify a change.")
	}
	if len(s.ProjectDomains) != 1 || s.ProjectDomains[0] != "General" {
		t.Errorf("ProjectDomains = %v, want [General]", s.ProjectDomains)
	}
}

func TestLoad_missingProjectDomainsFields(t *testing.T) {
	agents := []byte(`[{"id":"a","displayName":"A","description":"desc"}]`)
	dir := _fixtureCatalog(t, agents, nil, nil)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Agents[0].ProjectDomains) != 0 {
		t.Error("missing projectDomains should yield empty slice, not nil")
	}
	if len(c.Agents[0].Skills) != 0 {
		t.Error("missing skills should yield empty slice, not nil")
	}
}

func TestLoad_categoriesLoaded(t *testing.T) {
	cats := []byte(`[{"name":"codebase","description":"Inject codebase context.","fragment":"x.md","hooks":["h1"],"slashCommands":["s1"],"mcpServers":["m1"],"watchers":["w1"]}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Categories) != 1 {
		t.Fatalf("expected 1 category, got %d", len(c.Categories))
	}
	cat := c.Categories["codebase"]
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

func TestLoad_categoriesNoClaudeInjection(t *testing.T) {
	// Category with addons → claudeInjection defaults to false.
	cats := []byte(`[{"name":"obsidian","description":"Vault mgmt.","hooks":["h1"]}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Categories["obsidian"].ClaudeInjection {
		t.Error("category with hooks should have ClaudeInjection=false by default")
	}
}

func TestLoad_categoriesNoAddonsClaudeInjectionTrue(t *testing.T) {
	cats := []byte(`[{"name":"codebase","description":"codebase context"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !c.Categories["codebase"].ClaudeInjection {
		t.Error("category without addons should have ClaudeInjection=true by default")
	}
}

func TestLoad_categoriesExplicitClaudeInjection(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"x","hooks":["h1"],"claudeInjection":true}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !c.Categories["x"].ClaudeInjection {
		t.Error("explicit claudeInjection:true should win")
	}
}

func TestLoad_agentsJSONMustBeArray(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-array agents.json")
	}
}

func TestLoad_skillsJSONMustBeArray(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-array skills.json")
	}
}

func TestLoad_categoriesJSONMustBeArray(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-array categories.json")
	}
}

func TestLoad_categoryRequiresName(t *testing.T) {
	cats := []byte(`[{"description":"no name"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for missing category name")
	}
}

func TestLoad_categoryRequiresDescription(t *testing.T) {
	cats := []byte(`[{"name":"x"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for missing category description")
	}
}

func TestLoad_categoryDuplicateNames(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d"},{"name":"x","description":"d2"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for duplicate category names")
	}
}

func TestLoad_categoryNameLowercased(t *testing.T) {
	cats := []byte(`[{"name":"MixedCase","description":"d"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := c.Categories["mixedcase"]; !ok {
		t.Error("category name should be lowercased as key")
	}
}

func TestLoad_categoryAgentsSkillsArrays(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":["a1","a2"],"skills":["s1"]}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.Categories["x"].Agents) != 2 {
		t.Errorf("Agents len = %d, want 2", len(c.Categories["x"].Agents))
	}
	if c.Categories["x"].Agents[0] != "a1" || c.Categories["x"].Agents[1] != "a2" {
		t.Errorf("Agents = %v, want [a1 a2]", c.Categories["x"].Agents)
	}
	if len(c.Categories["x"].Skills) != 1 || c.Categories["x"].Skills[0] != "s1" {
		t.Errorf("Skills = %v, want [s1]", c.Categories["x"].Skills)
	}
}

func TestLoad_categoryBlankIdsFiltered(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":["good","","  ","also-good"]}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []string{"good", "also-good"}
	if len(c.Categories["x"].Agents) != len(want) {
		t.Fatalf("Agents = %v, want %v", c.Categories["x"].Agents, want)
	}
	for i, w := range want {
		if c.Categories["x"].Agents[i] != w {
			t.Errorf("Agents[%d] = %q, want %q", i, c.Categories["x"].Agents[i], w)
		}
	}
}

func TestLoad_categoryNonStringArrayEntry(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":[123]}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-string array entry")
	}
}

func TestLoad_categoryNonListArrayField(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","agents":"not-a-list"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-list array field")
	}
}

func TestLoad_categoryNonBoolClaudeInjection(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","claudeInjection":"yes"}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-bool claudeInjection")
	}
	if !strings.Contains(err.Error(), "claudeInjection must be bool") {
		t.Errorf("expected 'claudeInjection must be bool' in error, got: %v", err)
	}
}

func TestLoad_categoryNonStringFragment(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","fragment":123}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	_, err := Load(dir)
	if err == nil {
		t.Fatal("expected error for non-string fragment")
	}
}

func TestLoad_categoryWhitespaceOnlyFragmentIsNil(t *testing.T) {
	cats := []byte(`[{"name":"x","description":"d","fragment":"   "}]`)
	dir := _fixtureCatalog(t, nil, nil, cats)
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Categories["x"].Fragment != "" {
		t.Errorf("Fragment = %q, want empty", c.Categories["x"].Fragment)
	}
}

func TestLoad_scheduleIDs(t *testing.T) {
	// Schedules are loaded from catalog/schedules/ directory as JSON files.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	schedDir := filepath.Join(dir, "schedules")
	if err := os.MkdirAll(schedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	schedData, _ := json.Marshal(map[string]interface{}{
		"id":   "test-sched",
		"cron": "0 9 * * *",
	})
	if err := os.WriteFile(filepath.Join(schedDir, "test-sched.json"), schedData, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.ScheduleIDs) != 1 || c.ScheduleIDs[0] != "test-sched" {
		t.Errorf("ScheduleIDs = %v, want [test-sched]", c.ScheduleIDs)
	}
}

func TestLoad_watcherIDs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "agents.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	watchDir := filepath.Join(dir, "watchers")
	if err := os.MkdirAll(watchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	watchData, _ := json.Marshal(map[string]interface{}{
		"id":       "test-watcher",
		"kind":     "http-poll",
		"interval": "300",
	})
	if err := os.WriteFile(filepath.Join(watchDir, "test-watcher.json"), watchData, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(c.WatcherIDs) != 1 || c.WatcherIDs[0] != "test-watcher" {
		t.Errorf("WatcherIDs = %v, want [test-watcher]", c.WatcherIDs)
	}
}
