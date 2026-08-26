package schedule

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRegistrar records Register/Unregister calls for test assertions.
type fakeRegistrar struct {
	RegisterCalls   int
	UnregisterCalls int
	RegisterRC      int
	UnregisterRC    int
}

func (f *fakeRegistrar) Register() int {
	f.RegisterCalls++
	return f.RegisterRC
}

func (f *fakeRegistrar) Unregister() int {
	f.UnregisterCalls++
	return f.UnregisterRC
}

// buildTestCatalog creates a minimal catalog tree with schedules for testing.
// Returns the catalog directory path.
func buildTestCatalog(t *testing.T) (catalogDir, storeDir string) {
	t.Helper()

	tmp := t.TempDir()
	catalogDir = filepath.Join(tmp, "catalog")
	storeDir = filepath.Join(tmp, "store")

	schedDir := filepath.Join(catalogDir, "schedules")
	if err := os.MkdirAll(schedDir, 0o755); err != nil {
		t.Fatalf("create schedules dir: %v", err)
	}

	// Daily schedule.
	daily := map[string]any{
		"name":        "daily-obsidian-sync-quick-commit",
		"agent":       "qwen-35b-workhorse",
		"prompt":      "run /quick-commit in the obsidian-sync repo and push",
		"schedule":    map[string]any{"kind": "daily", "at": "17:00"},
		"plannerUsed": false,
	}
	dailyData, err := json.MarshalIndent(daily, "", "  ")
	if err != nil {
		t.Fatalf("marshal daily: %v", err)
	}
	if err := os.WriteFile(filepath.Join(schedDir, "daily-obsidian-sync-quick-commit.json"), dailyData, 0o644); err != nil {
		t.Fatalf("write daily: %v", err)
	}

	// Interval schedule.
	interval := map[string]any{
		"name":        "every-2hr-pr-review",
		"agent":       "qwen-35b-workhorse",
		"prompt":      "review open pull requests on gitea.example",
		"schedule":    map[string]any{"kind": "interval", "interval_minutes": 120, "start_hour": 6, "end_hour": 22},
		"plannerUsed": false,
	}
	intervalData, err := json.MarshalIndent(interval, "", "  ")
	if err != nil {
		t.Fatalf("marshal interval: %v", err)
	}
	if err := os.WriteFile(filepath.Join(schedDir, "every-2hr-pr-review.json"), intervalData, 0o644); err != nil {
		t.Fatalf("write interval: %v", err)
	}

	// Registry file.
	registry := []map[string]any{
		{
			"id":             "daily-obsidian-sync-quick-commit",
			"displayName":    "Daily Obsidian Sync Quick-Commit",
			"description":    "Runs /quick-commit at 17:00 daily.",
			"agent":          "qwen-35b-workhorse",
			"projectDomains": []string{"obsidian-sync", "vault"},
		},
		{
			"id":             "every-2hr-pr-review",
			"displayName":    "Every-2hr PR Review",
			"description":    "Reviews open PRs every 2 hours (06:00-22:00).",
			"agent":          "qwen-35b-workhorse",
			"projectDomains": []string{"all"},
		},
	}
	regData, err := json.MarshalIndent(registry, "", "  ")
	if err != nil {
		t.Fatalf("marshal registry: %v", err)
	}
	if err := os.WriteFile(filepath.Join(catalogDir, "schedules.json"), regData, 0o644); err != nil {
		t.Fatalf("write registry: %v", err)
	}

	return catalogDir, storeDir
}

func TestCanonicalStoreDir(t *testing.T) {
	// CanonicalStoreDir delegates to store.DefaultStoreDir().
	// Verify it returns a non-empty path.
	dir := CanonicalStoreDir()
	if dir == "" {
		t.Fatal("CanonicalStoreDir returned empty string")
	}
	// Should end with ".asi/schedules" or have "schedules" in path.
	if !strings.Contains(dir, "schedules") {
		t.Errorf("CanonicalStoreDir = %q, want path containing 'schedules'", dir)
	}
}

func TestInstallCatalogSchedules(t *testing.T) {
	t.Run("registrar is called on non-dry-run install", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		reg := &fakeRegistrar{}
		entries, err := InstallCatalogSchedules(cat, store, false, reg, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}
		if reg.RegisterCalls != 1 {
			t.Errorf("Register() called %d times, want 1", reg.RegisterCalls)
		}
	})

	t.Run("registrar is skipped when nil", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		entries, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}
	})

	t.Run("registrar is skipped on dry-run", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		reg := &fakeRegistrar{}
		entries, err := InstallCatalogSchedules(cat, store, true, reg, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}
		if reg.RegisterCalls != 0 {
			t.Errorf("Register() called %d times on dry-run, want 0", reg.RegisterCalls)
		}
	})

	t.Run("registrar warning on nonzero rc", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		reg := &fakeRegistrar{RegisterRC: 1}
		entries, err := InstallCatalogSchedules(cat, store, false, reg, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}
		// Entries still returned despite nonzero rc (mirrors Python behavior).
	})

	t.Run("writes store files", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		entries, err := InstallCatalogSchedules(cat, store, false, &fakeRegistrar{}, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}

		ids := map[string]bool{"daily-obsidian-sync-quick-commit": false, "every-2hr-pr-review": false}
		for _, e := range entries {
			if ids[e.ID] {
				t.Errorf("duplicate id: %s", e.ID)
			}
			ids[e.ID] = true
		}
	})

	t.Run("filter restricts to named ids", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		entries, err := InstallCatalogSchedules(cat, store, false, &fakeRegistrar{}, []string{"daily-obsidian-sync-quick-commit"})
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("got %d entries, want 1", len(entries))
		}
		if entries[0].ID != "daily-obsidian-sync-quick-commit" {
			t.Errorf("id = %s, want daily-obsidian-sync-quick-commit", entries[0].ID)
		}
	})

	t.Run("dry run writes no files", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		entries, err := InstallCatalogSchedules(cat, store, true, &fakeRegistrar{}, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if len(entries) != 2 {
			t.Fatalf("got %d entries, want 2", len(entries))
		}

		// No files should have been written.
		files, err := os.ReadDir(store)
		if err != nil {
			if os.IsNotExist(err) {
				// Directory not created during dry run — that's correct.
			} else {
				t.Fatalf("ReadDir store: %v", err)
			}
		} else if len(files) != 0 {
			t.Errorf("got %d files in store, want 0", len(files))
		}
	})

	t.Run("missing schedules dir returns nil", func(t *testing.T) {
		cat := t.TempDir()
		// No schedules/ subdir.

		entries, err := InstallCatalogSchedules(cat, t.TempDir(), false, &fakeRegistrar{}, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}
		if entries != nil {
			t.Errorf("got %d entries, want nil", len(entries))
		}
	})
}

func TestUninstallCatalogSchedules(t *testing.T) {
	t.Run("unregisters when store is empty", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		// Install to create store files.
		entries, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}

		reg := &fakeRegistrar{}
		removed, err := UninstallCatalogSchedules(store, entries, false, reg)
		if err != nil {
			t.Fatalf("UninstallCatalogSchedules: %v", err)
		}
		if len(removed) != 2 {
			t.Fatalf("got %d removed, want 2", len(removed))
		}
		if reg.UnregisterCalls != 1 {
			t.Errorf("Unregister() called %d times, want 1", reg.UnregisterCalls)
		}
	})

	t.Run("skips unregister when nil registrar", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		entries, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}

		removed, err := UninstallCatalogSchedules(store, entries, false, nil)
		if err != nil {
			t.Fatalf("UninstallCatalogSchedules: %v", err)
		}
		if len(removed) != 2 {
			t.Fatalf("got %d removed, want 2", len(removed))
		}
	})

	t.Run("removes files", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		// Install first.
		_, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}

		// Re-install to get manifest entries.
		entries, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}

		removed, err := UninstallCatalogSchedules(store, entries, false, nil)
		if err != nil {
			t.Fatalf("UninstallCatalogSchedules: %v", err)
		}
		if len(removed) != 2 {
			t.Fatalf("got %d removed, want 2", len(removed))
		}

		// No files should remain.
		files, err := os.ReadDir(store)
		if err != nil {
			t.Fatalf("ReadDir store: %v", err)
		}
		if len(files) != 0 {
			t.Errorf("got %d files in store, want 0", len(files))
		}
	})

	t.Run("dry run removes nothing", func(t *testing.T) {
		cat, store := buildTestCatalog(t)

		_, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}

		entries, err := InstallCatalogSchedules(cat, store, false, nil, nil)
		if err != nil {
			t.Fatalf("InstallCatalogSchedules: %v", err)
		}

		removed, err := UninstallCatalogSchedules(store, entries, true, nil)
		if err != nil {
			t.Fatalf("UninstallCatalogSchedules: %v", err)
		}
		if len(removed) != 2 {
			t.Fatalf("got %d removed, want 2", len(removed))
		}

		// Files should still exist.
		files, err := os.ReadDir(store)
		if err != nil {
			t.Fatalf("ReadDir store: %v", err)
		}
		if len(files) != 2 {
			t.Errorf("got %d files in store, want 2", len(files))
		}
	})

	t.Run("skips non-schedule entries", func(t *testing.T) {
		store := t.TempDir()

		entries := []ScheduleEntry{
			{Type: "agent", ID: "some-agent"},
			{Type: "skill", ID: "some-skill"},
		}

		removed, err := UninstallCatalogSchedules(store, entries, false, nil)
		if err != nil {
			t.Fatalf("UninstallCatalogSchedules: %v", err)
		}
		if len(removed) != 0 {
			t.Errorf("got %d removed, want 0", len(removed))
		}
	})
}

func TestCascadePruneSchedules(t *testing.T) {
	// buildCascadeSetup creates a catalog + store tree where:
	// - catalog has schedule "full-dep" (agent=agent-a) and
	//   "partial-dep" (agent=agent-a, depends on agent-b).
	// - store has both schedule files installed.
	// Returns (catalogDir, storeDir).
	buildCascadeSetup := func(t *testing.T) (catalogDir, storeDir string) {
		t.Helper()
		tmp := t.TempDir()
		cat := filepath.Join(tmp, "catalog")
		store := filepath.Join(tmp, "store")

		schedDir := filepath.Join(cat, "schedules")
		if err := os.MkdirAll(schedDir, 0o755); err != nil {
			t.Fatal(err)
		}

		// Both schedule bodies.
		agentSched := map[string]any{
			"name":     "full-dep",
			"agent":    "agent-a",
			"schedule": map[string]any{"kind": "daily", "at": "06:00"},
		}
		bData, _ := json.MarshalIndent(agentSched, "", "  ")
		if err := os.WriteFile(filepath.Join(schedDir, "full-dep.json"), bData, 0o644); err != nil {
			t.Fatal(err)
		}

		partialSched := map[string]any{
			"name":     "partial-dep",
			"agent":    "agent-b",
			"schedule": map[string]any{"kind": "daily", "at": "08:00"},
		}
		pData, _ := json.MarshalIndent(partialSched, "", "  ")
		if err := os.WriteFile(filepath.Join(schedDir, "partial-dep.json"), pData, 0o644); err != nil {
			t.Fatal(err)
		}

		// Registry: both schedules present, agent-a is a real agent.
		reg := []map[string]any{
			{"id": "full-dep", "displayName": "Full Dep", "agent": "agent-a", "projectDomains": []string{"a"}},
			{"id": "partial-dep", "displayName": "Partial Dep", "agent": "agent-b", "projectDomains": []string{"b"}},
		}
		rData, _ := json.MarshalIndent(reg, "", "  ")
		if err := os.WriteFile(filepath.Join(cat, "schedules.json"), rData, 0o644); err != nil {
			t.Fatal(err)
		}

		// Create store files to simulate installed schedules.
		if err := os.MkdirAll(store, 0o755); err != nil {
			t.Fatal(err)
		}
		fullPath := filepath.Join(store, "full-dep.json")
		partialPath := filepath.Join(store, "partial-dep.json")
		for _, p := range []string{fullPath, partialPath} {
			if err := os.WriteFile(p, []byte(`{"name":"x"}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		return cat, store
	}

	t.Run("sole dep pruned triggers cascade", func(t *testing.T) {
		cat, store := buildCascadeSetup(t)
		prunedAssets := map[string]bool{"agent|agent-a": true}

		reg := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, false, reg)
		if cascaded != 1 {
			t.Fatalf("cascaded = %d; want 1", cascaded)
		}
		if _, err := os.Stat(filepath.Join(store, "full-dep.json")); !os.IsNotExist(err) {
			t.Fatal("full-dep should be removed")
		}
		if _, err := os.Stat(filepath.Join(store, "partial-dep.json")); err != nil {
			t.Fatal("partial-dep should still exist")
		}
	})

	t.Run("one pruned + one surviving dep means no cascade", func(t *testing.T) {
		cat, store := buildCascadeSetup(t)
		// Only agent-b is pruned, but partial-dep's agent is agent-b.
		// full-dep references agent-a which is NOT pruned.
		// So partial-dep SHOULD cascade (its sole dep is pruned), and full-dep should NOT.
		prunedAssets := map[string]bool{"agent|agent-b": true}

		reg := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, false, reg)
		if cascaded != 1 {
			t.Fatalf("cascaded = %d; want 1", cascaded)
		}
		if _, err := os.Stat(filepath.Join(store, "partial-dep.json")); !os.IsNotExist(err) {
			t.Fatal("partial-dep should be removed (its sole dep is pruned)")
		}
		if _, err := os.Stat(filepath.Join(store, "full-dep.json")); err != nil {
			t.Fatal("full-dep should still exist (agent-a not pruned)")
		}
	})

	t.Run("dry-run reports but does not remove", func(t *testing.T) {
		cat, store := buildCascadeSetup(t)
		prunedAssets := map[string]bool{"agent|agent-a": true}

		reg := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, true, reg)
		if cascaded != 1 {
			t.Fatalf("cascaded = %d; want 1", cascaded)
		}
		// Files should still exist.
		if _, err := os.Stat(filepath.Join(store, "full-dep.json")); err != nil {
			t.Fatal("full-dep should still exist in dry-run")
		}
		if _, err := os.Stat(filepath.Join(store, "partial-dep.json")); err != nil {
			t.Fatal("partial-dep should still exist in dry-run")
		}
	})

	t.Run("schedule with no deps is untouched", func(t *testing.T) {
		cat, store := buildCascadeSetup(t)
		// Empty prunedAssets — nothing to cascade.
		prunedAssets := map[string]bool{}

		reg := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, false, reg)
		if cascaded != 0 {
			t.Fatalf("cascaded = %d; want 0", cascaded)
		}
		if _, err := os.Stat(filepath.Join(store, "full-dep.json")); err != nil {
			t.Fatal("full-dep should not be removed")
		}
	})

	// Regression guard. An earlier implementation cascade-pruned any store
	// entry with no catalog counterpart. That is silent data loss: the store is
	// shared with watcher triggers and hand-created schedules, and the install
	// manifest does not track schedules, so "absent from the catalog" cannot be
	// distinguished from "never came from the catalog". On the real machine that
	// rule would have deleted every-2hr-pr-review and periodic-insight, neither
	// of which is in catalog/schedules.json.
	t.Run("schedule absent from catalog survives", func(t *testing.T) {
		// Same setup but remove "full-dep" from the catalog.
		tmp := t.TempDir()
		cat := filepath.Join(tmp, "catalog")
		store := filepath.Join(tmp, "store")

		schedDir := filepath.Join(cat, "schedules")
		if err := os.MkdirAll(schedDir, 0o755); err != nil {
			t.Fatal(err)
		}

		// Only partial-dep in catalog (full-dep was deleted).
		partialSched := map[string]any{
			"name":     "partial-dep",
			"agent":    "agent-b",
			"schedule": map[string]any{"kind": "daily", "at": "08:00"},
		}
		pData, _ := json.MarshalIndent(partialSched, "", "  ")
		if err := os.WriteFile(filepath.Join(schedDir, "partial-dep.json"), pData, 0o644); err != nil {
			t.Fatal(err)
		}

		reg := []map[string]any{
			{"id": "partial-dep", "displayName": "Partial Dep", "agent": "agent-b", "projectDomains": []string{"b"}},
		}
		rData, _ := json.MarshalIndent(reg, "", "  ")
		if err := os.WriteFile(filepath.Join(cat, "schedules.json"), rData, 0o644); err != nil {
			t.Fatal(err)
		}

		if err := os.MkdirAll(store, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"full-dep.json", "partial-dep.json"} {
			if err := os.WriteFile(filepath.Join(store, name), []byte(`{"name":"x"}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}

		// Nothing is being pruned. full-dep has no catalog counterpart, which
		// makes it indistinguishable from a user-created schedule — it must be
		// left strictly alone.
		prunedAssets := map[string]bool{}
		registrar := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, false, registrar)
		if cascaded != 0 {
			t.Fatalf("cascaded = %d; want 0 — a non-catalog schedule must never be cascade-pruned", cascaded)
		}
		if _, err := os.Stat(filepath.Join(store, "full-dep.json")); err != nil {
			t.Fatal("full-dep is absent from the catalog and must survive: it may be user-created or a watcher trigger")
		}
		if _, err := os.Stat(filepath.Join(store, "partial-dep.json")); err != nil {
			t.Fatal("partial-dep should still exist")
		}
	})

	// A non-catalog schedule must survive even when unrelated assets ARE being
	// pruned — the earlier bug fired on any --prune run, not just empty ones.
	t.Run("non-catalog schedule survives an active prune", func(t *testing.T) {
		cat, store := buildCascadeSetup(t)

		// Add a store-only schedule with no catalog entry, as `asi watch
		// create` or a hand-rolled schedule would produce.
		userSched := filepath.Join(store, "every-2hr-pr-review.json")
		if err := os.WriteFile(userSched, []byte(`{"name":"every-2hr-pr-review"}`), 0o644); err != nil {
			t.Fatal(err)
		}

		// agent-a IS pruned, so full-dep legitimately cascades.
		prunedAssets := map[string]bool{"agent|agent-a": true}
		registrar := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, false, registrar)
		if cascaded != 1 {
			t.Fatalf("cascaded = %d; want 1 (only the catalog schedule whose agent was pruned)", cascaded)
		}
		if _, err := os.Stat(userSched); err != nil {
			t.Fatal("the store-only schedule must survive an active prune — this is the data-loss guard")
		}
	})

	t.Run("empty store returns zero", func(t *testing.T) {
		store := t.TempDir()
		cat := t.TempDir()
		prunedAssets := map[string]bool{"agent|agent-a": true}

		reg := &fakeRegistrar{}
		cascaded := CascadePruneSchedules(store, cat, prunedAssets, false, reg)
		if cascaded != 0 {
			t.Fatalf("cascaded = %d; want 0", cascaded)
		}
	})
}

func TestListCatalogSchedules(t *testing.T) {
	t.Run("returns parsed descriptors", func(t *testing.T) {
		cat, _ := buildTestCatalog(t)

		scheds, err := ListCatalogSchedules(cat)
		if err != nil {
			t.Fatalf("ListCatalogSchedules: %v", err)
		}
		if len(scheds) != 2 {
			t.Fatalf("got %d schedules, want 2", len(scheds))
		}

		ids := map[string]bool{}
		for _, s := range scheds {
			ids[s.ID] = true
		}
		if !ids["daily-obsidian-sync-quick-commit"] {
			t.Error("missing daily-obsidian-sync-quick-commit")
		}
		if !ids["every-2hr-pr-review"] {
			t.Error("missing every-2hr-pr-review")
		}
	})

	t.Run("missing registry returns nil", func(t *testing.T) {
		cat := t.TempDir()

		scheds, err := ListCatalogSchedules(cat)
		if err != nil {
			t.Fatalf("ListCatalogSchedules: %v", err)
		}
		if scheds != nil {
			t.Errorf("got %d schedules, want nil", len(scheds))
		}
	})

	t.Run("registry not a list returns nil", func(t *testing.T) {
		cat := t.TempDir()
		regPath := filepath.Join(cat, "schedules.json")
		if err := os.WriteFile(regPath, []byte(`{"not": "a list"}`), 0o644); err != nil {
			t.Fatalf("write registry: %v", err)
		}

		scheds, err := ListCatalogSchedules(cat)
		// The function may return an error for non-list JSON.
		// Accept either nil result or error.
		if scheds != nil && err == nil {
			t.Errorf("got %d schedules, want nil", len(scheds))
		}
	})

	t.Run("skips entry without id", func(t *testing.T) {
		cat := t.TempDir()
		schedDir := filepath.Join(cat, "schedules")
		if err := os.MkdirAll(schedDir, 0o755); err != nil {
			t.Fatalf("create schedules dir: %v", err)
		}

		registry := []map[string]any{
			{"displayName": "No Id Here"}, // no id -> skipped
			{"id": "no-body", "displayName": "No Body", "agent": "agent-a"},
		}
		regData, _ := json.MarshalIndent(registry, "", "  ")
		if err := os.WriteFile(filepath.Join(cat, "schedules.json"), regData, 0o644); err != nil {
			t.Fatalf("write registry: %v", err)
		}

		scheds, err := ListCatalogSchedules(cat)
		if err != nil {
			t.Fatalf("ListCatalogSchedules: %v", err)
		}
		if len(scheds) != 1 {
			t.Fatalf("got %d schedules, want 1", len(scheds))
		}
		if scheds[0].ID != "no-body" {
			t.Errorf("id = %s, want no-body", scheds[0].ID)
		}
	})

	t.Run("command type schedules surface agent as command:<script>", func(t *testing.T) {
		cat := t.TempDir()
		schedDir := filepath.Join(cat, "schedules")
		if err := os.MkdirAll(schedDir, 0o755); err != nil {
			t.Fatalf("create schedules dir: %v", err)
		}

		registry := []map[string]any{
			{
				"id":          "my-command-sched",
				"displayName": "My Command Schedule",
				"type":        "command",
			},
		}
		regData, _ := json.MarshalIndent(registry, "", "  ")
		if err := os.WriteFile(filepath.Join(cat, "schedules.json"), regData, 0o644); err != nil {
			t.Fatalf("write registry: %v", err)
		}

		body := map[string]any{
			"name":    "my-command-sched",
			"type":    "command",
			"command": map[string]any{"script": "dev-tools/my-tool/run.py"},
		}
		bodyData, _ := json.MarshalIndent(body, "", "  ")
		if err := os.WriteFile(filepath.Join(schedDir, "my-command-sched.json"), bodyData, 0o644); err != nil {
			t.Fatalf("write body: %v", err)
		}

		scheds, err := ListCatalogSchedules(cat)
		if err != nil {
			t.Fatalf("ListCatalogSchedules: %v", err)
		}
		if len(scheds) != 1 {
			t.Fatalf("got %d schedules, want 1", len(scheds))
		}
		if scheds[0].Agent != "command:dev-tools/my-tool/run.py" {
			t.Errorf("agent = %s, want command:dev-tools/my-tool/run.py", scheds[0].Agent)
		}
	})
}
