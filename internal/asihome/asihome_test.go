package asihome

import (
	"os"
	"path/filepath"
	"testing"
)

// ---------------------------------------------------------------------------
// env override — mirrors paths.py::test_asi_home_env_override (conceptual)
// ---------------------------------------------------------------------------

func TestHome_envOverride(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	t.Cleanup(func() { _ = os.Setenv("ASI_HOME", orig) })

	tmp := t.TempDir()
	_ = os.Setenv("ASI_HOME", tmp)

	if got := Home(); got != tmp {
		t.Fatalf("expected %s, got %s", tmp, got)
	}
}

func TestHome_defaultsToAsi(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	t.Cleanup(func() { _ = os.Setenv("ASI_HOME", orig) })
	_ = os.Unsetenv("ASI_HOME")

	home := Home()
	if !filepath.IsAbs(home) {
		t.Fatalf("expected absolute path, got %s", home)
	}
	if filepath.Base(home) != ".asi" {
		t.Fatalf("expected base .asi, got %s", filepath.Base(home))
	}
}

// ---------------------------------------------------------------------------
// derived paths — mirrors paths.py::test_schedules_dir, test_state_dir,
// test_logs_dir, test_config_path (conceptual: verify path structure)
// ---------------------------------------------------------------------------

func TestDerivedPaths(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	t.Cleanup(func() { _ = os.Setenv("ASI_HOME", orig) })

	tmp := t.TempDir()
	_ = os.Setenv("ASI_HOME", tmp)

	if got := SchedulesDir(); got != filepath.Join(tmp, "schedules") {
		t.Fatalf("SchedulesDir: expected %s, got %s", filepath.Join(tmp, "schedules"), got)
	}
	if got := StateDir(); got != filepath.Join(tmp, "state") {
		t.Fatalf("StateDir: expected %s, got %s", filepath.Join(tmp, "state"), got)
	}
	if got := LogsDir(); got != filepath.Join(tmp, "logs") {
		t.Fatalf("LogsDir: expected %s, got %s", filepath.Join(tmp, "logs"), got)
	}
	if got := ConfigPath(); got != filepath.Join(tmp, "config.json") {
		t.Fatalf("ConfigPath: expected %s, got %s", filepath.Join(tmp, "config.json"), got)
	}
}

// ---------------------------------------------------------------------------
// legacy store migration — mirrors paths.py::test_migrate_legacy_store_copies_files
// and test_migrate_legacy_store_is_idempotent
// ---------------------------------------------------------------------------

func TestMigrateLegacyStore_copiesFiles(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	origStore := os.Getenv("BEB_SCHEDULE_STORE")
	t.Cleanup(func() {
		_ = os.Setenv("ASI_HOME", orig)
		_ = os.Setenv("BEB_SCHEDULE_STORE", origStore)
	})

	tmp := t.TempDir()
	_ = os.Setenv("ASI_HOME", filepath.Join(tmp, "asi"))

	legacyDir := filepath.Join(tmp, "legacy", "schedules")
	_ = os.MkdirAll(legacyDir, 0o755)

	// Write a definition file to the legacy store.
	defPath := filepath.Join(legacyDir, "daily-cleanup.json")
	defContent := `{"id": "daily-cleanup", "name": "Daily Cleanup"}`
	_ = os.WriteFile(defPath, []byte(defContent), 0o644)

	// Point legacy store at our temp dir.
	_ = os.Setenv("BEB_SCHEDULE_STORE", legacyDir)

	err := MigrateLegacyStore()
	if err != nil {
		t.Fatalf("MigrateLegacyStore returned err: %v", err)
	}

	// Verify the file was copied.
	newStore := SchedulesDir()
	copiedPath := filepath.Join(newStore, "daily-cleanup.json")
	copiedData, err := os.ReadFile(copiedPath)
	if err != nil {
		t.Fatalf("expected copied file at %s: %v", copiedPath, err)
	}
	if string(copiedData) != defContent {
		t.Fatalf("expected %s, got %s", defContent, string(copiedData))
	}
}

func TestMigrateLegacyStore_isIdempotent(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	origStore := os.Getenv("BEB_SCHEDULE_STORE")
	t.Cleanup(func() {
		_ = os.Setenv("ASI_HOME", orig)
		_ = os.Setenv("BEB_SCHEDULE_STORE", origStore)
	})

	tmp := t.TempDir()
	_ = os.Setenv("ASI_HOME", filepath.Join(tmp, "asi"))

	legacyDir := filepath.Join(tmp, "legacy", "schedules")
	_ = os.MkdirAll(legacyDir, 0o755)

	defPath := filepath.Join(legacyDir, "weekly-report.json")
	_ = os.WriteFile(defPath, []byte(`{"id": "weekly-report"}`), 0o644)

	_ = os.Setenv("BEB_SCHEDULE_STORE", legacyDir)

	// First migration.
	err := MigrateLegacyStore()
	if err != nil {
		t.Fatalf("first MigrateLegacyStore returned err: %v", err)
	}

	// Second migration — should not overwrite existing file.
	err = MigrateLegacyStore()
	if err != nil {
		t.Fatalf("second MigrateLegacyStore returned err: %v", err)
	}

	// Verify the file is still there with original content.
	newStore := SchedulesDir()
	copiedPath := filepath.Join(newStore, "weekly-report.json")
	copiedData, err := os.ReadFile(copiedPath)
	if err != nil {
		t.Fatalf("expected copied file at %s: %v", copiedPath, err)
	}
	if string(copiedData) != `{"id": "weekly-report"}` {
		t.Fatalf("expected original content, got %s", string(copiedData))
	}
}

func TestMigrateLegacyStore_skipsNonJson(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	origStore := os.Getenv("BEB_SCHEDULE_STORE")
	t.Cleanup(func() {
		_ = os.Setenv("ASI_HOME", orig)
		_ = os.Setenv("BEB_SCHEDULE_STORE", origStore)
	})

	tmp := t.TempDir()
	_ = os.Setenv("ASI_HOME", filepath.Join(tmp, "asi"))

	legacyDir := filepath.Join(tmp, "legacy", "schedules")
	_ = os.MkdirAll(legacyDir, 0o755)

	// Write a non-JSON file.
	nonJsonPath := filepath.Join(legacyDir, "readme.txt")
	_ = os.WriteFile(nonJsonPath, []byte("not json"), 0o644)

	_ = os.Setenv("BEB_SCHEDULE_STORE", legacyDir)

	err := MigrateLegacyStore()
	if err != nil {
		t.Fatalf("MigrateLegacyStore returned err: %v", err)
	}

	// Verify no non-JSON files were copied.
	newStore := SchedulesDir()
	entries, _ := os.ReadDir(newStore)
	for _, e := range entries {
		if e.Name() == "readme.txt" {
			t.Fatal("non-JSON files should not be copied")
		}
	}
}

func TestMigrateLegacyStore_noLegacyDir(t *testing.T) {
	orig := os.Getenv("ASI_HOME")
	origStore := os.Getenv("BEB_SCHEDULE_STORE")
	t.Cleanup(func() {
		_ = os.Setenv("ASI_HOME", orig)
		_ = os.Setenv("BEB_SCHEDULE_STORE", origStore)
	})

	tmp := t.TempDir()
	_ = os.Setenv("ASI_HOME", filepath.Join(tmp, "asi"))
	_ = os.Setenv("BEB_SCHEDULE_STORE", filepath.Join(tmp, "nonexistent"))

	err := MigrateLegacyStore()
	if err != nil {
		t.Fatalf("MigrateLegacyStore should return nil when legacy dir absent: %v", err)
	}
}
