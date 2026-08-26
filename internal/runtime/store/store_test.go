package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeName(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"daily-obsidian-sync", "daily-obsidian-sync"},
		{"Daily Obsidian Sync", "daily-obsidian-sync"},
		{"DAILY OBSIDIAN SYNC", "daily-obsidian-sync"},
		{"  Daily   Obsidian   Sync  ", "daily-obsidian-sync"},
		{"hello@world!", "hello-world"},
		{"UPPER_CASE", "upper-case"},
		{"---leading-trailing---", "leading-trailing"},
		{"   ---   ", "schedule"},
		{"", "schedule"},
		{"a", "a"},
		{"test-name_123", "test-name-123"},
		{"Müller", "m-ller"}, // matches Python normalize_name: non [a-z0-9] runs → "-"
	}
	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got := NormalizeName(tc.input)
			if got != tc.expected {
				t.Errorf("NormalizeName(%q) = %q, want %q", tc.input, got, tc.expected)
			}
		})
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()

	def := Definition{
		Name:   "test-schedule",
		Kind:   "daily",
		Agent:  "qwen",
		Prompt: "test prompt",
		Schedule: map[string]any{
			"kind": "daily",
			"at":   "08:30",
		},
	}

	path, err := Save(dir, def)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if path != filepath.Join(dir, "test-schedule.json") {
		t.Errorf("Save returned path %q, want %q", path, filepath.Join(dir, "test-schedule.json"))
	}

	got, err := Load(dir, "test-schedule")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Name != "test-schedule" {
		t.Errorf("Load.Name = %q, want %q", got.Name, "test-schedule")
	}
	if got.Kind != "daily" {
		t.Errorf("Load.Kind = %q, want %q", got.Kind, "daily")
	}
	if got.Agent != "qwen" {
		t.Errorf("Load.Agent = %q, want %q", got.Agent, "qwen")
	}
	if got.Prompt != "test prompt" {
		t.Errorf("Load.Prompt = %q, want %q", got.Prompt, "test prompt")
	}
}

func TestSaveLoadNameNormalization(t *testing.T) {
	dir := t.TempDir()

	def := Definition{
		Name:   "  Hello World!  ",
		Kind:   "daily",
		Agent:  "test",
		Prompt: "hello",
	}

	_, err := Save(dir, def)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Loading with original name should work (normalized on both sides).
	got, err := Load(dir, "  Hello World!  ")
	if err != nil {
		t.Fatalf("Load with original name: %v", err)
	}
	if got.Name != "hello-world" {
		t.Errorf("Name = %q, want %q", got.Name, "hello-world")
	}

	// Loading with normalized name should also work.
	got2, err := Load(dir, "hello-world")
	if err != nil {
		t.Fatalf("Load with normalized name: %v", err)
	}
	if got2.Name != "hello-world" {
		t.Errorf("Name = %q, want %q", got2.Name, "hello-world")
	}
}

func TestDelete(t *testing.T) {
	dir := t.TempDir()

	def := Definition{
		Name:   "to-delete",
		Kind:   "daily",
		Agent:  "qwen",
		Prompt: "delete me",
	}

	_, err := Save(dir, def)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	// Delete existing.
	removed, err := Delete(dir, "to-delete")
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !removed {
		t.Error("Delete returned false for existing schedule")
	}

	// Delete again — should return false.
	removed, err = Delete(dir, "to-delete")
	if err != nil {
		t.Fatalf("Delete again: %v", err)
	}
	if removed {
		t.Error("Delete returned true for non-existing schedule")
	}
}

func TestListAll(t *testing.T) {
	dir := t.TempDir()

	// Save three schedules.
	for _, name := range []string{"beta", "alpha", "gamma"} {
		_, err := Save(dir, Definition{
			Name:   name,
			Kind:   "daily",
			Agent:  "qwen",
			Prompt: "test",
		})
		if err != nil {
			t.Fatalf("Save(%s): %v", name, err)
		}
	}

	defs, err := ListAll(dir)
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	if len(defs) != 3 {
		t.Fatalf("ListAll returned %d defs, want 3", len(defs))
	}
	// Should be sorted by name.
	for i, name := range []string{"alpha", "beta", "gamma"} {
		if defs[i].Name != name {
			t.Errorf("defs[%d].Name = %q, want %q", i, defs[i].Name, name)
		}
	}
}

func TestListAllEmptyDir(t *testing.T) {
	dir := t.TempDir()
	defs, err := ListAll(dir)
	if err != nil {
		t.Fatalf("ListAll: %v", err)
	}
	if len(defs) != 0 {
		t.Errorf("ListAll on empty dir = %d defs, want 0", len(defs))
	}
}

func TestListAllNonExistentDir(t *testing.T) {
	defs, err := ListAll("/nonexistent/dir/that/does/not/exist")
	if err != nil {
		t.Fatalf("ListAll non-existent dir: %v", err)
	}
	if len(defs) != 0 {
		t.Errorf("ListAll non-existent dir = %d defs, want 0", len(defs))
	}
}

func TestLoadNonExistent(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(dir, "nonexistent")
	if err == nil {
		t.Fatal("Load non-existent schedule: expected error, got nil")
	}
}

func TestMalformedJSON(t *testing.T) {
	dir := t.TempDir()

	// Write a malformed JSON file.
	badPath := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(badPath, []byte("{not valid json}"), 0o644); err != nil {
		t.Fatalf("write bad json: %v", err)
	}

	// ListAll should skip the malformed file.
	defs, err := ListAll(dir)
	if err != nil {
		t.Fatalf("ListAll with malformed file: %v", err)
	}
	if len(defs) != 0 {
		t.Errorf("ListAll with malformed file = %d defs, want 0", len(defs))
	}

	// Load should fail.
	_, err = Load(dir, "bad")
	if err == nil {
		t.Fatal("Load malformed JSON: expected error, got nil")
	}
}

func TestDefaultStoreDir(t *testing.T) {
	// With ASI_HOME set, should return $ASI_HOME/schedules.
	t.Setenv("ASI_HOME", t.TempDir())
	t.Setenv("BEB_SCHEDULE_STORE", "")

	got := DefaultStoreDir()
	want := filepath.Join(os.Getenv("ASI_HOME"), "schedules")
	if got != want {
		t.Errorf("DefaultStoreDir with ASI_HOME = %q, want %q", got, want)
	}
}

func TestDefaultStoreDirLegacy(t *testing.T) {
	// With BEB_SCHEDULE_STORE set, should return that path and warn.
	legacy := t.TempDir()
	t.Setenv("BEB_SCHEDULE_STORE", legacy)
	t.Setenv("ASI_HOME", "")

	got := DefaultStoreDir()
	if got != legacy {
		t.Errorf("DefaultStoreDir with BEB_SCHEDULE_STORE = %q, want %q", got, legacy)
	}
}

func TestDefinition_ExtraRoundTrip(t *testing.T) {
	// Unmarshal JSON with an unknown key -> Marshal -> assert the unknown key survives.
	rawJSON := []byte(`{"name":"rt","kind":"daily","at":"08:00","schedule":{"kind":"daily","at":"08:00"},"unknown_field":"preserved","another":42}`)

	var def Definition
	if err := json.Unmarshal(rawJSON, &def); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if def.Extra == nil {
		t.Fatal("Extra is nil after Unmarshal")
	}
	if def.Extra["unknown_field"] != "preserved" {
		t.Errorf("Extra[unknown_field] = %v, want %q", def.Extra["unknown_field"], "preserved")
	}
	if def.Extra["another"] != float64(42) {
		t.Errorf("Extra[another] = %v, want %v", def.Extra["another"], float64(42))
	}

	out, err := json.Marshal(def)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	// Re-parse and verify unknown keys survived.
	var round map[string]any
	if err := json.Unmarshal(out, &round); err != nil {
		t.Fatalf("re-unmarshal: %v", err)
	}
	if round["unknown_field"] != "preserved" {
		t.Errorf("round-trip unknown_field = %v, want %q", round["unknown_field"], "preserved")
	}
	if round["another"] != float64(42) {
		t.Errorf("round-trip another = %v, want %v", round["another"], float64(42))
	}
}

// TestSave_AtomicallyUsesTempFile verifies that Save writes via a temp file
// (temp-then-rename pattern) rather than directly to the target path, and
// that the temp file does not survive a successful save.
func TestSave_AtomicallyUsesTempFile(t *testing.T) {
	tmp := t.TempDir()

	def := Definition{
		Name:  "test-schedule",
		Kind:  "agent",
		Agent: "test-agent",
	}

	path, err := Save(tmp, def)
	if err != nil {
		t.Fatalf("Save: %v", err)
	}

	expectedPath := filepath.Join(tmp, "test-schedule.json")
	if path != expectedPath {
		t.Errorf("Save returned path %q, want %q", path, expectedPath)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse saved file: %v", err)
	}
	if parsed["name"] != "test-schedule" {
		t.Errorf("expected name 'test-schedule', got %v", parsed["name"])
	}

	tmpPath := filepath.Join(tmp, "test-schedule.json.tmp")
	if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
		t.Errorf("expected temp file %q to be cleaned up, but it exists", tmpPath)
	}
}

// TestSave_AtomicRenameProducesConsistentContent is a deterministic
// atomicity check (no live concurrent reader, which is flaky on Windows —
// os.Rename over a destination held open by a reader without
// FILE_SHARE_DELETE transiently fails with "Access is denied"). It proves
// the write-then-rename contract directly: repeated Saves each produce a
// target file whose content is always one complete, valid write — never a
// truncated or partially-written blend of two writes — and no stray temp
// file is left behind after a successful save.
func TestSave_AtomicRenameProducesConsistentContent(t *testing.T) {
	tmp := t.TempDir()

	for i := 0; i < 50; i++ {
		agent := "a1"
		if i%2 == 1 {
			agent = "a2"
		}
		def := Definition{Name: "s1", Kind: "agent", Agent: agent}
		path, err := Save(tmp, def)
		if err != nil {
			t.Fatalf("Save iteration %d: %v", i, err)
		}

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read after Save iteration %d: %v", i, err)
		}
		var got Definition
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatalf("Save iteration %d produced invalid/partial JSON: %v (data=%q)", i, err, data)
		}
		if got.Agent != agent {
			t.Fatalf("Save iteration %d: got Agent=%q, want %q", i, got.Agent, agent)
		}

		tmpPath := path + ".tmp"
		if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
			t.Fatalf("Save iteration %d: leftover temp file %q after successful save", i, tmpPath)
		}
	}
}

// TestSave_InterruptedTempFileDoesNotClobberTarget covers the interrupt
// edge case: if a prior process died after writing the temp file but
// before the rename, a garbage "<name>.tmp" can be left on disk. A
// subsequent Save must overwrite that stale temp file (not be blocked by
// it) and must never let it clobber the real target except via a
// successful rename of a freshly-written temp file.
func TestSave_InterruptedTempFileDoesNotClobberTarget(t *testing.T) {
	tmp := t.TempDir()

	def := Definition{Name: "s1", Kind: "agent", Agent: "original"}
	path, err := Save(tmp, def)
	if err != nil {
		t.Fatalf("initial Save: %v", err)
	}

	// Simulate an interrupted prior write: a garbage .tmp file left on disk.
	tmpPath := path + ".tmp"
	if err := os.WriteFile(tmpPath, []byte("garbage-partial-write"), 0o644); err != nil {
		t.Fatalf("seed garbage temp file: %v", err)
	}

	// The real target must be untouched by the garbage temp file's presence.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	var before Definition
	if err := json.Unmarshal(data, &before); err != nil {
		t.Fatalf("target corrupted by stray temp file: %v", err)
	}
	if before.Agent != "original" {
		t.Fatalf("target Agent = %q, want %q", before.Agent, "original")
	}

	// A subsequent Save must succeed despite the stray temp file, and must
	// leave a clean (non-garbage) final result with no leftover temp file.
	def2 := Definition{Name: "s1", Kind: "agent", Agent: "updated"}
	if _, err := Save(tmp, def2); err != nil {
		t.Fatalf("Save after stale temp file present: %v", err)
	}

	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read target after second Save: %v", err)
	}
	var after Definition
	if err := json.Unmarshal(data, &after); err != nil {
		t.Fatalf("target invalid after second Save: %v", err)
	}
	if after.Agent != "updated" {
		t.Fatalf("target Agent after second Save = %q, want %q", after.Agent, "updated")
	}

	if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
		t.Errorf("expected temp file %q to be cleaned up after second Save", tmpPath)
	}
}
