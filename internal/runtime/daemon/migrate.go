package daemon

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/corypolicht/asi/internal/asihome"
	"github.com/corypolicht/asi/internal/runtime/store"
)

// Runner abstracts schtasks command execution so tests can inject a fake.
type Runner interface {
	// Run executes the given argv and returns the exit code.
	// A return code of -1 signals an error.
	Run(argv []string) (int, error)
}

// defaultRunner is the default Runner that invokes real schtasks.
var defaultRunner Runner = migrateRunner{}

// migrateRunner implements Runner by invoking real schtasks.
type migrateRunner struct{}

func (migrateRunner) Run(argv []string) (int, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err != nil {
		return -1, err
	}
	return 0, nil
}

// Migrate retires legacy scheduled tasks and seeds the schedule store
// from catalog body files.
//
// Steps:
//
//  1. On Windows: discover and delete legacy asi-sched-* / pr-monitor
//     scheduled tasks (via the Runner seam).
//  2. Seed ~/.asi/schedules/ from catalog/schedules/ (additive — no
//     existing entries are overwritten).
//
// Args:
//
//	dryRun: When true (default), simulate all actions without modifying.
//	verbose: Print additional detail about each action.
//
// Returns:
//
//	0 on success (or successful dry-run), 1 on any error.
//
// Ported from installer/asi_runtime/migrate.py.
func Migrate(dryRun bool, verbose bool) int {
	var errors []string
	modeLabel := "DRY RUN — "
	if !dryRun {
		modeLabel = ""
	}
	fmt.Printf("asi daemon migrate: %smigrating legacy scheduled tasks\n\n", modeLabel)

	// --- Step 1: Retire legacy Windows tasks ---
	if isWindows() {
		fmt.Println("Step 1: Discovering legacy Windows Scheduled Tasks …")
		legacy := findLegacyTasks()
		if len(legacy) > 0 {
			fmt.Printf("  Found %d task(s): %s\n", len(legacy), strings.Join(legacy, ", "))
			for _, name := range legacy {
				if dryRun {
					fmt.Printf("  [dry-run] schtasks /Delete /TN %q\n", name)
				} else {
					rc, err := defaultRunner.Run([]string{"schtasks", "/Delete", "/TN", name, "/F"})
					if err != nil || rc != 0 {
						fmt.Fprintf(os.Stderr, "  [error] schtasks /Delete /TN %q failed: %v\n", name, err)
						errors = append(errors, fmt.Sprintf("failed to delete task %q", name))
					} else {
						fmt.Printf("  [deleted] %s\n", name)
					}
				}
			}
		} else {
			fmt.Println("  No legacy tasks found — nothing to retire.")
		}
	} else {
		fmt.Println("Step 1: Skipped (not Windows — no per-schedule systemd/launchd units to retire).")
	}
	fmt.Println()

	// --- Step 2: Seed the schedule store from catalog ---
	fmt.Println("Step 2: Seeding ~/.asi/schedules/ from catalog …")
	catalogDir := findCatalogSchedulesDir()
	if catalogDir == "" {
		msg := "catalog/schedules/ directory not found — cannot seed store"
		fmt.Fprintf(os.Stderr, "  [error] %s\n", msg)
		errors = append(errors, msg)
	} else {
		defs := loadCatalogDefinitions(catalogDir)
		if len(defs) == 0 {
			fmt.Printf("  No schedule definitions found in %s\n", catalogDir)
		} else {
			storeDir := asihome.SchedulesDir()
			seeded := 0
			skipped := 0
			for _, defn := range defs {
				// "name" is the only field guaranteed to exist (checked by
				// loadCatalogDefinitions). Everything else is optional.
				nameRaw, nameOK := defn["name"]
				if !nameOK {
					fmt.Printf("  [skip]  (definition missing name key)\n")
					skipped++
					continue
				}
				nameStr, ok := nameRaw.(string)
				if !ok {
					fmt.Printf("  [skip]  %s (name is not a string)\n", nameRaw)
					skipped++
					continue
				}
				name := store.NormalizeName(nameStr)
				existing := filepath.Join(storeDir, name+".json")
				if _, err := os.Stat(existing); err == nil {
					fmt.Printf("  [skip]  %s (already in store)\n", name)
					skipped++
					continue
				}
				if dryRun {
					fmt.Printf("  [dry-run] would seed  %s\n", name)
				} else {
					// Validate required fields with comma-ok.
					kindRaw, _ := defn["kind"]
					kindStr, _ := kindRaw.(string)
					agentRaw, _ := defn["agent"]
					agentStr, _ := agentRaw.(string)
					promptRaw, _ := defn["prompt"]
					promptStr, _ := promptRaw.(string)

					// Optional fields -- default to nil/empty when absent.
					schedRaw, _ := defn["schedule"]
					schedMap, _ := schedRaw.(map[string]any)

					def := store.Definition{
						Name:     nameStr,
						Kind:     kindStr,
						Agent:    agentStr,
						Prompt:   promptStr,
						Schedule: schedMap,
						Extra:    make(map[string]any),
					}
					for k, v := range defn {
						if _, ok := def.Extra[k]; !ok {
							def.Extra[k] = v
						}
					}
					_, err := store.Save(storeDir, def)
					if err != nil {
						fmt.Fprintf(os.Stderr, "  [error] failed to seed %s: %v\n", name, err)
						errors = append(errors, fmt.Sprintf("failed to seed %s", name))
						continue
					}
					fmt.Printf("  [seeded]  %s\n", name)
				}
				seeded++
			}
			fmt.Printf("  %d seeded, %d skipped.\n", seeded, skipped)
		}
	}
	fmt.Println()

	// --- Summary ---
	if len(errors) > 0 {
		fmt.Printf("Migration completed with %d error(s):\n", len(errors))
		for _, e := range errors {
			fmt.Fprintf(os.Stderr, "  - %s\n", e)
		}
		return 1
	}

	if dryRun {
		fmt.Println("Dry run complete. Re-run with --confirm to apply changes.")
	} else {
		fmt.Println("Migration complete.")
	}
	return 0
}

// ---------------------------------------------------------------------------
// Legacy task discovery
// ---------------------------------------------------------------------------

var legacyPrefixes = []string{"asi-sched-"}
var legacyExact = []string{"pr-monitor"}

func findLegacyTasks() []string {
	if findLegacyTasksFn != nil {
		return findLegacyTasksFn()
	}
	return findLegacyTasksReal()
}

// findLegacyTasksFn is an override for tests.
var findLegacyTasksFn func() []string

func findLegacyTasksReal() []string {
	cmd := exec.Command("schtasks", "/Query", "/FO", "CSV", "/NH")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}

	var found []string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// CSV format: "TaskName","NextRunTime","Status"
		parts := strings.Split(line, ",")
		if len(parts) == 0 {
			continue
		}
		taskName := strings.Trim(parts[0], "\"")
		if taskName == "" {
			continue
		}
		// Strip leading backslash.
		bare := strings.TrimLeft(taskName, "\\")
		for _, prefix := range legacyPrefixes {
			if strings.HasPrefix(bare, prefix) {
				found = append(found, bare)
				break
			}
		}
		for _, exact := range legacyExact {
			if bare == exact {
				found = append(found, bare)
				break
			}
		}
	}
	return found
}

// ---------------------------------------------------------------------------
// Catalog discovery
// ---------------------------------------------------------------------------

// catalogSchedulesDir is set at init time; tests can override it.
var catalogSchedulesDir = func() string { return "" }

// goosOverride is set by tests to control the platform check.
// When empty, runtime.GOOS is used.
var goosOverride string

func isWindows() bool {
	if goosOverride != "" {
		return goosOverride == "windows"
	}
	return runtime.GOOS == "windows"
}

func findCatalogSchedulesDir() string {
	return catalogSchedulesDir()
}

func loadCatalogDefinitions(dir string) []map[string]any {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}

	var defs []map[string]any
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		var def map[string]any
		if err := json.Unmarshal(data, &def); err != nil {
			continue
		}
		if _, ok := def["name"]; ok {
			defs = append(defs, def)
		}
	}
	return defs
}
