package agnostic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// _agentA is a minimal agent fixture.
var _agentA = map[string]interface{}{
	"id":             "agent-a",
	"displayName":    "Agent A",
	"description":    "A test agent",
	"projectDomains": []string{"domain-1"},
	"skills":         []string{},
}

// _skillX is a minimal skill fixture.
var _skillX = map[string]interface{}{
	"id":             "skill-x",
	"description":    "A test skill",
	"projectDomains": []string{"domain-1"},
}

// _agentB is a second agent with a different domain.
var _agentB = map[string]interface{}{
	"id":             "agent-b",
	"displayName":    "Agent B",
	"description":    "B test agent",
	"projectDomains": []string{"domain-2"},
	"skills":         []string{},
}

// _skillY is a second skill with a different domain.
var _skillY = map[string]interface{}{
	"id":             "skill-y",
	"description":    "Y test skill",
	"projectDomains": []string{"domain-2"},
}

// _agentC is an agent that declares a skill, for agent→skill coupling.
var _agentC = map[string]interface{}{
	"id":             "agent-c",
	"displayName":    "Agent C",
	"description":    "C test agent with a skill",
	"projectDomains": []string{"domain-1"},
	"skills":         []string{"skill-x"},
}

// makeTestCatalog creates a minimal catalog tree under t.TempDir() with the
// given agents and skills. Returns (catalogRoot, repoRoot).
func makeTestCatalog(t *testing.T, agents []map[string]interface{}, skills []map[string]interface{}) (string, string) {
	t.Helper()
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")

	agentsJSON, err := json.Marshal(agents)
	if err != nil {
		t.Fatal(err)
	}
	skillsJSON, err := json.Marshal(skills)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogRoot, "skills.json"), skillsJSON, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(repoRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	return catalogRoot, repoRoot
}

// ---------------------------------------------------------------------------
// AgnosticPaths
// ---------------------------------------------------------------------------

func TestAgnosticPathsLocal(t *testing.T) {
	repoRoot := t.TempDir()
	paths := AgnosticPaths("local", repoRoot)
	if len(paths) != 1 {
		t.Fatalf("expected 1 path, got %d", len(paths))
	}
	if paths[0]["agents"] != filepath.Join(repoRoot, ".agents", "agents") {
		t.Errorf("agents path = %q, want %q", paths[0]["agents"], filepath.Join(repoRoot, ".agents", "agents"))
	}
	if paths[0]["skills"] != filepath.Join(repoRoot, ".agents", "skills") {
		t.Errorf("skills path = %q, want %q", paths[0]["skills"], filepath.Join(repoRoot, ".agents", "skills"))
	}
}

func TestAgnosticPathsGlobal(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)
	repoRoot := t.TempDir()
	paths := AgnosticPaths("global", repoRoot)
	if len(paths) != 1 {
		t.Fatalf("expected 1 path, got %d", len(paths))
	}
	if paths[0]["agents"] != filepath.Join(fakeHome, ".agents", "agents") {
		t.Errorf("agents path = %q, want %q", paths[0]["agents"], filepath.Join(fakeHome, ".agents", "agents"))
	}
	if paths[0]["skills"] != filepath.Join(fakeHome, ".agents", "skills") {
		t.Errorf("skills path = %q, want %q", paths[0]["skills"], filepath.Join(fakeHome, ".agents", "skills"))
	}
}

func TestAgnosticPathsBoth(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)
	repoRoot := t.TempDir()
	paths := AgnosticPaths("both", repoRoot)
	if len(paths) != 2 {
		t.Fatalf("expected 2 paths, got %d", len(paths))
	}
}

// ---------------------------------------------------------------------------
// Install — basic local scope
// ---------------------------------------------------------------------------

func TestInstallAgnosticLocal(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t, []map[string]interface{}{_agentA}, []map[string]interface{}{_skillX})

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	ids := make(map[string]bool)
	for _, a := range assets {
		ids[a.ID] = true
	}
	if !ids["agent-a"] || !ids["skill-x"] {
		t.Errorf("expected agent-a and skill-x, got %v", ids)
	}

	agentFile := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if _, err := os.Stat(agentFile); os.IsNotExist(err) {
		t.Errorf("expected agent file %s to exist", agentFile)
	}

	skillFile := filepath.Join(repoRoot, ".agents", "skills", "skill-x", "SKILL.md")
	if _, err := os.Stat(skillFile); os.IsNotExist(err) {
		t.Errorf("expected skill file %s to exist", skillFile)
	}
}

// ---------------------------------------------------------------------------
// Install — global scope
// ---------------------------------------------------------------------------

func TestInstallAgnosticGlobal(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)

	catalogRoot, repoRoot := makeTestCatalog(t, []map[string]interface{}{_agentA}, []map[string]interface{}{})

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "global",
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	var agentIDs []string
	for _, a := range assets {
		if a.Type == "agent" {
			agentIDs = append(agentIDs, a.ID)
		}
	}
	if len(agentIDs) != 1 || agentIDs[0] != "agent-a" {
		t.Errorf("expected agent-a, got %v", agentIDs)
	}

	agentFile := filepath.Join(fakeHome, ".agents", "agents", "agent-a.md")
	if _, err := os.Stat(agentFile); os.IsNotExist(err) {
		t.Errorf("expected agent file %s to exist", agentFile)
	}
}

// ---------------------------------------------------------------------------
// Install — use_targets reads pre-rendered
// ---------------------------------------------------------------------------

func TestInstallAgnosticUseTargets(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")
	targetsDir := filepath.Join(tmp, "targets", "agnostic", "agents")

	// Create catalog with a single agent.
	agentsJSON, _ := json.Marshal([]map[string]interface{}{
		{"id": "agent-t", "displayName": "Agent T", "description": "T", "projectDomains": []string{}, "skills": []string{}},
	})
	skillsJSON, _ := json.Marshal([]map[string]interface{}{})
	_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0o755)
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), skillsJSON, 0o644)
	_ = os.MkdirAll(targetsDir, 0o755)
	_ = os.MkdirAll(repoRoot, 0o755)

	// Pre-rendered target content.
	preRendered := "---\nname: agent-t\n---\n\n### PRE-RENDERED BODY\n"
	_ = os.WriteFile(filepath.Join(targetsDir, "agent-t.md"), []byte(preRendered), 0o644)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      false,
		UseTargets:  true,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	agentFile := filepath.Join(repoRoot, ".agents", "agents", "agent-t.md")
	content, err := os.ReadFile(agentFile)
	if err != nil {
		t.Fatalf("read agent file: %v", err)
	}
	if !strings.Contains(string(content), "PRE-RENDERED BODY") {
		t.Errorf("expected PRE-RENDERED BODY in content, got: %s", string(content))
	}
	_ = assets // we verified the file content above
}

// ---------------------------------------------------------------------------
// Install — domain filter
// ---------------------------------------------------------------------------

func TestInstallAgnosticDomainFilter(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentB},
		[]map[string]interface{}{_skillX, _skillY},
	)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Domains:     []string{"domain-1"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	var agentIDs, skillIDs []string
	for _, a := range assets {
		if a.Type == "agent" {
			agentIDs = append(agentIDs, a.ID)
		}
		if a.Type == "skill" {
			skillIDs = append(skillIDs, a.ID)
		}
	}
	if len(agentIDs) != 1 || agentIDs[0] != "agent-a" {
		t.Errorf("expected [agent-a], got %v", agentIDs)
	}
	if len(skillIDs) != 1 || skillIDs[0] != "skill-x" {
		t.Errorf("expected [skill-x], got %v", skillIDs)
	}
}

// ---------------------------------------------------------------------------
// Install — agent ID filter
// ---------------------------------------------------------------------------

func TestInstallAgnosticAgentFilter(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentB},
		[]map[string]interface{}{_skillX, _skillY},
	)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Agents:      []string{"agent-a"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	// Only the selected agent — no skills, no shared scripts.
	var agentAssets, otherAssets []string
	for _, a := range assets {
		if a.Type == "agent" {
			agentAssets = append(agentAssets, a.ID)
		} else {
			otherAssets = append(otherAssets, a.Type+"/"+a.ID)
		}
	}
	if len(agentAssets) != 1 || agentAssets[0] != "agent-a" {
		t.Errorf("expected [agent-a], got %v", agentAssets)
	}
	if len(otherAssets) != 0 {
		t.Errorf("agent-only install must not place skills or scripts, got %v", otherAssets)
	}

	if !fileExists(t, filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")) {
		t.Error("expected .agents/agents/agent-a.md")
	}
	if fileExists(t, filepath.Join(repoRoot, ".agents", "agents", "agent-b.md")) {
		t.Error("did not expect .agents/agents/agent-b.md")
	}
	if fileExists(t, filepath.Join(repoRoot, ".agents", "skills")) {
		t.Error("did not expect .agents/skills for an agent-only install")
	}
}

func TestInstallAgnosticAgentFilterCouplesSkills(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentC},
		[]map[string]interface{}{_skillX, _skillY},
	)
	// A shared script source: agent-driven installs must not place it.
	if err := os.MkdirAll(filepath.Join(catalogRoot, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogRoot, "scripts", "helper.py"), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Agents:      []string{"agent-c"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	got := map[string]bool{}
	for _, a := range assets {
		got[a.Type+"/"+a.ID] = true
	}
	// The agent and its declared skill; nothing else.
	for _, want := range []string{"agent/agent-c", "skill/skill-x"} {
		if !got[want] {
			t.Errorf("expected asset %q, got %v", want, got)
		}
	}
	for _, dont := range []string{"agent/agent-a", "skill/skill-y", "shared-script/helper.py"} {
		if got[dont] {
			t.Errorf("did not expect asset %q", dont)
		}
	}

	if !fileExists(t, filepath.Join(repoRoot, ".agents", "agents", "agent-c.md")) {
		t.Error("expected .agents/agents/agent-c.md")
	}
	if !fileExists(t, filepath.Join(repoRoot, ".agents", "skills", "skill-x", "SKILL.md")) {
		t.Error("expected .agents/skills/skill-x/SKILL.md")
	}
	if fileExists(t, filepath.Join(repoRoot, "helper.py")) {
		t.Error("did not expect shared script for an agent-driven install")
	}
}

func TestInstallAgnosticAgentFilterWithSkill(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentB},
		[]map[string]interface{}{_skillX, _skillY},
	)
	// A shared script source so we can assert scripts are still placed when a
	// skill is requested alongside the agent.
	if err := os.MkdirAll(filepath.Join(catalogRoot, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogRoot, "scripts", "helper.py"), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Agents:      []string{"agent-a"},
		Skills:      []string{"skill-x"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	got := map[string]bool{}
	for _, a := range assets {
		got[a.Type+"/"+a.ID] = true
	}
	for _, want := range []string{"agent/agent-a", "skill/skill-x", "shared-script/helper.py"} {
		if !got[want] {
			t.Errorf("expected asset %q, got %v", want, got)
		}
	}
	if got["agent/agent-b"] {
		t.Error("agent filter: did not expect agent-b")
	}
	if got["skill/skill-y"] {
		t.Error("skill filter: did not expect skill-y")
	}
}

func TestInstallAgnosticAgentFilterUnknown(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentB},
		[]map[string]interface{}{_skillX},
	)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Agents:      []string{"nope"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for unknown agent ID, got %d", len(assets))
	}
	if fileExists(t, filepath.Join(repoRoot, ".agents", "agents")) {
		t.Error("did not expect .agents/agents for unknown agent ID")
	}
}

func TestInstallAgnosticAgentFilterComposesWithDomain(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentB},
		[]map[string]interface{}{_skillX, _skillY},
	)

	// agent-b is domain-2; filtering on domain-1 must leave nothing.
	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Agents:      []string{"agent-b"},
		Domains:     []string{"domain-1"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets (agent-b not in domain-1), got %d", len(assets))
	}
}

func TestInstallAgnosticAgentFilterPreservesStale(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t,
		[]map[string]interface{}{_agentA, _agentB},
		[]map[string]interface{}{_skillX, _skillY},
	)

	// A previously installed asset that the filter excludes. Filtered runs
	// layer; they must not wipe.
	staleAgent := filepath.Join(repoRoot, ".agents", "agents", "agent-b.md")
	if err := os.MkdirAll(filepath.Dir(staleAgent), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staleAgent, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Agents:      []string{"agent-a"},
		DryRun:      false,
	}); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !fileExists(t, staleAgent) {
		t.Error("agent filter must not wipe previously installed agents")
	}
}

// ---------------------------------------------------------------------------
// Install — category fragment injection
// ---------------------------------------------------------------------------

func TestInstallAgnosticCategoryFragment(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")

	// Create catalog with one agent.
	if err := os.MkdirAll(catalogRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	agentsJSON, _ := json.Marshal([]map[string]interface{}{
		{"id": "agent-c", "displayName": "Agent C", "description": "C", "projectDomains": []string{}, "skills": []string{}},
	})
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), []byte("[]"), 0o644)

	// Create categories.json with a fragment.
	categoriesJSON, _ := json.Marshal([]map[string]interface{}{
		{"name": "cat-frag", "description": "Fragment", "fragment": "categories/cat-frag.md", "agents": []string{"agent-c"}},
	})
	_ = os.WriteFile(filepath.Join(catalogRoot, "categories.json"), categoriesJSON, 0o644)

	// Create fragment file.
	catDir := filepath.Join(catalogRoot, "categories")
	_ = os.MkdirAll(catDir, 0o755)
	_ = os.WriteFile(filepath.Join(catDir, "cat-frag.md"), []byte("# Fragment\n\nInjected text here.\n"), 0o644)
	_ = os.MkdirAll(repoRoot, 0o755)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		Categories:  []string{"cat-frag"},
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	agentIDs := make([]string, 0)
	for _, a := range assets {
		if a.Type == "agent" {
			agentIDs = append(agentIDs, a.ID)
		}
	}
	if len(agentIDs) != 1 || agentIDs[0] != "agent-c" {
		t.Errorf("expected [agent-c], got %v", agentIDs)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".agents", "agents", "agent-c.md"))
	if err != nil {
		t.Fatalf("read agent file: %v", err)
	}
	if !strings.Contains(string(content), "Injected text here") {
		t.Errorf("expected 'Injected text here' in content, got: %s", string(content))
	}
	_ = assets
}

// ---------------------------------------------------------------------------
// CopySharedScripts
// ---------------------------------------------------------------------------

func TestCopySharedScriptsInstallsPythonFiles(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")

	scriptsDir := filepath.Join(catalogRoot, "scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptsDir, "helper.py"), []byte("print('hello')"), 0o644)
	_ = os.WriteFile(filepath.Join(scriptsDir, "other.py"), []byte("print('world')"), 0o644)
	_ = os.WriteFile(filepath.Join(scriptsDir, "skip.txt"), []byte("not a script"), 0o644)
	_ = os.MkdirAll(repoRoot, 0o755)

	assets, err := CopySharedScripts(catalogRoot, repoRoot, false)
	if err != nil {
		t.Fatalf("CopySharedScripts: %v", err)
	}

	if len(assets) != 2 {
		t.Errorf("expected 2 assets, got %d", len(assets))
	}
	if !fileExists(t, filepath.Join(repoRoot, "helper.py")) {
		t.Error("expected helper.py to exist")
	}
	if !fileExists(t, filepath.Join(repoRoot, "other.py")) {
		t.Error("expected other.py to exist")
	}
	if fileExists(t, filepath.Join(repoRoot, "skip.txt")) {
		t.Error("expected skip.txt NOT to exist")
	}
}

func TestCopySharedScriptsNoScriptsDir(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")
	_ = os.MkdirAll(catalogRoot, 0o755)
	_ = os.MkdirAll(repoRoot, 0o755)

	assets, err := CopySharedScripts(catalogRoot, repoRoot, false)
	if err != nil {
		t.Fatalf("CopySharedScripts: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets, got %d", len(assets))
	}
}

func TestCopySharedScriptsDryRun(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")

	scriptsDir := filepath.Join(catalogRoot, "scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptsDir, "helper.py"), []byte("print('hello')"), 0o644)
	_ = os.MkdirAll(repoRoot, 0o755)

	assets, err := CopySharedScripts(catalogRoot, repoRoot, true)
	if err != nil {
		t.Fatalf("CopySharedScripts: %v", err)
	}

	if len(assets) != 1 {
		t.Errorf("expected 1 asset, got %d", len(assets))
	}
	if assets[0].Type != "shared-script" {
		t.Errorf("expected type shared-script, got %s", assets[0].Type)
	}
	if fileExists(t, filepath.Join(repoRoot, "helper.py")) {
		t.Error("expected helper.py NOT to exist in dry-run")
	}
}

func TestCopySharedScriptsNoGlobalScope(t *testing.T) {
	// Shared scripts install only when scope includes local.
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")
	fakeHome := filepath.Join(tmp, "home")

	agentsJSON, _ := json.Marshal([]map[string]interface{}{})
	skillsJSON, _ := json.Marshal([]map[string]interface{}{})
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), skillsJSON, 0o644)

	scriptsDir := filepath.Join(catalogRoot, "scripts")
	_ = os.MkdirAll(scriptsDir, 0o755)
	_ = os.WriteFile(filepath.Join(scriptsDir, "x.py"), []byte("# x"), 0o644)
	_ = os.MkdirAll(fakeHome, 0o755)
	_ = os.MkdirAll(repoRoot, 0o755)

	t.Setenv("HOME", fakeHome)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "global",
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	for _, a := range assets {
		if a.Type == "shared-script" {
			t.Errorf("expected no shared-script assets in global scope, got %v", a)
		}
	}
}

// ---------------------------------------------------------------------------
// Install — dry run preserves stale files
// ---------------------------------------------------------------------------

func TestInstallAgnosticDryRunNoWrite(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t, []map[string]interface{}{_agentA}, []map[string]interface{}{_skillX})

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      true,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	// Assets are reported but no files written.
	agentIDs := make([]string, 0)
	for _, a := range assets {
		if a.Type == "agent" {
			agentIDs = append(agentIDs, a.ID)
		}
	}
	if len(agentIDs) != 1 || agentIDs[0] != "agent-a" {
		t.Errorf("expected agent-a in assets, got %v", agentIDs)
	}

	agentFile := filepath.Join(repoRoot, ".agents", "agents", "agent-a.md")
	if fileExists(t, agentFile) {
		t.Errorf("expected agent file %s NOT to exist in dry-run", agentFile)
	}
}

// ---------------------------------------------------------------------------
// Install — missing catalog warns
// ---------------------------------------------------------------------------

func TestInstallAgnosticMissingCatalog(t *testing.T) {
	repoRoot := t.TempDir()

	assets, err := Install(InstallOptions{
		CatalogRoot: filepath.Join(repoRoot, "nonexistent"),
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: unexpected error: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for missing catalog, got %d", len(assets))
	}
}

// ---------------------------------------------------------------------------
// Install — stale file removal (unfiltered)
// ---------------------------------------------------------------------------

func TestInstallAgnosticRemovesStale(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t, []map[string]interface{}{_agentA}, []map[string]interface{}{_skillX})

	// Create stale files.
	staleAgent := filepath.Join(repoRoot, ".agents", "agents", "stale-agent.md")
	_ = os.MkdirAll(filepath.Dir(staleAgent), 0o755)
	_ = os.WriteFile(staleAgent, []byte("stale"), 0o644)

	staleSkill := filepath.Join(repoRoot, ".agents", "skills", "stale-skill", "SKILL.md")
	_ = os.MkdirAll(filepath.Dir(staleSkill), 0o755)
	_ = os.WriteFile(staleSkill, []byte("stale"), 0o644)

	_, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	if fileExists(t, staleAgent) {
		t.Error("expected stale agent file to be removed")
	}
	if fileExists(t, staleSkill) {
		t.Error("expected stale skill file to be removed")
	}
}

// ---------------------------------------------------------------------------
// Helper
// ---------------------------------------------------------------------------

func fileExists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}

// ---------------------------------------------------------------------------
// Trust Gate tests for IP-ASI-FIX-B
// ---------------------------------------------------------------------------

// dirSnapshot returns a sorted list of file paths under root (relative to root).
// Returns nil if root does not exist.
func dirSnapshot(t *testing.T, root string) []string {
	t.Helper()
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil
	}
	var files []string
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files = append(files, rel)
		return nil
	})
	if err != nil {
		t.Fatalf("dirSnapshot(%s): %v", root, err)
	}
	return files
}

// TestInstallAgnosticDryRunWithTargetsNoWrite verifies that --dry-run
// with --use-targets does NOT write any files to the destination.
func TestInstallAgnosticDryRunWithTargetsNoWrite(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")
	targetsDir := filepath.Join(tmp, "targets", "agnostic", "skills", "skill-x")

	// Create catalog with one skill.
	agentsJSON, _ := json.Marshal([]map[string]interface{}{})
	skillsJSON, _ := json.Marshal([]map[string]interface{}{
		{"id": "skill-x", "description": "X skill", "projectDomains": []string{}},
	})
	_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0o755)
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), skillsJSON, 0o644)
	_ = os.MkdirAll(repoRoot, 0o755)

	// Pre-rendered skill in targets dir.
	_ = os.MkdirAll(targetsDir, 0o755)
	_ = os.WriteFile(filepath.Join(targetsDir, "SKILL.md"), []byte("---\ntitle: skill-x\n---\n\n### Skill X body\n"), 0o644)

	// Snapshot destination BEFORE install.
	before := dirSnapshot(t, filepath.Join(repoRoot, ".agents"))

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      true,
		UseTargets:  true,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	// Snapshot destination AFTER install.
	after := dirSnapshot(t, filepath.Join(repoRoot, ".agents"))

	if len(before) != 0 {
		t.Errorf("expected empty dir before, got %v", before)
	}
	if len(after) != 0 {
		t.Errorf("expected empty dir after dry-run, got %v", after)
	}

	// Asset must still be recorded despite dry-run.
	var skillAssets []string
	for _, a := range assets {
		if a.Type == "skill" {
			skillAssets = append(skillAssets, a.ID)
		}
	}
	if len(skillAssets) != 1 || skillAssets[0] != "skill-x" {
		t.Errorf("expected skill-x asset recorded, got %v", skillAssets)
	}
}

// TestInstallAgnosticUseTargetsRecordsSkillAsset verifies that the use-targets
// install path records a skill-typed asset so uninstall removes the SKILL.md.
func TestInstallAgnosticUseTargetsRecordsSkillAsset(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")
	targetsDir := filepath.Join(tmp, "targets", "agnostic", "skills", "skill-x")

	// Create catalog with one skill.
	agentsJSON, _ := json.Marshal([]map[string]interface{}{})
	skillsJSON, _ := json.Marshal([]map[string]interface{}{
		{"id": "skill-x", "description": "X skill", "projectDomains": []string{}},
	})
	_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0o755)
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), skillsJSON, 0o644)
	_ = os.MkdirAll(repoRoot, 0o755)

	// Pre-rendered skill in targets dir.
	_ = os.MkdirAll(targetsDir, 0o755)
	_ = os.WriteFile(filepath.Join(targetsDir, "SKILL.md"), []byte("---\ntitle: skill-x\n---\n\n### Skill X body\n"), 0o644)

	assets, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      false,
		UseTargets:  true,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	// Verify a skill-typed asset is recorded.
	var skillAssets []string
	for _, a := range assets {
		if a.Type == "skill" {
			skillAssets = append(skillAssets, a.ID)
		}
	}
	if len(skillAssets) != 1 || skillAssets[0] != "skill-x" {
		t.Errorf("expected skill-x asset recorded, got %v", skillAssets)
	}

	// Verify the SKILL.md was actually written.
	skillFile := filepath.Join(repoRoot, ".agents", "skills", "skill-x", "SKILL.md")
	if !fileExists(t, skillFile) {
		t.Errorf("expected SKILL.md at %s to exist", skillFile)
	}
}

// ---------------------------------------------------------------------------
// Install — dry-run reports skill-resource assets
// ---------------------------------------------------------------------------

// A dry run must report the same asset set as a real run. `install --prune`
// reconciles the manifest against the assets the install reports, so a dry run
// that omits skill-resource entries makes --prune plan to delete every sidecar
// the real run would keep.
func TestInstallAgnosticDryRunReportsSkillResources(t *testing.T) {
	catalogRoot, repoRoot := makeTestCatalog(t, nil, []map[string]interface{}{_skillX})

	skillDir := filepath.Join(catalogRoot, "skills", "skill-x")
	if err := os.MkdirAll(filepath.Join(skillDir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: skill-x\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "scripts", "run.py"), []byte("print(1)\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	collect := func(dryRun bool) map[string]bool {
		t.Helper()
		assets, err := Install(InstallOptions{
			CatalogRoot: catalogRoot,
			RepoRoot:    repoRoot,
			Scope:       "local",
			DryRun:      dryRun,
		})
		if err != nil {
			t.Fatalf("Install(dryRun=%v): %v", dryRun, err)
		}
		got := make(map[string]bool)
		for _, a := range assets {
			if a.Type == "skill-resource" {
				got[a.ID+"|"+filepath.Base(a.Path)] = true
			}
		}
		return got
	}

	dry := collect(true)
	if len(dry) == 0 {
		t.Fatal("dry run reported no skill-resource assets; --prune would treat every sidecar as an orphan")
	}

	// Check disk before the real run, which legitimately writes the same file.
	if fileExists(t, filepath.Join(repoRoot, ".agents", "skills", "skill-x", "scripts", "run.py")) {
		t.Error("dry run wrote a skill resource to disk")
	}

	real := collect(false)
	if len(dry) != len(real) {
		t.Errorf("skill-resource asset count: dry-run=%d real=%d; want equal", len(dry), len(real))
	}
	for k := range real {
		if !dry[k] {
			t.Errorf("real run reported skill-resource %q but dry run did not", k)
		}
	}
}
