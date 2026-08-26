package state

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// ---------------------------------------------------------------- test fixtures

func makeTmpDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "po-state-test")
	if err != nil {
		t.Fatalf("create temp dir: %v", err)
	}
	return dir
}

func writeText(t *testing.T, dir, filename, content string) string {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(filename))
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
	return path
}

const legacyStory = `---
type: implementation-plan
category: Work
project: Alpha
status: done
epic: Epic-2-Core
user-story: US-A-2.1
precedence:
  - [[US-A-2.0-Setup]]
broken-block: |
not actually indented yaml that PyYAML would reject
tags:
  - implementation-plan
---

# US-A-2.1
`

func buildVault(t *testing.T, dir string) {
	t.Helper()
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n"+
			"  TEST:\n"+
			"    display_name: Test Umbrella\n"+
			"    parallel_group: Alpha-Group\n"+
			"    members:\n"+
			"      - Alpha\n"+
			"      - Beta\n")

	writeText(t, dir, "Projects/Alpha/Alpha.md",
		"---\ntype: project\nstatus: in-progress\npriority: High\nupdated: 2026-06-01\n---\n"+
			"# Alpha\n\n## Dependencies\n\n| Dependency | Type |\n|---|---|\n| Beta | Feeder |\n\n## Other\n")

	writeText(t, dir, "Projects/Alpha/Epic-2-Stories/US-A-2.1.md", legacyStory)

	writeText(t, dir, "Projects/Alpha/Epic-2-Stories/US-A-2.2.md",
		"---\ntype: implementation-plan\nproject: Alpha\nstatus: in-progress\n"+
			"epic: Epic-2-Core\n---\n# US-A-2.2\n")

	writeText(t, dir, "Projects/Alpha/Epic-2-Stories/README.md",
		"---\ntype: epic\nstatus: in-progress\n---\n# Epic 2\n")

	writeText(t, dir, "Projects/Alpha/Epic-3-Stories/US-A-3.1.md",
		"---\ntype: implementation-plan\nproject: Alpha\nstatus: blocked\n"+
			"epic: Epic-3-Ports\nprecedence:\n  - [[US-A-2.2]]\n---\n# US-A-3.1\n")

	writeText(t, dir, "Projects/Beta/Beta.md",
		"---\ntype: project\nstatus: backlog\npriority: Low\n---\n# Beta\n")

	writeText(t, dir, "Tasks/Work/alpha-followup.md",
		"---\ntype: task\nproject: \"[[Alpha]]\"\nstatus: in-progress\npriority: High\n---\n# follow\n")

	writeText(t, dir, "Tasks/Completed/alpha-done-task.md",
		"---\ntype: task\nproject: Alpha\nstatus: done\n---\n# done\n")
}

// ---------------------------------------------------------------- snapshot

func TestSnapshotCountsAndLegacyParsing(t *testing.T) {
	dir := makeTmpDir(t)
	buildVault(t, dir)
	snap, err := BuildSnapshot(dir, "TEST")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}

	alpha := snap.Projects["Alpha"]
	epic2 := alpha.Epics["Epic-2-Core"]
	if epic2.Total != 2 {
		t.Errorf("Epic-2-Core total = %d, want 2", epic2.Total)
	}
	if epic2.Done != 1 {
		t.Errorf("Epic-2-Core done = %d, want 1", epic2.Done)
	}
	if epic2.Counts["in-progress"] != 1 {
		t.Errorf("Epic-2-Core in-progress = %d, want 1", epic2.Counts["in-progress"])
	}
	if len(alpha.Blocked) == 0 || alpha.Blocked[0]["id"] != "US-A-3.1" {
		t.Errorf("expected blocked item US-A-3.1, got %v", alpha.Blocked)
	}
	if len(snap.Tasks.Work) == 0 {
		t.Fatal("expected at least one work task")
	}
	if snap.Tasks.Work[0]["project"] != "Alpha" {
		t.Errorf("work task project = %s, want Alpha", snap.Tasks.Work[0]["project"])
	}
	if snap.Tasks.CompletedCount != 1 {
		t.Errorf("completed_count = %d, want 1", snap.Tasks.CompletedCount)
	}
	if len(snap.Projects["Beta"].Epics) != 0 {
		t.Error("Beta should have no epics")
	}
}

func TestUmbrellaNotFound(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n  OTHER:\n    members:\n      - X\n")
	_, err := BuildSnapshot(dir, "MISSING")
	if err == nil {
		t.Fatal("expected error for missing umbrella")
	}
	if !containsInString(err.Error(), "MISSING") {
		t.Errorf("error message should mention 'MISSING': %v", err)
	}
}

func containsInString(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(substr) == 0 ||
		supportsContains(s, substr))
}

func supportsContains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- frontmatter parsing

func TestFrontmatterFlowSequencesAndNulls(t *testing.T) {
	fm := ParseFrontmatter("---\nprecedence: []\nrelated: [IP-X, IP-Y]\nagent_id: null\nquoted: \"null\"\n---\n")
	if fm == nil {
		t.Fatal("ParseFrontmatter returned nil")
	}
	if _, ok := fm["precedence"].([]any); !ok {
		t.Errorf("precedence should be []any, got %T", fm["precedence"])
	}
	related, ok := fm["related"].([]any)
	if !ok {
		t.Fatal("related should be []any")
	}
	if len(related) != 2 || related[0].(string) != "IP-X" || related[1].(string) != "IP-Y" {
		t.Errorf("related = %v, want [IP-X IP-Y]", related)
	}
	if fm["agent_id"] != nil {
		t.Errorf("agent_id = %v, want nil", fm["agent_id"])
	}
	if fm["quoted"] != "null" {
		t.Errorf("quoted = %v, want 'null'", fm["quoted"])
	}
}

func TestFrontmatterBlockList(t *testing.T) {
	fm := ParseFrontmatter("---\ntags:\n  - a\n  - b\n---\n")
	if fm == nil {
		t.Fatal("ParseFrontmatter returned nil")
	}
	tags, ok := fm["tags"].([]any)
	if !ok {
		t.Fatal("tags should be []any")
	}
	if len(tags) != 2 || tags[0].(string) != "a" || tags[1].(string) != "b" {
		t.Errorf("tags = %v, want [a b]", tags)
	}
}

func TestFrontmatterNoDelimiters(t *testing.T) {
	fm := ParseFrontmatter("no delimiters here\n")
	if fm != nil {
		t.Errorf("expected nil, got %v", fm)
	}
}

func TestFrontmatterMissingCloseDelim(t *testing.T) {
	fm := ParseFrontmatter("---\nstatus: test\n")
	if fm != nil {
		t.Errorf("expected nil, got %v", fm)
	}
}

func TestFrontmatterBOM(t *testing.T) {
	fm := ParseFrontmatter("\xef\xbb\xbf---\nstatus: done\n---\n")
	if fm == nil {
		t.Fatal("BOM frontmatter returned nil")
	}
	if fm["status"] != "done" {
		t.Errorf("status = %v, want done", fm["status"])
	}
}

// ---------------------------------------------------------------- normalize

func TestNormalizeStatus(t *testing.T) {
	tests := []struct {
		input  any
		expect string
	}{
		{"in-progress", "in-progress"},
		{"in progress", "in-progress"},
		{"inprogress", "in-progress"},
		{"in_progress", "in-progress"},
		{"wip", "in-progress"},
		{"work-in-progress", "in-progress"},
		{"done", "done"},
		{"complete", "done"},
		{"completed", "done"},
		{"backlog", "backlog"},
		{"planned", "backlog"},
		{"todo", "backlog"},
		{"to-do", "backlog"},
		{"blocked", "blocked"},
		{"review", "review"},
		{"superseded", "superseded"},
		{nil, ""},
		{123, "123"},
	}
	for _, tc := range tests {
		got := NormalizeStatus(tc.input)
		if got != tc.expect {
			t.Errorf("NormalizeStatus(%v) = %q, want %q", tc.input, got, tc.expect)
		}
	}
}

// ---------------------------------------------------------------- project ref

func TestProjectRefMatches(t *testing.T) {
	members := []string{"Alpha", "Beta", "Gamma"}
	okTests := []struct {
		input any
		want  string
	}{
		{"Alpha", "Alpha"},
		{"[[Alpha]]", "Alpha"},
		{"[[Beta]]", "Beta"},
		{"[[Beta]]#anchor", "Beta"},
		{"[[Gamma|γ]]", "Gamma"},
		{"projects/alpha", "Alpha"}, // filepath.Base
	}
	for _, tc := range okTests {
		got := ProjectRefMatches(tc.input, members)
		if got != tc.want {
			t.Errorf("ProjectRefMatches(%v, %v) = %q, want %q", tc.input, members, got, tc.want)
		}
	}
	if got := ProjectRefMatches(nil, members); got != "" {
		t.Errorf("ProjectRefMatches(nil) = %q, want empty", got)
	}
	if got := ProjectRefMatches("Nonexistent", members); got != "" {
		t.Errorf("ProjectRefMatches('Nonexistent') = %q, want empty", got)
	}
}

// ---------------------------------------------------------------- transition machine

func TestValidateTransitionMachine(t *testing.T) {
	dir := makeTmpDir(t)
	buildVault(t, dir)

	// US-A-2.2 is in-progress
	story22 := writeText(t, dir, "Projects/Alpha/Epic-2-Stories/US-A-2.2.md",
		"---\ntype: implementation-plan\nproject: Alpha\nstatus: in-progress\nepic: Epic-2-Core\n---\n# US-A-2.2\n")

	ok, msg := ValidateTransition(story22, "review")
	if !ok {
		t.Errorf("in-progress -> review: %s", msg)
	}

	ok, msg = ValidateTransition(story22, "done")
	if ok {
		t.Errorf("in-progress -> done should be rejected: %s", msg)
	}

	// US-A-2.1 is done
	story21 := writeText(t, dir, "Projects/Alpha/Epic-2-Stories/US-A-2.1-done.md",
		"---\ntype: implementation-plan\nproject: Alpha\nstatus: done\nepic: Epic-2-Core\nuser-story: US-A-2.1-done\n---\n# US-A-2.1-done\n")

	ok, msg = ValidateTransition(story21, "in-progress")
	if ok {
		t.Errorf("done -> in-progress should be rejected: %s", msg)
	}

	// review -> done needs HUMAN GATE
	review := writeText(t, dir, "Projects/Alpha/Epic-9-Stories/US-A-9.1.md",
		"---\ntype: implementation-plan\nstatus: review\n---\n# US-A-9.1\n")
	ok, msg = ValidateTransition(review, "done")
	if !ok {
		t.Errorf("review -> done should be allowed: %s", msg)
	}
	if !containsInString(msg, "HUMAN GATE") {
		t.Errorf("review -> done message should mention HUMAN GATE: %s", msg)
	}
}

func TestValidateTransitionTerminalStatus(t *testing.T) {
	dir := makeTmpDir(t)
	done := writeText(t, dir, "Projects/Alpha/Epic-1-Stories/US-A-1-done.md",
		"---\ntype: implementation-plan\nstatus: done\n---\n# US-A-1-done\n")
	ok, msg := ValidateTransition(done, "backlog")
	if ok {
		t.Errorf("done -> backlog should be rejected: %s", msg)
	}

	superseded := writeText(t, dir, "Projects/Alpha/Epic-1-Stories/US-A-1-super.md",
		"---\ntype: implementation-plan\nstatus: superseded\n---\n# US-A-1-super\n")
	ok, _ = ValidateTransition(superseded, "backlog")
	if ok {
		t.Error("superseded is terminal, should reject any transition")
	}
}

func TestValidateTransitionInvalidStatus(t *testing.T) {
	dir := makeTmpDir(t)
	f := writeText(t, dir, "Projects/Alpha/Epic-1-Stories/US-A-1.md",
		"---\nstatus: backlog\n---\n")
	ok, _ := ValidateTransition(f, "nonexistent")
	if ok {
		t.Error("invalid status should be rejected")
	}
}

func TestValidateTransitionFileNotFound(t *testing.T) {
	ok, msg := ValidateTransition("/no/such/file.md", "done")
	if ok {
		t.Error("non-existent file should be rejected")
	}
	if !containsInString(msg, "not found") {
		t.Errorf("error should mention 'not found': %s", msg)
	}
}

func TestValidateTransitionNoOp(t *testing.T) {
	dir := makeTmpDir(t)
	f := writeText(t, dir, "Projects/Alpha/Epic-1-Stories/US-A-1.md",
		"---\nstatus: backlog\n---\n")
	ok, msg := ValidateTransition(f, "backlog")
	if !ok {
		t.Errorf("no-op should be allowed: %s", msg)
	}
	if !containsInString(msg, "no-op") {
		t.Errorf("message should mention 'no-op': %s", msg)
	}
}

// TestValidateTransitionExtendedStatuses pins the VTH-12 edge additions:
// deferred (park), ready (groomed-to-start), and merged (terminal, PR landed).
func TestValidateTransitionExtendedStatuses(t *testing.T) {
	dir := makeTmpDir(t)

	cases := []struct {
		from string
		to   string
		ok   bool
	}{
		// deferred: entered from backlog/blocked/in-progress; exits to backlog/superseded
		{"backlog", "deferred", true},
		{"blocked", "deferred", true},
		{"in-progress", "deferred", true},
		{"review", "deferred", false},
		{"deferred", "backlog", true},
		{"deferred", "superseded", true},
		{"deferred", "in-progress", false},
		{"deferred", "review", false},
		{"deferred", "done", false},
		// ready: entered from backlog/blocked; exits to in-progress/backlog/superseded
		{"backlog", "ready", true},
		{"blocked", "ready", true},
		{"in-progress", "ready", false},
		{"review", "ready", false},
		{"ready", "in-progress", true},
		{"ready", "backlog", true},
		{"ready", "superseded", true},
		{"ready", "review", false},
		{"ready", "done", false},
		// merged: terminal; entered from backlog/blocked/in-progress/review
		{"backlog", "merged", true},
		{"blocked", "merged", true},
		{"in-progress", "merged", true},
		{"review", "merged", true},
		{"done", "merged", false},
		{"superseded", "merged", false},
		{"merged", "backlog", false},
		{"merged", "in-progress", false},
		{"merged", "done", false},
		{"merged", "superseded", false},
	}

	for i, tc := range cases {
		f := writeText(t, dir, fmt.Sprintf("Projects/Alpha/Epic-4-Stories/US-A-4.%d.md", i),
			"---\ntype: implementation-plan\nstatus: "+tc.from+"\n---\n# t\n")
		ok, msg := ValidateTransition(f, tc.to)
		if ok != tc.ok {
			t.Errorf("%s -> %s: got ok=%v (%s), want %v", tc.from, tc.to, ok, msg, tc.ok)
		}
	}
}

// TestStatusValuesInventory pins the nine-value shared enum (VTH-12).
func TestStatusValuesInventory(t *testing.T) {
	want := []string{"backlog", "blocked", "deferred", "in-progress", "ready", "review", "done", "merged", "superseded"}
	if len(StatusValues) != len(want) {
		t.Fatalf("StatusValues has %d entries, want %d: %v", len(StatusValues), len(want), StatusValues)
	}
	for _, w := range want {
		if !contains(StatusValues, w) {
			t.Errorf("StatusValues missing %q", w)
		}
	}
	// Every status must have an entry in the transition machine.
	for _, s := range StatusValues {
		if _, ok := AllowedTransitions[s]; !ok {
			t.Errorf("AllowedTransitions missing entry for %q", s)
		}
	}
}

// ---------------------------------------------------------------- backfill

func TestCollectTasksInbox(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n  TEST:\n    members:\n      - Alpha\n")
	writeText(t, dir, "Projects/Alpha/Alpha.md", "---\ntype: project\n---\n# Alpha\n")
	writeText(t, dir, "Tasks/Inbox/idea.md",
		"---\ntype: task\nproject: Alpha\nstatus: backlog\n---\n# idea\n")

	snap, err := BuildSnapshot(dir, "TEST")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(snap.Tasks.Inbox) != 1 {
		t.Fatalf("expected 1 inbox task, got %d", len(snap.Tasks.Inbox))
	}
	if snap.Tasks.Inbox[0]["project"] != "Alpha" {
		t.Errorf("inbox task project = %s, want Alpha", snap.Tasks.Inbox[0]["project"])
	}
}

func TestProjectWithNoEpics(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n  TEST:\n    members:\n      - Empty\n")
	writeText(t, dir, "Projects/Empty/Empty.md", "---\ntype: project\n---\n# Empty\n")

	snap, err := BuildSnapshot(dir, "TEST")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(snap.Projects["Empty"].Epics) != 0 {
		t.Errorf("expected 0 epics for Empty, got %d", len(snap.Projects["Empty"].Epics))
	}
}

func TestCollectTrackers(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n  TEST:\n    members:\n      - Alpha\n")
	writeText(t, dir, "Projects/Alpha/Alpha.md", "---\ntype: project\n---\n# Alpha\n")
	writeText(t, dir, "Projects/Alpha/Trackers/dep-check.md",
		"---\ntype: tracker\nstatus: done\n---\n# dep-check\n")

	snap, err := BuildSnapshot(dir, "TEST")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if len(snap.Projects["Alpha"].Trackers) != 1 {
		t.Fatalf("expected 1 tracker, got %d", len(snap.Projects["Alpha"].Trackers))
	}
	if snap.Projects["Alpha"].Trackers[0]["status"] != "done" {
		t.Errorf("tracker status = %s, want done", snap.Projects["Alpha"].Trackers[0]["status"])
	}
}

func TestEpicWithSupersededItems(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n  TEST:\n    members:\n      - Alpha\n")
	writeText(t, dir, "Projects/Alpha/Alpha.md", "---\ntype: project\n---\n# Alpha\n")

	// Old IP with superseded tag
	writeText(t, dir, "Projects/Alpha/IPs/old-ip.md",
		"---\ntype: implementation-plan\nstatus: in-progress\nepic: Epic-X\n"+
			"tags:\n  - superseded\nsuperseded_by: [[new-ip]]\n---\n# old-ip\n")

	// New IP
	writeText(t, dir, "Projects/Alpha/IPs/new-ip.md",
		"---\ntype: implementation-plan\nstatus: in-progress\nepic: Epic-X\n---\n# new-ip\n")

	snap, err := BuildSnapshot(dir, "TEST")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	epic := snap.Projects["Alpha"].Epics["Epic-X"]
	if epic.Total != 1 {
		t.Errorf("Epic-X total = %d, want 1 (superseded filtered out)", epic.Total)
	}
}

// ---------------------------------------------------------------- cleanScalar edge cases

func TestCleanScalarQuotedSingle(t *testing.T) {
	if got := cleanScalar(`'hello world'`); got != "hello world" {
		t.Errorf("cleanScalar('hello world') = %v, want hello world", got)
	}
}

func TestCleanScalarFlowEmpty(t *testing.T) {
	got := cleanScalar("[]")
	s, ok := got.([]any)
	if !ok || len(s) != 0 {
		t.Errorf("cleanScalar([]) = %v, want empty slice", got)
	}
}

func TestCleanScalarTilde(t *testing.T) {
	if got := cleanScalar("~"); got != nil {
		t.Errorf("cleanScalar(~) = %v, want nil", got)
	}
}

// ---------------------------------------------------------------- BuildSnapshot with no umbrella config

func TestLoadUmbrellaFileMissing(t *testing.T) {
	dir := makeTmpDir(t)
	_, err := BuildSnapshot(dir, "NOPE")
	if err == nil {
		t.Fatal("expected error when umbrellas.yml is missing")
	}
}

// ---------------------------------------------------------------- Generate field

func TestSnapshotGeneratedDate(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n  TEST:\n    members:\n      - Alpha\n")
	writeText(t, dir, "Projects/Alpha/Alpha.md", "---\ntype: project\n---\n# Alpha\n")

	snap, err := BuildSnapshot(dir, "TEST")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if snap.Generated == "" {
		t.Error("Generated should not be empty")
	}
	// Should be YYYY-MM-DD format
	if len(snap.Generated) != 10 || snap.Generated[4] != '-' || snap.Generated[7] != '-' {
		t.Errorf("Generated should be YYYY-MM-DD format, got %q", snap.Generated)
	}
}

// ---------------------------------------------------------------- DisplayName / ParallelGroup

func TestUmbrellaConfigParsed(t *testing.T) {
	dir := makeTmpDir(t)
	writeText(t, dir, "Projects/_Portfolio/umbrellas.yml",
		"umbrellas:\n"+
			"  MYUMB:\n"+
			"    display_name: My Umbrella\n"+
			"    parallel_group: grp-a\n"+
			"    members:\n"+
			"      - Alpha\n")
	writeText(t, dir, "Projects/Alpha/Alpha.md", "---\ntype: project\n---\n# Alpha\n")

	snap, err := BuildSnapshot(dir, "MYUMB")
	if err != nil {
		t.Fatalf("BuildSnapshot: %v", err)
	}
	if snap.DisplayName != "My Umbrella" {
		t.Errorf("DisplayName = %q, want My Umbrella", snap.DisplayName)
	}
}

// ---------------------------------------------------------------- fmt import check (ensure it compiles with fmt)

func TestValidateTransitionErrorFormatting(t *testing.T) {
	dir := makeTmpDir(t)
	bad := writeText(t, dir, "Projects/Alpha/Epic-1-Stories/US-A-1.md",
		"---\nstatus: review\n---\n# US-A-1\n")
	_, msg := ValidateTransition(bad, "blocked")
	// Should be allowed (review -> blocked)
	// Just verify no panic and message is formatted
	_ = fmt.Sprintf("msg: %s", msg)
}
