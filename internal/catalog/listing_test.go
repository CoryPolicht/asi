package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// _writeJSONFixture writes a JSON file to dir/name using encoding/json.
func _writeJSONFixture(t *testing.T, dir, name string, data interface{}) {
	t.Helper()
	b, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func TestBuildListing_loadsAllThree(t *testing.T) {
	dir := t.TempDir()
	_writeJSONFixture(t, dir, "categories.json", []map[string]interface{}{
		{"name": "codebase", "description": "Inject codebase context.", "fragment": "x.md"},
	})
	_writeJSONFixture(t, dir, "agents.json", []map[string]interface{}{
		{"id": "python-pro", "projectDomains": []interface{}{"AI"}, "skills": []interface{}{"init"}},
	})
	_writeJSONFixture(t, dir, "skills.json", []map[string]interface{}{
		{"id": "review", "description": "Review PRs.", "projectDomains": []interface{}{"AI"}},
	})
	listing, err := BuildListing(dir)
	if err != nil {
		t.Fatalf("BuildListing: %v", err)
	}
	if len(listing.Categories) != 1 {
		t.Errorf("categories len = %d, want 1", len(listing.Categories))
	}
	if len(listing.Agents) != 1 {
		t.Errorf("agents len = %d, want 1", len(listing.Agents))
	}
	if len(listing.Skills) != 1 {
		t.Errorf("skills len = %d, want 1", len(listing.Skills))
	}
}

func TestBuildListing_missingCategoriesReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	_writeJSONFixture(t, dir, "agents.json", []map[string]interface{}{{"id": "a"}})
	_writeJSONFixture(t, dir, "skills.json", []map[string]interface{}{})
	listing, err := BuildListing(dir)
	if err != nil {
		t.Fatalf("BuildListing: %v", err)
	}
	if len(listing.Categories) != 0 {
		t.Errorf("categories len = %d, want 0", len(listing.Categories))
	}
	if len(listing.Agents) != 1 {
		t.Errorf("agents len = %d, want 1", len(listing.Agents))
	}
}

func TestBuildListing_missingAgentsReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	_writeJSONFixture(t, dir, "categories.json", []map[string]interface{}{{"name": "x", "description": "d"}})
	_writeJSONFixture(t, dir, "skills.json", []map[string]interface{}{})
	listing, err := BuildListing(dir)
	if err != nil {
		t.Fatalf("BuildListing: %v", err)
	}
	if len(listing.Agents) != 0 {
		t.Errorf("agents len = %d, want 0", len(listing.Agents))
	}
	if len(listing.Categories) != 1 {
		t.Errorf("categories len = %d, want 1", len(listing.Categories))
	}
}

func TestBuildListing_corruptJSONReturnsDefault(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "categories.json"), []byte("{not valid"), 0o644); err != nil {
		t.Fatal(err)
	}
	_writeJSONFixture(t, dir, "agents.json", []map[string]interface{}{{"id": "a"}})
	_writeJSONFixture(t, dir, "skills.json", []map[string]interface{}{})
	listing, err := BuildListing(dir)
	if err != nil {
		t.Fatalf("BuildListing: %v", err)
	}
	if len(listing.Categories) != 0 {
		t.Errorf("categories len = %d, want 0", len(listing.Categories))
	}
	if len(listing.Agents) != 1 {
		t.Errorf("agents len = %d, want 1", len(listing.Agents))
	}
}

func TestBuildListing_surfacesCommands(t *testing.T) {
	dir := t.TempDir()
	_writeJSONFixture(t, dir, "agents.json", []map[string]interface{}{})
	_writeJSONFixture(t, dir, "skills.json", []map[string]interface{}{})
	cmdDir := filepath.Join(dir, "commands")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cmdDir, "alpha.md"), []byte("body"), 0o644)
	_ = os.WriteFile(filepath.Join(cmdDir, "beta.md"), []byte("body"), 0o644)
	listing, err := BuildListing(dir)
	if err != nil {
		t.Fatalf("BuildListing: %v", err)
	}
	ids := make([]string, len(listing.Commands))
	for i, c := range listing.Commands {
		ids[i] = c.ID
	}
	if len(ids) != 2 {
		t.Fatalf("commands len = %d, want 2", len(ids))
	}
	if ids[0] != "alpha" || ids[1] != "beta" {
		t.Errorf("ids = %v, want [alpha, beta]", ids)
	}
}

func TestBuildListingNoCommandsDirReturnsEmpty(t *testing.T) {
	dir := t.TempDir()
	_writeJSONFixture(t, dir, "agents.json", []map[string]interface{}{})
	_writeJSONFixture(t, dir, "skills.json", []map[string]interface{}{})
	listing, err := BuildListing(dir)
	if err != nil {
		t.Fatalf("BuildListing: %v", err)
	}
	if len(listing.Commands) != 0 {
		t.Errorf("commands len = %d, want 0", len(listing.Commands))
	}
}

func TestRenderListingPlain_includesSectionHeaders(t *testing.T) {
	listing := Listing{
		Categories: []CategorySummary{{Name: "codebase", Description: "Codebase context."}},
		Agents:     []AgentSummary{{ID: "python-pro", ProjectDomains: []string{"AI"}, Skills: []string{"init"}}},
		Skills:     []SkillSummary{{ID: "review", Description: "Review PRs.", ProjectDomains: []string{}}},
	}
	out := RenderListingPlain(listing)
	for _, want := range []string{"=== Categories ===", "=== Agents ===", "=== Skills ===", "codebase", "python-pro", "review"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q", want)
		}
	}
}

func TestRenderListingPlain_emptyCategories(t *testing.T) {
	listing := Listing{
		Categories: []CategorySummary{},
		Agents:     []AgentSummary{{ID: "a", ProjectDomains: []string{}, Skills: []string{}}},
		Skills:     []SkillSummary{},
	}
	out := RenderListingPlain(listing)
	if !strings.Contains(out, "=== Categories ===") {
		t.Error("missing Categories header")
	}
	if !strings.Contains(out, "(none defined)") {
		t.Error("missing (none defined) for empty categories")
	}
	if !strings.Contains(out, "  a") {
		t.Error("missing agent entry")
	}
}

func TestRenderListingPlain_withColorEmitsANSI(t *testing.T) {
	listing := Listing{
		Categories: []CategorySummary{},
		Agents:     []AgentSummary{},
		Skills:     []SkillSummary{},
	}
	outColor := renderListing(listing, true)
	outPlain := RenderListingPlainPlain(listing)
	if !strings.Contains(outColor, "\033[1m") {
		t.Error("color output missing ANSI bold")
	}
	if !strings.Contains(outColor, "\033[0m") {
		t.Error("color output missing ANSI reset")
	}
	if strings.Contains(outPlain, "\033[1m") {
		t.Error("plain output should not have ANSI codes")
	}
}

func TestRenderListingPlain_includesSlashCommands(t *testing.T) {
	listing := Listing{
		Categories: []CategorySummary{},
		Agents:     []AgentSummary{},
		Skills:     []SkillSummary{},
		Commands:   []CommandSummary{{ID: "obsidian-daily-note", Path: "/x.md"}},
	}
	out := RenderListingPlain(listing)
	if !strings.Contains(out, "=== Slash Commands ===") {
		t.Error("missing Slash Commands header")
	}
	if !strings.Contains(out, "/obsidian-daily-note") {
		t.Error("missing slash command entry")
	}
}

func TestRenderListingPlain_emptySlashCommands(t *testing.T) {
	listing := Listing{
		Categories: []CategorySummary{},
		Agents:     []AgentSummary{},
		Skills:     []SkillSummary{},
		Commands:   []CommandSummary{},
	}
	out := RenderListingPlain(listing)
	if !strings.Contains(out, "=== Slash Commands ===") {
		t.Error("missing Slash Commands header")
	}
	if !strings.Contains(out, "(none defined)") {
		t.Error("missing (none defined) for empty commands")
	}
}

func TestRenderListingPlain_skillWithDomains(t *testing.T) {
	listing := Listing{
		Categories: []CategorySummary{},
		Agents:     []AgentSummary{},
		Skills: []SkillSummary{
			{ID: "x-skill", Description: "desc", ProjectDomains: []string{"AI", "Dash"}},
		},
	}
	out := RenderListingPlain(listing)
	if !strings.Contains(out, "domains: AI, Dash") {
		t.Error("missing domains line for skill")
	}
}
