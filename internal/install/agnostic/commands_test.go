package agnostic

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// CommandDestinations
// ---------------------------------------------------------------------------

func TestCommandDestinationsLocal(t *testing.T) {
	repoRoot := t.TempDir()
	dests := CommandDestinations("local", repoRoot)
	if len(dests) != 1 {
		t.Fatalf("expected 1 dest, got %d", len(dests))
	}
	if dests[0] != filepath.Join(repoRoot, ".claude", "commands") {
		t.Errorf("dest = %q, want %q", dests[0], filepath.Join(repoRoot, ".claude", "commands"))
	}
}

func TestCommandDestinationsGlobal(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)
	repoRoot := t.TempDir()
	dests := CommandDestinations("global", repoRoot)
	if len(dests) != 1 {
		t.Fatalf("expected 1 dest, got %d", len(dests))
	}
	if dests[0] != filepath.Join(fakeHome, ".claude", "commands") {
		t.Errorf("dest = %q, want %q", dests[0], filepath.Join(fakeHome, ".claude", "commands"))
	}
}

func TestCommandDestinationsBoth(t *testing.T) {
	fakeHome := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", fakeHome)
	repoRoot := t.TempDir()
	dests := CommandDestinations("both", repoRoot)
	if len(dests) != 2 {
		t.Fatalf("expected 2 dest, got %d", len(dests))
	}
}

// ---------------------------------------------------------------------------
// InstallSlashCommands
// ---------------------------------------------------------------------------

func makeTestCommands(t *testing.T, catalogRoot string, commands map[string]string) {
	t.Helper()
	commandsDir := filepath.Join(catalogRoot, "commands")
	_ = os.MkdirAll(commandsDir, 0o755)
	for id, body := range commands {
		_ = os.WriteFile(filepath.Join(commandsDir, id+".md"), []byte(body), 0o644)
	}
}

func TestInstallSlashCommandsCopiesFile(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	body := "---\ndescription: Test command\n---\n\n# Test\n\nBody.\n"
	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": body})

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if assets[0].Type != "slash-command" || assets[0].ID != "my-cmd" {
		t.Errorf("unexpected asset: %+v", assets[0])
	}

	dst := filepath.Join(repoRoot, ".claude", "commands", "my-cmd.md")
	content, err := os.ReadFile(dst)
	if err != nil {
		t.Fatalf("read command file: %v", err)
	}
	if string(content) != body {
		t.Errorf("content = %q, want %q", string(content), body)
	}
}

func TestInstallSlashCommandsMultipleIDs(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	makeTestCommands(t, catalogRoot, map[string]string{
		"alpha": "alpha body",
		"beta":  "beta body",
		"gamma": "gamma body",
	})

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"alpha", "beta"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	ids := make(map[string]bool)
	for _, a := range assets {
		ids[a.ID] = true
	}
	if !ids["alpha"] || !ids["beta"] {
		t.Errorf("expected alpha and beta, got %v", ids)
	}
	if fileExists(t, filepath.Join(repoRoot, ".claude", "commands", "gamma.md")) {
		t.Error("expected gamma NOT to be installed")
	}
}

func TestInstallSlashCommandsEmptyIDList(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()
	_ = os.MkdirAll(filepath.Join(catalogRoot, "commands"), 0o755)
	_ = os.MkdirAll(repoRoot, 0o755)

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets, got %d", len(assets))
	}
	if _, err := os.Stat(filepath.Join(repoRoot, ".claude", "commands")); err == nil {
		t.Error("expected commands dir NOT to be created for empty ID list")
	}
}

func TestInstallSlashCommandsDryRun(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": "body"})

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, true)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	if len(assets) != 1 {
		t.Fatalf("expected 1 asset, got %d", len(assets))
	}
	if fileExists(t, filepath.Join(repoRoot, ".claude", "commands", "my-cmd.md")) {
		t.Error("expected command file NOT to exist in dry-run")
	}
}

func TestInstallSlashCommandsBothScope(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()
	fakeHome := filepath.Join(tmp, "home")
	_ = os.MkdirAll(filepath.Join(catalogRoot, "commands"), 0o755)
	_ = os.MkdirAll(fakeHome, 0o755)
	t.Setenv("HOME", fakeHome)

	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": "body"})

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "both", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	if len(assets) != 2 {
		t.Fatalf("expected 2 assets (local + global), got %d", len(assets))
	}

	if !fileExists(t, filepath.Join(repoRoot, ".claude", "commands", "my-cmd.md")) {
		t.Error("expected local command file to exist")
	}
	if !fileExists(t, filepath.Join(fakeHome, ".claude", "commands", "my-cmd.md")) {
		t.Error("expected global command file to exist")
	}
}

func TestInstallSlashCommandsMissingCatalogFileWarns(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	// Only create "alpha", not "ghost".
	makeTestCommands(t, catalogRoot, map[string]string{"alpha": "x"})

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"alpha", "ghost"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	// Only the existing one should be installed.
	ids := make([]string, 0)
	for _, a := range assets {
		ids = append(ids, a.ID)
	}
	if len(ids) != 1 || ids[0] != "alpha" {
		t.Errorf("expected [alpha], got %v", ids)
	}
}

func TestInstallSlashCommandsNoCatalogDir(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	_ = os.MkdirAll(catalogRoot, 0o755)
	repoRoot := t.TempDir()
	_ = os.MkdirAll(repoRoot, 0o755)

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"any"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("expected 0 assets for missing commands dir, got %d", len(assets))
	}
}

func TestInstallSlashCommandsReinstall(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	body1 := "first body"
	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": body1})

	_, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands first install: %v", err)
	}

	// Edit the catalog source.
	body2 := "second body"
	_ = os.WriteFile(filepath.Join(catalogRoot, "commands", "my-cmd.md"), []byte(body2), 0o644)

	_, err = InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands second install: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".claude", "commands", "my-cmd.md"))
	if err != nil {
		t.Fatalf("read command file: %v", err)
	}
	if string(content) != body2 {
		t.Errorf("content = %q, want %q", string(content), body2)
	}
}

func TestInstallSlashCommandsTargetIsClaude(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": "body"})

	assets, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	for _, a := range assets {
		if a.Target != "claude" {
			t.Errorf("expected target 'claude', got %q", a.Target)
		}
	}
}

func TestInstallSlashCommandsVerbatimBody(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	// Use a body with special characters to verify verbatim copy.
	body := "---\ndescription: Test command\n---\n\n# Test\n\nBody.\n"
	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": body})

	_, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".claude", "commands", "my-cmd.md"))
	if err != nil {
		t.Fatalf("read command file: %v", err)
	}
	if string(content) != body {
		t.Errorf("content differs from source:\ngot:  %q\nwant: %q", string(content), body)
	}
}

func TestInstallSlashCommandsIdempotentReinstall(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := t.TempDir()

	body := "first body"
	makeTestCommands(t, catalogRoot, map[string]string{"my-cmd": body})

	// First install.
	_, err := InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands first: %v", err)
	}

	// Edit the catalog source.
	updatedBody := "second body"
	_ = os.WriteFile(filepath.Join(catalogRoot, "commands", "my-cmd.md"), []byte(updatedBody), 0o644)

	// Second install.
	_, err = InstallSlashCommands(catalogRoot, repoRoot, "local", []string{"my-cmd"}, false)
	if err != nil {
		t.Fatalf("InstallSlashCommands second: %v", err)
	}

	content, err := os.ReadFile(filepath.Join(repoRoot, ".claude", "commands", "my-cmd.md"))
	if err != nil {
		t.Fatalf("read command file: %v", err)
	}
	if string(content) != updatedBody {
		t.Errorf("content = %q, want %q", string(content), updatedBody)
	}
}

// TestInstallAgnosticUsesCatalogAgentBody verifies that install_agnostic
// writes catalog body content, not stub boilerplate, when master bodies exist.
func TestInstallAgnosticUsesCatalogBody(t *testing.T) {
	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	repoRoot := filepath.Join(tmp, "repo")

	agent := map[string]interface{}{
		"id":             "architecture-reviewer",
		"displayName":    "Architecture Reviewer",
		"description":    "Architecture and design review specialist",
		"projectDomains": []string{"AI-Dev-Platform", "Admin-Dashboard"},
		"skills":         []string{"hexagonal-architecture", "adr-compliance"},
	}
	skill := map[string]interface{}{
		"id":             "hexagonal-architecture",
		"description":    "Apply strict ports-and-adapters boundaries",
		"projectDomains": []string{"AI-Dev-Platform", "Structured-Logging"},
	}

	agentsJSON, _ := json.Marshal([]map[string]interface{}{agent})
	skillsJSON, _ := json.Marshal([]map[string]interface{}{skill})
	_ = os.MkdirAll(filepath.Join(catalogRoot, "agents"), 0o755)
	_ = os.MkdirAll(filepath.Join(catalogRoot, "skills", "hexagonal-architecture"), 0o755)
	_ = os.MkdirAll(repoRoot, 0o755)
	_ = os.WriteFile(filepath.Join(catalogRoot, "agents.json"), agentsJSON, 0o644)
	_ = os.WriteFile(filepath.Join(catalogRoot, "skills.json"), skillsJSON, 0o644)

	// Master agent body.
	_ = os.WriteFile(
		filepath.Join(catalogRoot, "agents", "architecture-reviewer.md"),
		[]byte("---\nname: architecture-reviewer\n---\nMaster agent prose.\n"),
		0o644,
	)
	// Master skill body.
	_ = os.WriteFile(
		filepath.Join(catalogRoot, "skills", "hexagonal-architecture", "SKILL.md"),
		[]byte("---\nname: hexagonal-architecture\n---\nMaster skill prose.\n"),
		0o644,
	)

	_, err := Install(InstallOptions{
		CatalogRoot: catalogRoot,
		RepoRoot:    repoRoot,
		Scope:       "local",
		DryRun:      false,
	})
	if err != nil {
		t.Fatalf("Install: %v", err)
	}

	agentFile := filepath.Join(repoRoot, ".agents", "agents", "architecture-reviewer.md")
	agentContent, err := os.ReadFile(agentFile)
	if err != nil {
		t.Fatalf("read agent file: %v", err)
	}
	if !strings.Contains(string(agentContent), "Master agent prose.") {
		t.Errorf("expected 'Master agent prose.' in agent content, got: %s", string(agentContent))
	}
	if strings.Contains(string(agentContent), "## Operating Pattern") {
		t.Error("expected stub boilerplate '## Operating Pattern' NOT to appear when master body exists")
	}

	skillFile := filepath.Join(repoRoot, ".agents", "skills", "hexagonal-architecture", "SKILL.md")
	skillContent, err := os.ReadFile(skillFile)
	if err != nil {
		t.Fatalf("read skill file: %v", err)
	}
	if !strings.Contains(string(skillContent), "Master skill prose.") {
		t.Errorf("expected 'Master skill prose.' in skill content, got: %s", string(skillContent))
	}
	if strings.Contains(string(skillContent), "## Workflow") {
		t.Error("expected stub boilerplate '## Workflow' NOT to appear when master body exists")
	}
}
