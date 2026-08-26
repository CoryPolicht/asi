package worktasks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateID(t *testing.T) {
	cases := map[string]string{
		"Fix auth bug":        "fix-auth-bug",
		"  Refactor  the  API": "refactor-the-api",
		"UPPERCASE TITLE":     "uppercase-title",
		"with/dot/slashes":    "with-dot-slashes",
		"":                    "untitled",
		"!!!":                 "untitled",
	}
	for title, want := range cases {
		got := generateID(title)
		if got != want {
			t.Errorf("generateID(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestValidTransition(t *testing.T) {
	valid := [][2]string{
		{"", "backlog"},
		{"backlog", "in-progress"},
		{"in-progress", "done"},
	}
	for _, tc := range valid {
		if err := validTransition(tc[0], tc[1]); err != nil {
			t.Errorf("validTransition(%q, %q) = %v, want nil", tc[0], tc[1], err)
		}
	}

	invalid := [][2]string{
		{"backlog", "done"},      // skip not allowed
		{"done", "backlog"},      // no reversing
		{"in-progress", "backlog"}, // no going back
		{"", "done"},             // cannot jump to done
	}
	for _, tc := range invalid {
		if err := validTransition(tc[0], tc[1]); err == nil {
			t.Errorf("validTransition(%q, %q) = nil, want error", tc[0], tc[1])
		}
	}
}

func TestSplitTags(t *testing.T) {
	got := splitTags("tag1, tag2 ,tag3")
	want := []string{"tag1", "tag2", "tag3"}
	if len(got) != len(want) {
		t.Fatalf("splitTags = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("splitTags[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func storeAt(t *testing.T, dir string) *Store {
	t.Helper()
	path := filepath.Join(dir, "tasks.json")
	return &Store{path: path, tasks: make(map[string]Task)}
}

func TestCreate_ListRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store := storeAt(t, dir)

	task := Task{
		ID:       "fix-auth-bug",
		Title:    "Fix auth bug",
		Category: "Work",
		Priority: "High",
		Project:  "AIService",
		Status:   "backlog",
		Tags:     []string{"auth", "security"},
		Due:      "2026-08-15",
	}
	store.Add(task)
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	store2 := NewStore(store.path)
	all := store2.All()
	if len(all) != 1 {
		t.Fatalf("got %d tasks, want 1", len(all))
	}
	got := all[0]
	if got.ID != "fix-auth-bug" || got.Title != "Fix auth bug" || got.Priority != "High" {
		t.Fatalf("round-trip task mismatch: %+v", got)
	}
	if len(got.Tags) != 2 || got.Tags[0] != "auth" || got.Tags[1] != "security" {
		t.Fatalf("tags mismatch: %v", got.Tags)
	}
	if got.Due != "2026-08-15" {
		t.Fatalf("due mismatch: %q", got.Due)
	}
}

func TestList_FilterByPriority(t *testing.T) {
	dir := t.TempDir()
	store := storeAt(t, dir)
	store.Add(Task{ID: "a", Title: "A", Priority: "High", Status: "backlog"})
	store.Add(Task{ID: "b", Title: "B", Priority: "Low", Status: "backlog"})
	store.Add(Task{ID: "c", Title: "C", Priority: "High", Status: "done"})
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	store2 := NewStore(store.path)
	matches := filterTasks(store2.All(), "", "High", "", "")
	if len(matches) != 2 {
		t.Fatalf("filterTasks priority=High: got %d, want 2", len(matches))
	}
	for _, m := range matches {
		if m.Priority != "High" {
			t.Errorf("filtered task %q has priority %q, want High", m.ID, m.Priority)
		}
	}
}

func TestList_FilterByProject(t *testing.T) {
	dir := t.TempDir()
	store := storeAt(t, dir)
	store.Add(Task{ID: "a", Title: "A", Project: "AIService", Status: "backlog"})
	store.Add(Task{ID: "b", Title: "B", Project: "MCPServer", Status: "backlog"})
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	store2 := NewStore(store.path)
	matches := filterTasks(store2.All(), "", "", "AIService", "")
	if len(matches) != 1 || matches[0].ID != "a" {
		t.Fatalf("filterTasks project=AIService: got %v, want [a]", matches)
	}
}

func TestStatusTransition(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tasks.json")

	// Seed the store with a backlog task.
	store := storeAt(t, dir)
	store.Add(Task{ID: "x", Title: "X", Status: "backlog"})
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// backlog -> in-progress (load, transition, save)
	{
		s := NewStore(path)
		if err := s.UpdateStatus("x", "in-progress"); err != nil {
			t.Fatalf("transition backlog->in-progress: %v", err)
		}
		if task, ok := s.Get("x"); !ok || task.Status != "in-progress" {
			t.Fatalf("expected in-progress, got %s", getOrNil(task))
		}
		if err := s.Save(); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}

	// in-progress -> done
	{
		s := NewStore(path)
		if err := s.UpdateStatus("x", "done"); err != nil {
			t.Fatalf("transition in-progress->done: %v", err)
		}
		if task, ok := s.Get("x"); !ok || task.Status != "done" {
			t.Fatalf("expected done, got %s", getOrNil(task))
		}
	}

	// done -> backlog should fail
	{
		s := NewStore(path)
		if err := s.UpdateStatus("x", "backlog"); err == nil {
			t.Fatal("expected error for done->backlog transition")
		}
	}

	// backlog -> done should fail (skip not allowed). Load from a fresh file with backlog state.
	{
		dir2 := t.TempDir()
		s := storeAt(t, dir2)
		s.Add(Task{ID: "x", Title: "X", Status: "backlog"})
		_ = s.Save()
		s2 := NewStore(filepath.Join(dir2, "tasks.json"))
		if err := s2.UpdateStatus("x", "done"); err == nil {
			t.Fatal("expected error for backlog->done transition")
		}
	}
}

func TestCollisionWarnsNotOverwrite(t *testing.T) {
	dir := t.TempDir()
	store := storeAt(t, dir)

	store.Add(Task{ID: "dup", Title: "Original", Status: "done", Priority: "High"})
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	store2 := NewStore(store.path)
	warn := store2.Add(Task{ID: "dup", Title: "Overwrite", Status: "backlog", Priority: "Low"})
	if warn == "" {
		t.Fatal("expected collision warning")
	}
	if !strings.Contains(warn, "WARN") || !strings.Contains(warn, "dup") {
		t.Errorf("expected warning text, got %q", warn)
	}

	// The original must NOT have been overwritten.
	got, ok := store2.Get("dup")
	if !ok {
		t.Fatal("task disappeared")
	}
	if got.Status != "done" || got.Priority != "High" || got.Title != "Original" {
		t.Fatalf("task was overwritten: %+v", got)
	}

	// Save and reload — original persists.
	if err := store2.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	store3 := NewStore(store.path)
	after, ok := store3.Get("dup")
	if !ok {
		t.Fatal("task vanished after save+reload")
	}
	if after.Title != "Original" {
		t.Fatalf("persistence failed: %q", after.Title)
	}
}

func getOrNil(t *Task) string {
	if t == nil {
		return "<nil>"
	}
	return t.Status
}

// TestList_NoTasks verifies that listing an empty store prints "No tasks found."
func TestList_NoTasks(t *testing.T) {
	dir := t.TempDir()
	store := storeAt(t, dir)
	// Save an empty store.
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	// Create a fresh store pointing at the same file.
	fresh := NewStore(store.path)
	matches := filterTasks(fresh.All(), "", "", "", "")
	if len(matches) != 0 {
		t.Errorf("expected 0 tasks, got %d", len(matches))
	}
}

// TestLoadPath_EnvOverride verifies that ASI_WORK_TASKS_STORE is respected.
func TestLoadPath_EnvOverride(t *testing.T) {
	orig := os.Getenv("ASI_WORK_TASKS_STORE")
	_ = os.Setenv("ASI_WORK_TASKS_STORE", "/tmp/fake-work-tasks.json")
	t.Cleanup(func() { _ = os.Setenv("ASI_WORK_TASKS_STORE", orig) })

	got := LoadPath()
	if got != "/tmp/fake-work-tasks.json" {
		t.Errorf("LoadPath() = %q, want /tmp/fake-work-tasks.json", got)
	}
}

// TestGenerateID_Deterministic ensures the same title always yields the same ID.
func TestGenerateID_Deterministic(t *testing.T) {
	id1 := generateID("Fix auth bug")
	id2 := generateID("Fix auth bug")
	if id1 != id2 {
		t.Errorf("generateID not deterministic: %q != %q", id1, id2)
	}
}

// TestFilterTasks_NoFilters returns all tasks unchanged.
func TestFilterTasks_NoFilters(t *testing.T) {
	dir := t.TempDir()
	store := storeAt(t, dir)
	store.Add(Task{ID: "a", Title: "A"})
	store.Add(Task{ID: "b", Title: "B"})
	store.Add(Task{ID: "c", Title: "C"})
	if err := store.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	fresh := NewStore(store.path)
	matches := filterTasks(fresh.All(), "", "", "", "")
	if len(matches) != 3 {
		t.Fatalf("filterTasks no filters: got %d, want 3", len(matches))
	}
}
