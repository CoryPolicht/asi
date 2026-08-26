package projectaudit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile creates path and its parents with the given content.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// newVault creates a minimal vault skeleton and returns its root.
func newVault(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Projects", "_Portfolio"), 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	return root
}

// projectPath is a convenience for building paths inside a project.
func projectPath(root, project string, parts ...string) string {
	all := append([]string{root, "Projects", project}, parts...)
	return filepath.Join(all...)
}

// findDev returns the first deviation with the given code.
func findDev(devs []Deviation, code string) (Deviation, bool) {
	for _, d := range devs {
		if d.Code == code {
			return d, true
		}
	}
	return Deviation{}, false
}

func hasDev(devs []Deviation, code string) bool {
	_, ok := findDev(devs, code)
	return ok
}

func TestAnalyzeProjectMissingDirectory(t *testing.T) {
	root := newVault(t)
	shape, devs := AnalyzeProject(root, "Nonexistent")

	if shape.Exists {
		t.Error("expected Exists false for a missing project directory")
	}
	if !hasDev(devs, CodeStructMainMissing) {
		t.Fatalf("expected %s, got %+v", CodeStructMainMissing, devs)
	}
}

func TestAnalyzeProjectFrontmatterDeviations(t *testing.T) {
	tests := []struct {
		name         string
		frontmatter  string
		wantCode     string
		wantAutoFix  bool
		wantValue    string
		wantNoFinding bool
	}{
		{
			name: "work-item status on a project note is auto-fixable",
			frontmatter: "type: project\nstatus: in-progress\npriority: High\ncategory: Work\n",
			wantCode:    CodeFMBadStatusProject,
			wantAutoFix: true,
			wantValue:   "active",
		},
		{
			name: "done maps to complete",
			frontmatter: "type: project\nstatus: done\npriority: High\ncategory: Work\n",
			wantCode:    CodeFMBadStatusProject,
			wantAutoFix: true,
			wantValue:   "complete",
		},
		{
			name: "unmappable status is reported but not auto-fixable",
			frontmatter: "type: project\nstatus: banana\npriority: High\ncategory: Work\n",
			wantCode:    CodeFMBadStatusProject,
			wantAutoFix: false,
		},
		{
			name: "ad-hoc category is reported and never auto-fixed",
			frontmatter: "type: project\nstatus: active\npriority: High\ncategory: Agent Tooling\n",
			wantCode:    CodeFMBadCategory,
			wantAutoFix: false,
		},
		{
			name: "missing required field is reported",
			frontmatter: "type: project\nstatus: active\ncategory: Work\n",
			wantCode:    CodeFMMissingField,
			wantAutoFix: false,
		},
		{
			name: "conformant frontmatter yields no frontmatter finding",
			frontmatter: "type: project\nstatus: active\npriority: High\ncategory: Work\n",
			wantCode:    CodeFMBadStatusProject,
			wantNoFinding: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newVault(t)
			writeFile(t, projectPath(root, "Demo", "Demo.md"), "---\n"+tc.frontmatter+"---\n\n# Demo\n")
			writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")

			_, devs := AnalyzeProject(root, "Demo")

			dev, found := findDev(devs, tc.wantCode)
			if tc.wantNoFinding {
				if found {
					t.Fatalf("expected no %s, got %+v", tc.wantCode, dev)
				}
				return
			}
			if !found {
				t.Fatalf("expected %s, got %+v", tc.wantCode, devs)
			}
			if dev.AutoFixable != tc.wantAutoFix {
				t.Errorf("AutoFixable = %v, want %v", dev.AutoFixable, tc.wantAutoFix)
			}
			if tc.wantValue != "" && dev.Value != tc.wantValue {
				t.Errorf("Value = %q, want %q", dev.Value, tc.wantValue)
			}
		})
	}
}

func TestAnalyzeProjectEpicNoteType(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"),
		"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")
	writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")
	// The real drift found in Repo-Intelligence-Toolchain: an epic README typed as a project.
	writeFile(t, projectPath(root, "Demo", "Epic-1-Thing", "README.md"),
		"---\ntype: project\nproject: Demo\nepic: Epic-1-Thing\n---\n")
	writeFile(t, projectPath(root, "Demo", "Epic-1-Thing", "IP-1.md"),
		"---\ntype: implementation-plan\nstatus: backlog\nepic: Epic-1-Thing\n---\n")

	shape, devs := AnalyzeProject(root, "Demo")

	dev, found := findDev(devs, CodeFMBadTypeEpic)
	if !found {
		t.Fatalf("expected %s, got %+v", CodeFMBadTypeEpic, devs)
	}
	if !dev.AutoFixable || dev.Value != "epic" || dev.Field != "type" {
		t.Errorf("expected auto-fixable type=epic, got %+v", dev)
	}
	if shape.Variant != "epic-folder" {
		t.Errorf("Variant = %q, want epic-folder", shape.Variant)
	}
}

func TestAnalyzeProjectEpicReadmeMissing(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"),
		"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")
	writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")
	writeFile(t, projectPath(root, "Demo", "Epic-2-Orphan", "IP-2.md"),
		"---\ntype: implementation-plan\nstatus: backlog\nepic: Epic-2-Orphan\n---\n")

	_, devs := AnalyzeProject(root, "Demo")

	dev, found := findDev(devs, CodeStructEpicReadmeMissing)
	if !found {
		t.Fatalf("expected %s, got %+v", CodeStructEpicReadmeMissing, devs)
	}
	if !dev.AutoFixable {
		t.Error("missing epic README should be auto-fixable as a stub")
	}
}

func TestAnalyzeProjectVariants(t *testing.T) {
	tests := []struct {
		name        string
		epicItems   bool
		flatItems   bool
		wantVariant string
		wantMixed   bool
	}{
		{name: "epic folders only", epicItems: true, wantVariant: "epic-folder"},
		{name: "flat IPs only", flatItems: true, wantVariant: "flat"},
		{name: "both populated is a deviation", epicItems: true, flatItems: true, wantVariant: "mixed", wantMixed: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newVault(t)
			writeFile(t, projectPath(root, "Demo", "Demo.md"),
				"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")
			writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")

			if tc.epicItems {
				writeFile(t, projectPath(root, "Demo", "Epic-1-A", "README.md"),
					"---\ntype: epic\nepic: Epic-1-A\n---\n")
				writeFile(t, projectPath(root, "Demo", "Epic-1-A", "IP-A.md"),
					"---\ntype: implementation-plan\nstatus: backlog\nepic: Epic-1-A\n---\n")
			}
			if tc.flatItems {
				writeFile(t, projectPath(root, "Demo", "IPs", "IP-B.md"),
					"---\ntype: implementation-plan\nstatus: backlog\n---\n")
			}

			shape, devs := AnalyzeProject(root, "Demo")

			if shape.Variant != tc.wantVariant {
				t.Errorf("Variant = %q, want %q", shape.Variant, tc.wantVariant)
			}
			if got := hasDev(devs, CodeStructVariantMixed); got != tc.wantMixed {
				t.Errorf("mixed-variant deviation = %v, want %v", got, tc.wantMixed)
			}
		})
	}
}

// An IP's epic: frontmatter is authoritative per contract §1a, so an IP living in a flat
// folder while naming a real epic must resolve, and one naming a bogus epic must not.
func TestEpicResolutionUsesFrontmatterNotLocation(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"),
		"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")
	writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")
	writeFile(t, projectPath(root, "Demo", "Epic-1-A", "README.md"),
		"---\ntype: epic\nepic: Epic-1-A\n---\n")
	writeFile(t, projectPath(root, "Demo", "Epic-1-A", "IP-good.md"),
		"---\ntype: implementation-plan\nstatus: backlog\nepic: Epic-1-A\n---\n")
	writeFile(t, projectPath(root, "Demo", "Epic-1-A", "IP-bad.md"),
		"---\ntype: implementation-plan\nstatus: backlog\nepic: Epic-9-Ghost\n---\n")

	_, devs := AnalyzeProject(root, "Demo")

	dev, found := findDev(devs, CodeFMEpicUnresolved)
	if !found {
		t.Fatalf("expected %s for the ghost epic, got %+v", CodeFMEpicUnresolved, devs)
	}
	if !strings.Contains(dev.File, "IP-bad") {
		t.Errorf("expected the finding on IP-bad, got %s", dev.File)
	}
	for _, d := range devs {
		if d.Code == CodeFMEpicUnresolved && strings.Contains(d.File, "IP-good") {
			t.Error("IP-good resolves to a real epic and must not be flagged")
		}
	}
}

// Epic identity is spelled inconsistently across the real vault: a folder may be
// Epic-22-Vault-Tooling-Hardening while every note says epic: Epic-22, and Epic-1-IPs
// declares epic: Epic-1-Shared-Repo-Workflow. Strict folder-name matching produced 38
// false FM-EPIC-UNRESOLVED findings across three real projects.
func TestEpicResolutionAcceptsRealWorldAliases(t *testing.T) {
	tests := []struct {
		name        string
		folder      string
		declared    string
		itemEpic    string
		wantFinding bool
	}{
		{name: "ordinal shorthand against a long folder", folder: "Epic-22-Vault-Tooling-Hardening", declared: "Epic-22", itemEpic: "Epic-22"},
		{name: "declared name differs from folder", folder: "Epic-1-IPs", declared: "Epic-1-Shared-Repo-Workflow", itemEpic: "Epic-1-Shared-Repo-Workflow"},
		{name: "item uses the folder name", folder: "Epic-14-Recon", declared: "Epic-14-Recon", itemEpic: "Epic-14-Recon"},
		{name: "item uses the ordinal, note uses the long form", folder: "Epic-7-Thing", declared: "Epic-7-Thing", itemEpic: "Epic-7"},
		{name: "genuinely unknown epic is still flagged", folder: "Epic-3-Real", declared: "Epic-3-Real", itemEpic: "Epic-99-Ghost", wantFinding: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newVault(t)
			writeFile(t, projectPath(root, "Demo", "Demo.md"),
				"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")
			writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")
			writeFile(t, projectPath(root, "Demo", tc.folder, "README.md"),
				"---\ntype: epic\nepic: "+tc.declared+"\n---\n")
			writeFile(t, projectPath(root, "Demo", tc.folder, "IP-1.md"),
				"---\ntype: implementation-plan\nstatus: backlog\nepic: "+tc.itemEpic+"\n---\n")

			_, devs := AnalyzeProject(root, "Demo")

			if got := hasDev(devs, CodeFMEpicUnresolved); got != tc.wantFinding {
				t.Errorf("unresolved-epic finding = %v, want %v (devs: %+v)", got, tc.wantFinding, devs)
			}
		})
	}
}

func TestExtractDeliverables(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "backticked repo paths are captured and deduped",
			body: "Add `internal/foo/bar.go` and `internal/foo/bar.go` plus `cmd/asi/main.go`.",
			want: []string{"cmd/asi/main.go", "internal/foo/bar.go"},
		},
		{
			name: "bare words and single segments are ignored",
			body: "Update `README` and `something` in the `internal` package.",
			want: nil,
		},
		{
			name: "prose paths without backticks are not guessed at",
			body: "Add internal/foo/bar.go somewhere.",
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := extractDeliverables(tc.body)
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Errorf("index %d: got %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestSortDeviationsIsDeterministic(t *testing.T) {
	devs := []Deviation{
		{Code: "Z", Severity: SeverityLow, File: "b"},
		{Code: "A", Severity: SeverityHigh, File: "c"},
		{Code: "B", Severity: SeverityMed, File: "a"},
		{Code: "A", Severity: SeverityHigh, File: "a"},
	}
	SortDeviations(devs)

	want := []string{"a", "c", "a", "b"}
	for i, w := range want {
		if devs[i].File != w {
			t.Errorf("index %d: got file %q, want %q (order: %+v)", i, devs[i].File, w, devs)
		}
	}
	if devs[0].Severity != SeverityHigh || devs[3].Severity != SeverityLow {
		t.Error("expected HIGH first and LOW last")
	}
}

func TestFallbackMainFileByType(t *testing.T) {
	root := newVault(t)
	// No Demo.md — contract §1 says fall back to the first root note typed project.
	writeFile(t, projectPath(root, "Demo", "Overview.md"),
		"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")

	shape, devs := AnalyzeProject(root, "Demo")

	if hasDev(devs, CodeStructMainMissing) {
		t.Errorf("fallback main file should satisfy the main-file rule, got %+v", devs)
	}
	if !strings.HasSuffix(shape.MainFile, "Overview.md") {
		t.Errorf("MainFile = %q, want the fallback note", shape.MainFile)
	}
}
