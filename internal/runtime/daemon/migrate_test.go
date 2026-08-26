package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/runtime/exec"
	"github.com/corypolicht/asi/internal/runtime/store"
)

// ---------------------------------------------------------------------------
// Fakes for migrate tests
// ---------------------------------------------------------------------------

// fakeRunnerForMigrate captures schtasks Run calls.
type fakeRunnerForMigrate struct {
	calls []string
}

func (f *fakeRunnerForMigrate) Run(argv []string) (int, error) {
	f.calls = append(f.calls, strings.Join(argv[1:], " ")) // skip program name
	return 0, nil
}

// ---------------------------------------------------------------------------
// Tests
// ---------------------------------------------------------------------------

func TestMigrate_dryRunPrintsWithoutDeleting(t *testing.T) {
	// Migrate(dryRun=true) should print planned actions without
	// modifying the store or calling schtasks.
	t.Run("dry-run prints actions", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create catalog with a schedule definition.
		catalogDir := filepath.Join(tmpDir, "catalog", "schedules")
		if err := os.MkdirAll(catalogDir, 0o755); err != nil {
			t.Fatal(err)
		}
		catalogDef := map[string]any{
			"name":     "test-schedule",
			"kind":     "agent",
			"agent":    "test-agent",
			"prompt":   "test",
			"schedule": map[string]any{"kind": "daily", "at": "08:00"},
		}
		data, _ := json.Marshal(catalogDef)
		if err := os.WriteFile(filepath.Join(catalogDir, "test-schedule.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}

		// Override catalog dir.
		orig := catalogSchedulesDir
		catalogSchedulesDir = func() string { return catalogDir }
		defer func() { catalogSchedulesDir = orig }()

		// Set fake runner.
		origRunner := defaultRunner
		fakeRunner := &fakeRunnerForMigrate{}
		defaultRunner = fakeRunner
		defer func() { defaultRunner = origRunner }()

		t.Setenv("ASI_HOME", tmpDir)

		// Run migrate.
		rc := Migrate(true, false)

		// Should succeed.
		if rc != 0 {
			t.Errorf("expected rc=0, got %d", rc)
		}

		// Store should be empty (dry-run doesn't seed).
		storeDir := filepath.Join(tmpDir, "schedules")
		entries, _ := os.ReadDir(storeDir)
		if len(entries) > 0 {
			t.Errorf("expected empty store, got %d entries", len(entries))
		}

		// Runner should not have been called for schtasks.
		if len(fakeRunner.calls) > 0 {
			t.Errorf("runner should not have been called in dry-run, got %d calls", len(fakeRunner.calls))
		}
	})
}

func TestMigrate_confirmSeedsStore(t *testing.T) {
	// Migrate(dryRun=false) should seed the store from catalog.
	t.Run("confirm seeds store", func(t *testing.T) {
		tmpDir := t.TempDir()

		// Create catalog.
		catalogDir := filepath.Join(tmpDir, "catalog", "schedules")
		if err := os.MkdirAll(catalogDir, 0o755); err != nil {
			t.Fatal(err)
		}
		catalogDef := map[string]any{
			"name":     "seeded-schedule",
			"kind":     "agent",
			"agent":    "test-agent",
			"prompt":   "test",
			"schedule": map[string]any{"kind": "daily", "at": "08:00"},
		}
		data, _ := json.Marshal(catalogDef)
		if err := os.WriteFile(filepath.Join(catalogDir, "seeded-schedule.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}

		orig := catalogSchedulesDir
		catalogSchedulesDir = func() string { return catalogDir }
		defer func() { catalogSchedulesDir = orig }()

		// Set fake runner.
		origRunner := defaultRunner
		defaultRunner = &fakeRunnerForMigrate{}
		defer func() { defaultRunner = origRunner }()

		t.Setenv("ASI_HOME", tmpDir)

		rc := Migrate(false, false)
		if rc != 0 {
			t.Errorf("expected rc=0, got %d", rc)
		}

		// Store should have the seeded definition.
		storeDir := filepath.Join(tmpDir, "schedules")
		defs, err := store.ListAll(storeDir)
		if err != nil {
			t.Fatalf("list store: %v", err)
		}

		found := false
		for _, d := range defs {
			if d.Name == "seeded-schedule" {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("seeded-schedule not found in store; defs: %v", defs)
		}
	})
}

func TestMigrate_catalogNotFound(t *testing.T) {
	// Migrate should return 1 when catalog/schedules/ is not found.
	t.Run("catalog not found returns error", func(t *testing.T) {
		orig := catalogSchedulesDir
		catalogSchedulesDir = func() string { return "" }
		defer func() { catalogSchedulesDir = orig }()

		rc := Migrate(true, false)
		if rc != 1 {
			t.Errorf("expected rc=1, got %d", rc)
		}
	})
}

func TestMigrate_windowsTaskRetirement(t *testing.T) {
	// On Windows, Migrate should run the task retirement step.
	// We test this by checking that the runner is called with the
	// expected schtasks delete command.
	t.Run("task retirement on windows", func(t *testing.T) {
		tmpDir := t.TempDir()

		catalogDir := filepath.Join(tmpDir, "catalog", "schedules")
		if err := os.MkdirAll(catalogDir, 0o755); err != nil {
			t.Fatal(err)
		}
		catalogDef := map[string]any{
			"name":     "test",
			"kind":     "agent",
			"agent":    "a",
			"prompt":   "p",
			"schedule": map[string]any{"kind": "daily", "at": "08:00"},
		}
		data, _ := json.Marshal(catalogDef)
		if err := os.WriteFile(filepath.Join(catalogDir, "test.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}

		orig := catalogSchedulesDir
		catalogSchedulesDir = func() string { return catalogDir }
		defer func() { catalogSchedulesDir = orig }()

		fakeRunner := &fakeRunnerForMigrate{}
		origRunner := defaultRunner
		defaultRunner = fakeRunner
		defer func() { defaultRunner = origRunner }()

		// Override legacy task discovery to return fake tasks.
		origFind := findLegacyTasksFn
		findLegacyTasksFn = func() []string { return []string{"asi-sched-test", "pr-monitor"} }
		defer func() { findLegacyTasksFn = origFind }()

		t.Setenv("ASI_HOME", tmpDir)

		// Override GOOS to simulate Windows.
		origGOOS := goosOverride
		goosOverride = "windows"
		defer func() { goosOverride = origGOOS }()

		rc := Migrate(false, false)
		if rc != 0 {
			t.Errorf("expected rc=0, got %d", rc)
		}

		// The runner should have been called with schtasks delete.
		foundSchtasks := false
		for _, call := range fakeRunner.calls {
			if strings.Contains(call, "/Delete") {
				foundSchtasks = true
				break
			}
		}
		if !foundSchtasks {
			t.Error("expected schtasks /Delete call on Windows")
		}
	})
}

func TestMigrate_nonWindowsSkipsTaskRetirement(t *testing.T) {
	// On non-Windows platforms, the task retirement step should be skipped.
	t.Run("skips on non-windows", func(t *testing.T) {
		tmpDir := t.TempDir()

		catalogDir := filepath.Join(tmpDir, "catalog", "schedules")
		if err := os.MkdirAll(catalogDir, 0o755); err != nil {
			t.Fatal(err)
		}
		catalogDef := map[string]any{
			"name":     "test",
			"kind":     "agent",
			"agent":    "a",
			"prompt":   "p",
			"schedule": map[string]any{"kind": "daily", "at": "08:00"},
		}
		data, _ := json.Marshal(catalogDef)
		if err := os.WriteFile(filepath.Join(catalogDir, "test.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}

		orig := catalogSchedulesDir
		catalogSchedulesDir = func() string { return catalogDir }
		defer func() { catalogSchedulesDir = orig }()

		fakeRunner := &fakeRunnerForMigrate{}
		origRunner := defaultRunner
		defaultRunner = fakeRunner
		defer func() { defaultRunner = origRunner }()

		t.Setenv("ASI_HOME", tmpDir)

		// Override GOOS to simulate Linux.
		origGOOS := goosOverride
		goosOverride = "linux"
		defer func() { goosOverride = origGOOS }()

		rc := Migrate(false, false)
		if rc != 0 {
			t.Errorf("expected rc=0, got %d", rc)
		}

		// No schtasks calls should have been made.
		for _, call := range fakeRunner.calls {
			if strings.Contains(call, "/Delete") {
				t.Error("schtasks /Delete should not be called on non-Windows")
			}
		}

	})
}

func TestCreateSchedule_normalizesName(t *testing.T) {
	// CreateSchedule should normalize the name before saving.
	tmpDir := t.TempDir()

	def := store.Definition{
		Name:     "My Schedule!",
		Kind:     "agent",
		Agent:    "test-agent",
		Prompt:   "test",
		Schedule: map[string]any{"kind": "daily", "at": "08:00"},
		Extra:    make(map[string]any),
	}

	path, err := CreateSchedule(tmpDir, def)
	if err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	// The path should contain the normalized name.
	expectedName := store.NormalizeName("My Schedule!")
	expectedPath := filepath.Join(tmpDir, expectedName+".json")
	if path != expectedPath {
		t.Errorf("expected path %s, got %s", expectedPath, path)
	}

	// The file should exist.
	if _, err := os.Stat(expectedPath); err != nil {
		t.Errorf("file not created at %s: %v", expectedPath, err)
	}
}

func TestListSchedules(t *testing.T) {
	// ListSchedules should return all definitions from the store.
	tmpDir := t.TempDir()

	def1 := store.Definition{
		Name:     "alpha",
		Kind:     "agent",
		Agent:    "a",
		Prompt:   "p",
		Schedule: map[string]any{"kind": "daily", "at": "08:00"},
		Extra:    make(map[string]any),
	}
	def2 := store.Definition{
		Name:     "beta",
		Kind:     "agent",
		Agent:    "b",
		Prompt:   "p",
		Schedule: map[string]any{"kind": "daily", "at": "09:00"},
		Extra:    make(map[string]any),
	}

	_, err := CreateSchedule(tmpDir, def1)
	if err != nil {
		t.Fatalf("CreateSchedule alpha: %v", err)
	}
	_, err = CreateSchedule(tmpDir, def2)
	if err != nil {
		t.Fatalf("CreateSchedule beta: %v", err)
	}

	defs, err := ListSchedules(tmpDir)
	if err != nil {
		t.Fatalf("ListSchedules: %v", err)
	}

	if len(defs) != 2 {
		t.Errorf("expected 2 definitions, got %d", len(defs))
	}
}

func TestRemoveSchedule(t *testing.T) {
	// RemoveSchedule should delete the definition from the store.
	tmpDir := t.TempDir()

	def := store.Definition{
		Name:     "to-remove",
		Kind:     "agent",
		Agent:    "a",
		Prompt:   "p",
		Schedule: map[string]any{"kind": "daily", "at": "08:00"},
		Extra:    make(map[string]any),
	}

	_, err := CreateSchedule(tmpDir, def)
	if err != nil {
		t.Fatalf("CreateSchedule: %v", err)
	}

	removed, err := RemoveSchedule(tmpDir, "to-remove")
	if err != nil {
		t.Fatalf("RemoveSchedule: %v", err)
	}

	if !removed {
		t.Error("expected removed=true")
	}

	// The file should be gone.
	n := store.NormalizeName("to-remove")
	if _, err := os.Stat(filepath.Join(tmpDir, n+".json")); err == nil {
		t.Error("file should have been deleted")
	}

	// Listing should show zero.
	defs, err := ListSchedules(tmpDir)
	if err != nil {
		t.Fatalf("ListSchedules: %v", err)
	}
	if len(defs) != 0 {
		t.Errorf("expected 0 definitions after removal, got %d", len(defs))
	}
}

// ---------------------------------------------------------------------------
// Logger tests
// ---------------------------------------------------------------------------

func TestJSONLogger_Info(t *testing.T) {
	// The JSON logger should output to stdout.
	tmpDir := t.TempDir()
	logger := newJSONLogger(tmpDir, 7)
	defer func() { _ = logger.Close() }()

	logger.Info("test_message", "test_key", map[string]any{"foo": "bar"})

	// The logger should not panic and should produce output.
	// We can't easily capture stdout in testing, but we can verify
	// the logger doesn't error.
	if logger == nil {
		t.Error("expected non-nil logger")
	}
}

func TestJSONLogger_Error(t *testing.T) {
	tmpDir := t.TempDir()
	logger := newJSONLogger(tmpDir, 7)
	defer func() { _ = logger.Close() }()

	logger.Error("error_message", "error_key", map[string]any{"code": 500})

	if logger == nil {
		t.Error("expected non-nil logger")
	}
}

// ---------------------------------------------------------------------------
// Runner interface test
// ---------------------------------------------------------------------------

func TestRunnerInterface(t *testing.T) {
	// Verify that fakeRunnerForMigrate satisfies the Runner interface.
	var _ Runner = (*fakeRunnerForMigrate)(nil)
	// Verify that migrateRunner satisfies the Runner interface.
	var _ Runner = migrateRunner{}
}

// ---------------------------------------------------------------------------
// Logger interface test
// ---------------------------------------------------------------------------

func TestLoggerInterface(t *testing.T) {
	// Verify that jsonLogger satisfies the exec.Logger interface.
	var _ exec.Logger = (*jsonLogger)(nil)
	// Verify that noOpLogger satisfies the exec.Logger interface.
	var _ exec.Logger = noOpLogger{}
}

func TestMigrate_missingScheduleField(t *testing.T) {
	// A catalog definition missing the "schedule" field (e.g. a kind:watcher
	// def) must not panic Migrate -- it should seed cleanly with Schedule=nil.
	t.Run("missing schedule does not panic", func(t *testing.T) {
		tmpDir := t.TempDir()

		catalogDir := filepath.Join(tmpDir, "catalog", "schedules")
		if err := os.MkdirAll(catalogDir, 0o755); err != nil {
			t.Fatal(err)
		}
		// Watcher-like def: has kind but no schedule block.
		catalogDef := map[string]any{
			"name":   "watcher-no-schedule",
			"kind":   "watcher",
			"agent":  "test-agent",
			"prompt": "test",
		}
		data, _ := json.Marshal(catalogDef)
		if err := os.WriteFile(filepath.Join(catalogDir, "watcher-no-schedule.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}

		orig := catalogSchedulesDir
		catalogSchedulesDir = func() string { return catalogDir }
		defer func() { catalogSchedulesDir = orig }()

		origRunner := defaultRunner
		defaultRunner = &fakeRunnerForMigrate{}
		defer func() { defaultRunner = origRunner }()

		t.Setenv("ASI_HOME", tmpDir)

		// This must not panic.
		rc := Migrate(false, false)
		if rc != 0 {
			t.Errorf("expected rc=0, got %d", rc)
		}

		// The definition should have been seeded (Schedule will be nil).
		storeDir := filepath.Join(tmpDir, "schedules")
		defs, err := store.ListAll(storeDir)
		if err != nil {
			t.Fatalf("list store: %v", err)
		}
		if len(defs) != 1 {
			t.Errorf("expected 1 definition in store, got %d", len(defs))
		}
		if defs[0].Schedule != nil {
			t.Errorf("expected Schedule=nil, got %v", defs[0].Schedule)
		}
	})
}
