package projectaudit

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseScanArgs(t *testing.T) {
	root := newVault(t)

	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "vault root required", args: []string{"--project", "Demo"}, wantErr: "--vault-root is required"},
		{name: "project required", args: []string{"--vault-root", root}, wantErr: "--project is required"},
		{
			name:    "write flags are rejected at the boundary",
			args:    []string{"--vault-root", root, "--project", "Demo", "--force"},
			wantErr: "always read-only",
		},
		{
			name:    "apply flag is rejected too",
			args:    []string{"--vault-root", root, "--project", "Demo", "--apply"},
			wantErr: "always read-only",
		},
		{
			name:    "project must not be a path",
			args:    []string{"--vault-root", root, "--project", "../etc"},
			wantErr: "not a path",
		},
		{
			name:    "only json is supported",
			args:    []string{"--vault-root", root, "--project", "Demo", "--format", "yaml"},
			wantErr: "unsupported --format",
		},
		{
			name:    "vault root must look like a vault",
			args:    []string{"--vault-root", t.TempDir(), "--project", "Demo"},
			wantErr: "no Projects/ directory",
		},
		{name: "valid", args: []string{"--vault-root", root, "--project", "Demo"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseScanArgs(tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to mention %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Since != DefaultSince {
				t.Errorf("Since = %q, want %q", got.Since, DefaultSince)
			}
			// The repos root defaults to the vault's parent, since every repo is a sibling.
			abs, _ := filepath.Abs(root)
			if got.ReposRoot != filepath.Dir(abs) {
				t.Errorf("ReposRoot = %q, want %q", got.ReposRoot, filepath.Dir(abs))
			}
		})
	}
}

func TestScanEmitsUnmappedRepoFinding(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"),
		"---\ntype: project\nstatus: active\npriority: High\ncategory: Work\n---\n")
	writeFile(t, projectPath(root, "Demo", "Trackers", "README.md"), "---\ntype: tracker\n---\n")

	res, err := Scan(&ScanArgs{VaultRoot: root, Project: "Demo", ReposRoot: t.TempDir(), Since: DefaultSince, Format: "json"})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if !hasDev(res.Deviations, CodeRepoUnmapped) {
		t.Fatalf("expected %s, got %+v", CodeRepoUnmapped, res.Deviations)
	}
	if res.Git.Available {
		t.Error("git signals must not be available for an unmapped project")
	}
	if res.Git.Reason == "" {
		t.Error("an unavailable git signal set must explain why")
	}
}

func TestHandleScanEmitsValidJSON(t *testing.T) {
	root := newVault(t)
	writeFile(t, projectPath(root, "Demo", "Demo.md"),
		"---\ntype: project\nstatus: in-progress\npriority: High\ncategory: Work\n---\n")

	var out bytes.Buffer
	err := HandleScan([]string{"--vault-root", root, "--project", "Demo", "--repos-root", t.TempDir()}, nil, &out)
	if err != nil {
		t.Fatalf("HandleScan: %v", err)
	}

	var decoded ScanResult
	if err := json.Unmarshal(out.Bytes(), &decoded); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, out.String())
	}
	if decoded.Project == nil || decoded.Project.Name != "Demo" {
		t.Fatalf("unexpected project in output: %+v", decoded.Project)
	}
	if decoded.Counts["deviations"] != len(decoded.Deviations) {
		t.Errorf("counts disagree with the deviation list: %d vs %d",
			decoded.Counts["deviations"], len(decoded.Deviations))
	}
	if !hasDev(decoded.Deviations, CodeFMBadStatusProject) {
		t.Errorf("expected the work-item-status finding, got %+v", decoded.Deviations)
	}
}

func TestLoadRepoMap(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    map[string]string
	}{
		{
			name:    "plain mappings",
			content: "Alpha: alpha\nBeta: beta-repo\n",
			want:    map[string]string{"Alpha": "alpha", "Beta": "beta-repo"},
		},
		{
			name:    "comments and blank lines are skipped",
			content: "# header\n\nAlpha: alpha\n\n# trailing\n",
			want:    map[string]string{"Alpha": "alpha"},
		},
		{
			name:    "quotes and inline comments are stripped",
			content: "Alpha: \"alpha\"\nBeta: beta #  the beta repo\n",
			want:    map[string]string{"Alpha": "alpha", "Beta": "beta"},
		},
		{
			name:    "indented lines are ignored rather than mis-associated",
			content: "Alpha: alpha\n  nested: value\n",
			want:    map[string]string{"Alpha": "alpha"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := newVault(t)
			writeFile(t, filepath.Join(root, filepath.FromSlash(RepoMapRelPath)), tc.content)

			got, err := LoadRepoMap(root)
			if err != nil {
				t.Fatalf("LoadRepoMap: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for k, v := range tc.want {
				if got[k] != v {
					t.Errorf("key %q = %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestLoadRepoMapMissingFileIsNotAnError(t *testing.T) {
	root := newVault(t)
	got, err := LoadRepoMap(root)
	if err != nil {
		t.Fatalf("a missing repo-map is a finding, not a failure: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected an empty map, got %v", got)
	}
}

func TestResolveRepo(t *testing.T) {
	root := newVault(t)
	repos := t.TempDir()
	writeFile(t, filepath.Join(root, filepath.FromSlash(RepoMapRelPath)),
		"Mapped: present\nGhost: absent\n")
	if err := os.MkdirAll(filepath.Join(repos, "present", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repos, "plainfolder"), 0o755); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name        string
		project     string
		wantMapped  string
		wantExists  bool
		wantIsRepo  bool
	}{
		{name: "mapped and checked out", project: "Mapped", wantMapped: "present", wantExists: true, wantIsRepo: true},
		{name: "mapped but absent", project: "Ghost", wantMapped: "absent"},
		{name: "not in the map at all", project: "Unknown"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResolveRepo(root, repos, tc.project)
			if err != nil {
				t.Fatalf("ResolveRepo: %v", err)
			}
			if got.Mapped != tc.wantMapped {
				t.Errorf("Mapped = %q, want %q", got.Mapped, tc.wantMapped)
			}
			if got.Exists != tc.wantExists {
				t.Errorf("Exists = %v, want %v", got.Exists, tc.wantExists)
			}
			if got.IsGitRepo != tc.wantIsRepo {
				t.Errorf("IsGitRepo = %v, want %v", got.IsGitRepo, tc.wantIsRepo)
			}
		})
	}
}

func TestSuggestRepoFolderOnlyOnUnambiguousMatch(t *testing.T) {
	repos := t.TempDir()
	for _, d := range []string{"Demo", "other"} {
		if err := os.MkdirAll(filepath.Join(repos, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if got := SuggestRepoFolder(repos, "demo"); got != "Demo" {
		t.Errorf("case-insensitive match = %q, want Demo", got)
	}
	if got := SuggestRepoFolder(repos, "nothing-like-this"); got != "" {
		t.Errorf("expected no suggestion, got %q", got)
	}
}

func TestNormalizeSince(t *testing.T) {
	tests := []struct{ in, want string }{
		{"30d", "30 days ago"},
		{"2w", "2 weeks ago"},
		{"1d", "1 days ago"},
		{"2026-01-01", "2026-01-01"},
		{"yesterday", "yesterday"},
	}
	for _, tc := range tests {
		if got := NormalizeSince(tc.in); got != tc.want {
			t.Errorf("NormalizeSince(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCollectGitSignalsHandlesNonRepos(t *testing.T) {
	tests := []struct {
		name       string
		path       func() string
		wantReason string
	}{
		{name: "unmapped", path: func() string { return "" }, wantReason: "not mapped"},
		{name: "absent folder", path: func() string { return filepath.Join(t.TempDir(), "nope") }, wantReason: "does not exist"},
		{name: "not a checkout", path: func() string { return t.TempDir() }, wantReason: "not a git checkout"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sig := CollectGitSignals(tc.path(), DefaultSince)
			if sig.Available {
				t.Error("expected Available false")
			}
			if !strings.Contains(sig.Reason, tc.wantReason) {
				t.Errorf("Reason = %q, want it to mention %q", sig.Reason, tc.wantReason)
			}
		})
	}
}

// Only settled work items are checked, so an in-progress plan naming a not-yet-created
// file is not reported — that would be noise on every active project.
func TestCheckDeliverables(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, filepath.Join(repo, "internal", "present.go"), "package internal\n")

	items := []WorkItem{
		{ID: "IP-done-ok", Status: "done", File: "a.md", Deliverables: []string{"internal/present.go"}},
		{ID: "IP-done-bad", Status: "done", File: "b.md", Deliverables: []string{"internal/missing.go"}},
		{ID: "IP-review-bad", Status: "review", File: "c.md", Deliverables: []string{"internal/missing.go"}},
		{ID: "IP-backlog", Status: "backlog", File: "d.md", Deliverables: []string{"internal/missing.go"}},
		{ID: "IP-progress", Status: "in-progress", File: "e.md", Deliverables: []string{"internal/missing.go"}},
	}

	devs := CheckDeliverables(&DeliverableScope{RepoPath: repo}, items)
	if len(devs) != 2 {
		t.Fatalf("expected 2 findings (done + review), got %d: %+v", len(devs), devs)
	}
	for _, d := range devs {
		if d.Code != CodeRepoDeliverableMissing || d.Severity != SeverityMed {
			t.Errorf("unexpected finding: %+v", d)
		}
		if d.File == "d.md" || d.File == "e.md" {
			t.Errorf("unsettled item %s must not be flagged", d.File)
		}
	}
}

// IP notes routinely backtick their own vault paths. Those resolve in the vault, not the
// repo, and checking them against the repo manufactured a wall of false HIGH findings on
// the first real run against Agent-Skill-Installer.
func TestCheckDeliverablesIgnoresVaultReferences(t *testing.T) {
	repo := t.TempDir()
	vault := newVault(t)
	writeFile(t, filepath.Join(vault, "Projects", "Demo", "Demo.md"), "---\ntype: project\n---\n")

	items := []WorkItem{{
		ID: "IP-1", Status: "done", File: "a.md",
		Deliverables: []string{
			"Projects/Demo/Demo.md",       // vault path by leading folder
			"Tasks/Inbox/something.md",    // vault path by leading folder
			"internal/really-missing.go",  // genuine repo gap
		},
	}}

	devs := CheckDeliverables(&DeliverableScope{RepoPath: repo, VaultRoot: vault}, items)
	if len(devs) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(devs), devs)
	}
	if !strings.Contains(devs[0].Message, "really-missing.go") {
		t.Errorf("expected only the repo path reported, got %q", devs[0].Message)
	}
	for _, vaultPath := range []string{"Projects/Demo", "Tasks/Inbox"} {
		if strings.Contains(devs[0].Message, vaultPath) {
			t.Errorf("vault reference %q must not be reported: %q", vaultPath, devs[0].Message)
		}
	}
}

// Notes name paths in three shapes that are not repo-root-relative gaps: files in a
// sibling repo, paths written relative to a source subdirectory, and vault references.
// Each of these produced false findings on the first real run.
func TestCheckDeliverablesScoping(t *testing.T) {
	reposRoot := t.TempDir()
	repo := filepath.Join(reposRoot, "target-repo")
	if err := os.MkdirAll(filepath.Join(reposRoot, "SiblingRepo"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, "src", "Http", "ProxyHttp.cs"), "// code\n")
	writeFile(t, filepath.Join(repo, "root-level.go"), "package main\n")

	scope := &DeliverableScope{RepoPath: repo, ReposRoot: reposRoot, VaultRoot: newVault(t)}

	items := []WorkItem{{
		ID: "IP-1", Status: "done", File: "a.md",
		Deliverables: []string{
			"SiblingRepo/build.yml",             // another repo's file
			"Developer/CLAUDE.md",               // anchored at the workspace, not a repo
			"Http/ProxyHttp.cs",                 // relative to src/, resolves by suffix
			"target-repo/src/Http/ProxyHttp.cs", // prefixed with the repo's own folder
			"root-level.go",                     // exact match
			"src/index.js",                      // genuinely absent
		},
	}}

	devs := CheckDeliverables(scope, items)
	if len(devs) != 1 {
		t.Fatalf("expected 1 finding, got %d: %+v", len(devs), devs)
	}
	msg := devs[0].Message
	if !strings.Contains(msg, "src/index.js") {
		t.Errorf("expected the genuinely-missing path reported, got %q", msg)
	}
	for _, skipped := range []string{"SiblingRepo", "Developer/", "ProxyHttp.cs", "root-level.go"} {
		if strings.Contains(msg, skipped) {
			t.Errorf("%q should not be reported: %q", skipped, msg)
		}
	}
}

func TestCheckActivity(t *testing.T) {
	sig := &GitSignals{
		Available: true,
		Since:     "30 days ago",
		CommitsInWindow: []Commit{
			{SHA: "abcdef1234", Subject: "feat: implement IP-LIVE", Files: []string{"internal/live.go"}},
		},
		Branches: []string{"main", "feat/IP-GHOST-thing"},
	}

	items := []WorkItem{
		{ID: "IP-LIVE", Status: "in-progress", File: "live.md", Deliverables: []string{"internal/live.go"}},
		{ID: "IP-STALE", Status: "in-progress", File: "stale.md", Deliverables: []string{"internal/cold.go"}},
		{ID: "IP-GHOST", Status: "backlog", File: "ghost.md"},
		{ID: "IP-QUIET", Status: "backlog", File: "quiet.md"},
	}

	devs := CheckActivity(items, sig)

	var stale, untracked []string
	for _, d := range devs {
		switch d.Code {
		case CodeRepoActivityStale:
			stale = append(stale, d.File)
		case CodeRepoUntrackedWork:
			untracked = append(untracked, d.File)
		}
	}

	if len(stale) != 1 || stale[0] != "stale.md" {
		t.Errorf("stale findings = %v, want [stale.md]", stale)
	}
	if len(untracked) != 1 || untracked[0] != "ghost.md" {
		t.Errorf("untracked findings = %v, want [ghost.md]", untracked)
	}
}

func TestCheckActivitySkipsUnavailableRepos(t *testing.T) {
	items := []WorkItem{{ID: "IP-1", Status: "in-progress", File: "a.md", Deliverables: []string{"x.go"}}}
	if devs := CheckActivity(items, &GitSignals{Available: false}); len(devs) != 0 {
		t.Errorf("expected no findings without git evidence, got %+v", devs)
	}
	if devs := CheckActivity(items, nil); len(devs) != 0 {
		t.Errorf("expected no findings for nil signals, got %+v", devs)
	}
}
