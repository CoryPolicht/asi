package projectaudit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// outcomeFor returns the outcome for the first deviation with the given code.
func outcomeFor(res *ApplyResult, code string) (ApplyOutcome, bool) {
	for _, o := range res.Outcomes {
		if o.Code == code {
			return o, true
		}
	}
	return ApplyOutcome{}, false
}

// The safety gates are the whole point of apply — each refusal below protects a rule the
// engine must never be talked out of by a hand-edited plan file.
func TestApplyRefusesUnsafeFindings(t *testing.T) {
	tests := []struct {
		name       string
		dev        Deviation
		wantDetail string
	}{
		{
			name: "code outside the auto-fixable allowlist",
			dev: Deviation{
				Code: CodeRepoDeliverableMissing, File: "Projects/Demo/Demo.md",
				AutoFixable: true, Field: "status", Value: "active",
			},
			wantDetail: "not auto-fixable",
		},
		{
			name: "allowlisted code the scan did not mark auto-fixable",
			dev: Deviation{
				Code: CodeFMBadStatusProject, File: "Projects/Demo/Demo.md",
				AutoFixable: false, Field: "status", Value: "active",
			},
			wantDetail: "not auto-fixable",
		},
		{
			name: "status done is HUMAN ONLY",
			dev: Deviation{
				Code: CodeFMBadStatusProject, File: "Projects/Demo/Demo.md",
				AutoFixable: true, Field: "status", Value: "done",
			},
			wantDetail: "HUMAN ONLY",
		},
		{
			name: "status superseded is HUMAN ONLY",
			dev: Deviation{
				Code: CodeFMBadStatusProject, File: "Projects/Demo/Demo.md",
				AutoFixable: true, Field: "status", Value: "superseded",
			},
			wantDetail: "HUMAN ONLY",
		},
		{
			name: "path in another project",
			dev: Deviation{
				Code: CodeFMBadStatusProject, File: "Projects/Other/Other.md",
				AutoFixable: true, Field: "status", Value: "active",
			},
			wantDetail: "outside Projects/Demo/",
		},
		{
			name: "path traversal out of the vault",
			dev: Deviation{
				Code: CodeFMBadStatusProject, File: "Projects/Demo/../../etc/passwd",
				AutoFixable: true, Field: "status", Value: "active",
			},
			wantDetail: "escapes the vault",
		},
		{
			name: "repo mapping aimed at an arbitrary file",
			dev: Deviation{
				Code: CodeRepoUnmapped, File: "Projects/Demo/Demo.md",
				AutoFixable: true, Field: "Demo", Value: "demo-repo",
			},
			wantDetail: "must target",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newVault(t)
			writeFile(t, projectPath(root, "Demo", "Demo.md"),
				"---\ntype: project\nstatus: in-progress\n---\n# Demo\n")
			before, _ := os.ReadFile(projectPath(root, "Demo", "Demo.md"))

			res, err := Apply(&ApplyArgs{VaultRoot: root},
				&ApplyPlan{Project: "Demo", Deviations: []Deviation{tc.dev}})
			if err != nil {
				t.Fatalf("Apply returned error: %v", err)
			}

			o, ok := outcomeFor(res, tc.dev.Code)
			if !ok {
				t.Fatalf("no outcome recorded")
			}
			if o.Status != "refused" {
				t.Fatalf("Status = %q, want refused (detail: %s)", o.Status, o.Detail)
			}
			if !strings.Contains(o.Detail, tc.wantDetail) {
				t.Errorf("Detail = %q, want it to mention %q", o.Detail, tc.wantDetail)
			}

			after, _ := os.ReadFile(projectPath(root, "Demo", "Demo.md"))
			if string(before) != string(after) {
				t.Error("a refused finding must not modify the file")
			}
		})
	}
}

func TestApplySetsFrontmatterField(t *testing.T) {
	root := newVault(t)
	path := projectPath(root, "Demo", "Demo.md")
	writeFile(t, path, "---\ntype: project\nstatus: in-progress\npriority: High\n---\n\n# Demo\n\nBody stays.\n")

	res, err := Apply(&ApplyArgs{VaultRoot: root}, &ApplyPlan{
		Project: "Demo",
		Deviations: []Deviation{{
			Code: CodeFMBadStatusProject, File: "Projects/Demo/Demo.md",
			AutoFixable: true, Field: "status", Value: "active",
		}},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if o, _ := outcomeFor(res, CodeFMBadStatusProject); o.Status != "applied" {
		t.Fatalf("Status = %q (%s), want applied", o.Status, o.Detail)
	}

	got, _ := os.ReadFile(path)
	text := string(got)
	if !strings.Contains(text, "status: active") {
		t.Errorf("status not updated:\n%s", text)
	}
	if strings.Contains(text, "in-progress") {
		t.Errorf("old status still present:\n%s", text)
	}
	for _, keep := range []string{"type: project", "priority: High", "Body stays."} {
		if !strings.Contains(text, keep) {
			t.Errorf("expected %q preserved:\n%s", keep, text)
		}
	}
}

func TestApplyInsertsMissingFieldAndIsIdempotent(t *testing.T) {
	root := newVault(t)
	path := projectPath(root, "Demo", "Epic-1-A", "README.md")
	writeFile(t, path, "---\nproject: Demo\nepic: Epic-1-A\n---\n\n# Epic\n")

	dev := Deviation{
		Code: CodeFMBadTypeEpic, File: "Projects/Demo/Epic-1-A/README.md",
		AutoFixable: true, Field: "type", Value: "epic",
	}
	plan := &ApplyPlan{Project: "Demo", Deviations: []Deviation{dev}}

	res, err := Apply(&ApplyArgs{VaultRoot: root}, plan)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if o, _ := outcomeFor(res, CodeFMBadTypeEpic); o.Status != "applied" {
		t.Fatalf("first run Status = %q (%s), want applied", o.Status, o.Detail)
	}
	if text, _ := os.ReadFile(path); !strings.Contains(string(text), "type: epic") {
		t.Fatalf("type not inserted:\n%s", text)
	}

	// Re-applying the same plan must be a no-op, not a duplicate key.
	res2, err := Apply(&ApplyArgs{VaultRoot: root}, plan)
	if err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	if o, _ := outcomeFor(res2, CodeFMBadTypeEpic); o.Status != "skipped" {
		t.Errorf("second run Status = %q (%s), want skipped", o.Status, o.Detail)
	}
	text, _ := os.ReadFile(path)
	if n := strings.Count(string(text), "type:"); n != 1 {
		t.Errorf("expected exactly one type key, found %d:\n%s", n, text)
	}
}

func TestApplyDryRunWritesNothing(t *testing.T) {
	root := newVault(t)
	path := projectPath(root, "Demo", "Demo.md")
	original := "---\ntype: project\nstatus: in-progress\n---\n"
	writeFile(t, path, original)

	res, err := Apply(&ApplyArgs{VaultRoot: root, DryRun: true}, &ApplyPlan{
		Project: "Demo",
		Deviations: []Deviation{{
			Code: CodeFMBadStatusProject, File: "Projects/Demo/Demo.md",
			AutoFixable: true, Field: "status", Value: "active",
		}},
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	o, _ := outcomeFor(res, CodeFMBadStatusProject)
	if o.Status != "applied" || !strings.Contains(o.Detail, "dry-run") {
		t.Errorf("expected a dry-run detail, got %q / %q", o.Status, o.Detail)
	}
	if got, _ := os.ReadFile(path); string(got) != original {
		t.Errorf("dry run modified the file:\n%s", got)
	}
}

func TestApplyCreatesStubsWithoutOverwriting(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"), "---\ntype: project\n---\n")
	trackerDir := projectPath(root, "Demo", "Trackers")

	dev := Deviation{
		Code: CodeStructTrackerMissing, File: "Projects/Demo/Trackers", AutoFixable: true,
	}
	res, err := Apply(&ApplyArgs{VaultRoot: root}, &ApplyPlan{Project: "Demo", Deviations: []Deviation{dev}})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if o, _ := outcomeFor(res, CodeStructTrackerMissing); o.Status != "applied" {
		t.Fatalf("Status = %q (%s), want applied", o.Status, o.Detail)
	}
	stub, err := os.ReadFile(filepath.Join(trackerDir, "README.md"))
	if err != nil {
		t.Fatalf("stub not created: %v", err)
	}
	if !strings.Contains(string(stub), "type: tracker") {
		t.Errorf("stub missing tracker type:\n%s", stub)
	}

	// A second run must not clobber a tracker the user has since written.
	writeFile(t, filepath.Join(trackerDir, "README.md"), "---\ntype: tracker\n---\nreal content\n")
	if _, err := Apply(&ApplyArgs{VaultRoot: root}, &ApplyPlan{Project: "Demo", Deviations: []Deviation{dev}}); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	again, _ := os.ReadFile(filepath.Join(trackerDir, "README.md"))
	if !strings.Contains(string(again), "real content") {
		t.Error("stub creation overwrote existing content")
	}
}

func TestAppendRepoMappingSortsAndDeduplicates(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"), "---\ntype: project\n---\n")
	mapPath := filepath.Join(root, filepath.FromSlash(RepoMapRelPath))
	writeFile(t, mapPath, "# comment\nAlpha: alpha\nZulu: zulu\n")

	dev := Deviation{
		Code: CodeRepoUnmapped, File: RepoMapRelPath,
		AutoFixable: true, Field: "Demo", Value: "demo-repo",
	}
	plan := &ApplyPlan{Project: "Demo", Deviations: []Deviation{dev}}

	if _, err := Apply(&ApplyArgs{VaultRoot: root}, plan); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	text, _ := os.ReadFile(mapPath)
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	want := []string{"# comment", "Alpha: alpha", "Demo: demo-repo", "Zulu: zulu"}
	if len(lines) != len(want) {
		t.Fatalf("got %d lines %v, want %v", len(lines), lines, want)
	}
	for i := range want {
		if strings.TrimSpace(lines[i]) != want[i] {
			t.Errorf("line %d = %q, want %q", i, lines[i], want[i])
		}
	}

	// Re-applying must not add a duplicate mapping.
	if _, err := Apply(&ApplyArgs{VaultRoot: root}, plan); err != nil {
		t.Fatalf("second Apply: %v", err)
	}
	again, _ := os.ReadFile(mapPath)
	if n := strings.Count(string(again), "Demo: demo-repo"); n != 1 {
		t.Errorf("expected one mapping, found %d:\n%s", n, again)
	}
}

func TestParseApplyArgs(t *testing.T) {
	root := newVault(t)

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "vault root required", args: []string{"--plan-file", "p.json"}, wantErr: "--vault-root is required"},
		{name: "plan file required", args: []string{"--vault-root", root}, wantErr: "--plan-file is required"},
		{name: "force rejected", args: []string{"--vault-root", root, "--plan-file", "p.json", "--force"}, wantErr: "--force rejected"},
		{name: "unknown flag", args: []string{"--vault-root", root, "--plan-file", "p.json", "--wat"}, wantErr: "unknown argument"},
		{name: "valid", args: []string{"--vault-root", root, "--plan-file", "p.json", "--dry-run"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseApplyArgs(tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !got.DryRun {
				t.Error("expected DryRun true")
			}
		})
	}
}

func TestLoadPlanRejectsMalformedPlans(t *testing.T) {
	dir := t.TempDir()

	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "not json", content: "{", wantErr: "parse plan file"},
		{name: "no project", content: `{"deviations":[]}`, wantErr: "must name a project"},
		{name: "project is a path", content: `{"project":"../evil","deviations":[]}`, wantErr: "not a path"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(dir, "plan.json")
			if err := os.WriteFile(p, []byte(tc.content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadPlan(p); err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}
