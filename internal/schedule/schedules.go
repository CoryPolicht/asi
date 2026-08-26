// Package schedule provides catalog schedule install/uninstall/list and
// watcher template rendering/installation plus the portable watch CLI.
//
// Ports installer/install_dev_tools/schedules.py, watchers.py, and
// watch_cmd.py to Go.
package schedule

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/runtime/store"
)

// Registrar registers/unregisters the umbrella asi-daemon service.
// The concrete implementation lives in internal/runtime/service and is
// injected by the CLI layer.
type Registrar interface {
	Register() int
	Unregister() int
}

// DaemonTaskName is the umbrella daemon service name registered after all
// catalog schedule store writes complete (IP-RD-5).
const DaemonTaskName = "asi-daemon"

// ScheduleEntry is a manifest-ready entry returned by InstallCatalogSchedules.
type ScheduleEntry struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	StorePath string `json:"store_path"`
	TaskName  string `json:"task_name"`
}

// CatalogSchedule is a parsed descriptor from catalog/schedules.json + body.
type CatalogSchedule struct {
	ID          string         `json:"id"`
	DisplayName string         `json:"displayName"`
	Agent       string         `json:"agent"`
	Type        string         `json:"type"`
	Schedule    map[string]any `json:"schedule"`
}

// CanonicalStoreDir returns the one user-space schedule store the executor +
// manage read. Delegates to store.DefaultStoreDir().
func CanonicalStoreDir() string {
	return store.DefaultStoreDir()
}

// InstallCatalogSchedules iterates catalogDir/schedules/*.json, stamps
// created_at, writes to storeDir, and registers the single umbrella daemon
// service after all store writes complete.
//
// If filterIDs is non-nil only schedules whose id matches one of these are
// installed.
func InstallCatalogSchedules(catalogDir, storeDir string, dryRun bool, registrar Registrar, filterIDs []string) ([]ScheduleEntry, error) {
	schedDir := filepath.Join(catalogDir, "schedules")
	entries, err := os.ReadDir(schedDir)
	if err != nil {
		if os.IsNotExist(err) {
			msg.Warn(fmt.Sprintf("schedules directory not found: %s", schedDir))
			return nil, nil
		}
		return nil, fmt.Errorf("schedule: read schedules dir %s: %w", schedDir, err)
	}

	var result []ScheduleEntry

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}

		name := strings.TrimSuffix(e.Name(), ".json")
		if len(filterIDs) > 0 && !contains(filterIDs, name) {
			continue
		}

		data, err := os.ReadFile(filepath.Join(schedDir, e.Name()))
		if err != nil {
			msg.Warn(fmt.Sprintf("schedule: read %s: %v", e.Name(), err))
			continue
		}

		var def map[string]any
		if err := json.Unmarshal(data, &def); err != nil {
			msg.Warn(fmt.Sprintf("schedule: parse %s: %v", e.Name(), err))
			continue
		}

		def["created_at"] = time.Now().UTC().Truncate(time.Second).Format(time.RFC3339)

		storePath := filepath.Join(storeDir, e.Name())

		if dryRun {
			msg.Info(fmt.Sprintf("[schedule] %s -> %s", name, storePath))
			result = append(result, ScheduleEntry{
				Type:      "schedule",
				ID:        name,
				StorePath: storePath,
				TaskName:  DaemonTaskName,
			})
			continue
		}

		if err := os.MkdirAll(storeDir, 0o755); err != nil {
			msg.Warn(fmt.Sprintf("schedule: mkdir %s: %v", storeDir, err))
			continue
		}

		if err := os.WriteFile(storePath, data, 0o644); err != nil {
			msg.Warn(fmt.Sprintf("schedule: write %s: %v", storePath, err))
			continue
		}
		msg.Info(fmt.Sprintf("[schedule] %s -> %s", name, storePath))

		result = append(result, ScheduleEntry{
			Type:      "schedule",
			ID:        name,
			StorePath: storePath,
			TaskName:  DaemonTaskName,
		})
	}

	// Register the single umbrella daemon service (once, after all writes).
	if len(result) > 0 && !dryRun && registrar != nil {
		rc := registrar.Register()
		if rc != 0 {
			msg.Warn(fmt.Sprintf(
				"asi-daemon service registration exited %d; schedule defs saved but the daemon service may not be active.", rc))
		}
	}

	return result, nil
}

// UninstallCatalogSchedules removes store files for schedule-type manifest
// entries and, when the store is empty, unregisters the umbrella daemon.
func UninstallCatalogSchedules(storeDir string, manifestEntries []ScheduleEntry, dryRun bool, registrar Registrar) ([]string, error) {
	var schedEntries []ScheduleEntry
	for _, e := range manifestEntries {
		if strings.ToLower(e.Type) == "schedule" {
			schedEntries = append(schedEntries, e)
		}
	}

	var removed []string
	for _, entry := range schedEntries {
		claim := entry // value copy; claim is embedded

		if dryRun {
			msg.Info(fmt.Sprintf("[schedule] [dry-run] remove %s", claim.StorePath))
			msg.Info(fmt.Sprintf("[schedule] [dry-run] would unregister %s when last def removed", DaemonTaskName))
			removed = append(removed, claim.StorePath)
			continue
		}

		if claim.StorePath != "" {
			if _, err := os.Stat(claim.StorePath); err == nil {
				if err := os.Remove(claim.StorePath); err != nil {
					msg.Warn(fmt.Sprintf("schedule: remove %s: %v", claim.StorePath, err))
				} else {
					msg.Info(fmt.Sprintf("[schedule] removed %s", claim.StorePath))
					removed = append(removed, claim.StorePath)
				}
			}
		}
	}

	if dryRun {
		return removed, nil
	}

	remaining, err := store.ListAll(storeDir)
	if err != nil {
		msg.Warn(fmt.Sprintf("schedule: list store %s: %v", storeDir, err))
		return removed, nil
	}

	if len(remaining) == 0 && registrar != nil {
		rc := registrar.Unregister()
		if rc != 0 {
			msg.Warn(fmt.Sprintf("asi-daemon service unregister exited %d", rc))
		} else {
			msg.Info(fmt.Sprintf("[schedule] unregistered umbrella service (%s)", DaemonTaskName))
		}
	}

	return removed, nil
}

// CascadePruneSchedules removes installed schedules whose declared dependency
// is being pruned, so a schedule does not outlive the agent it invokes.
//
// A schedule declares at most one dependency today: the optional "agent" field
// in catalog/schedules.json. It is cascade-pruned only when that agent appears
// in prunedAssets. Were the schema to grow a plural dependency list, the rule
// must become all-dependencies-pruned — a schedule with even one surviving
// dependency is still live and must be kept.
//
// Schedules absent from the catalog are deliberately LEFT ALONE. The store is
// shared: it also holds watcher triggers rendered by `asi watch create` and
// schedules the user created by hand, and the install manifest does not track
// schedules at all, so "not in the catalog" cannot be distinguished from "never
// came from the catalog". Removing those would silently destroy user data.
func CascadePruneSchedules(storeDir, catalogDir string, prunedAssets map[string]bool, dryRun bool, registrar Registrar) (cascaded int) {
	// Read schedule filenames directly from the store (avoiding the Name field
	// in Definition, which comes from the JSON "name" key, not the filename).
	entries, err := os.ReadDir(storeDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		msg.Warn(fmt.Sprintf("schedule: cascade list store %s: %v", storeDir, err))
		return 0
	}

	var storeIDs []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		storeIDs = append(storeIDs, strings.TrimSuffix(e.Name(), ".json"))
	}
	if len(storeIDs) == 0 {
		return 0
	}

	// Collect catalog schedule IDs (what SHOULD exist) and their agent fields.
	regPath := filepath.Join(catalogDir, "schedules.json")
	regData, err := os.ReadFile(regPath)
	if err != nil {
		if !os.IsNotExist(err) {
			msg.Warn(fmt.Sprintf("schedule: cascade read registry %s: %v", regPath, err))
		}
		return 0
	}

	var registry []map[string]any
	if err := json.Unmarshal(regData, &registry); err != nil {
		msg.Warn(fmt.Sprintf("schedule: cascade parse registry: %v", err))
		return 0
	}

	catalogIDs := make(map[string]bool, len(registry))
	schedAgent := make(map[string]string) // schedule id → agent field
	for _, entry := range registry {
		sid, _ := entry["id"].(string)
		if sid == "" {
			continue
		}
		catalogIDs[sid] = true
		if agent, ok := entry["agent"].(string); ok {
			schedAgent[sid] = agent
		}
	}

	// For each installed schedule, decide whether to cascade-remove it:
	// - Not in the catalog → LEAVE ALONE (user-created, or a watcher trigger).
	// - In the catalog and its agent is being pruned → cascade.
	// - Otherwise → keep.
	var toRemove []ScheduleEntry
	for _, storeID := range storeIDs {
		// Only catalog-derived schedules are eligible. A store entry with no
		// catalog counterpart is not an orphan — schedules are not tracked in
		// the install manifest, so it is indistinguishable from one the user
		// created directly. Deleting it would be silent data loss.
		if !catalogIDs[storeID] {
			continue
		}
		// The catalog's "agent" field is the schedule's only declared
		// dependency. Probe both namespaces because the field names an asset
		// id, and an id may be registered as an agent or as a skill.
		agent := schedAgent[storeID]
		if agent == "" {
			continue // no declared dependency — nothing can orphan it
		}
		if prunedAssets["agent|"+agent] || prunedAssets["skill|"+agent] {
			toRemove = append(toRemove, ScheduleEntry{
				Type:      "schedule",
				ID:        storeID,
				StorePath: filepath.Join(storeDir, storeID+".json"),
				TaskName:  DaemonTaskName,
			})
		}
	}

	if len(toRemove) == 0 {
		return 0
	}

	// Bulk-uninstall via UninstallCatalogSchedules.
	removed, err := UninstallCatalogSchedules(storeDir, toRemove, dryRun, registrar)
	if err != nil {
		// Report what was actually removed before the failure — returning 0
		// here would under-report and leave the caller's totals wrong.
		msg.Warn(fmt.Sprintf("schedule: cascade uninstall: %v", err))
	}
	return len(removed)
}

// ListCatalogSchedules returns parsed descriptors from catalog/schedules.json
// plus body files.
func ListCatalogSchedules(catalogDir string) ([]CatalogSchedule, error) {
	registryPath := filepath.Join(catalogDir, "schedules.json")
	data, err := os.ReadFile(registryPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("schedule: read %s: %w", registryPath, err)
	}

	var registry []map[string]any
	if err := json.Unmarshal(data, &registry); err != nil {
		return nil, fmt.Errorf("schedule: parse %s: %w", registryPath, err)
	}

	schedDir := filepath.Join(catalogDir, "schedules")
	var result []CatalogSchedule

	for _, entry := range registry {
		sid, _ := entry["id"].(string)
		if sid == "" {
			continue
		}

		bodyPath := filepath.Join(schedDir, sid+".json")
		scheduleBlock := map[string]any{}
		bodyType := "agent"

		if bodyData, err := os.ReadFile(bodyPath); err == nil {
			var body map[string]any
			if json.Unmarshal(bodyData, &body) == nil {
				if s, ok := body["schedule"].(map[string]any); ok {
					scheduleBlock = s
				}
				if bt, ok := body["type"].(string); ok {
					bodyType = bt
				}
			}
		}

		schedType, _ := entry["type"].(string)
		if schedType == "" {
			schedType = bodyType
		}

		agentLabel, _ := entry["agent"].(string)
		if schedType == "command" {
			if bodyData, err := os.ReadFile(bodyPath); err == nil {
				var body map[string]any
				if json.Unmarshal(bodyData, &body) == nil {
					if cmd, ok := body["command"].(map[string]any); ok {
						if script, ok := cmd["script"].(string); ok && script != "" {
							agentLabel = "command:" + script
						}
					}
				}
			}
		}

		result = append(result, CatalogSchedule{
			ID:          sid,
			DisplayName: getString(entry, "displayName", sid),
			Agent:       agentLabel,
			Type:        schedType,
			Schedule:    scheduleBlock,
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result, nil
}

// getString returns s[key] as a string, falling back to fallback.
func getString(m map[string]any, key, fallback string) string {
	v, ok := m[key]
	if !ok {
		return fallback
	}
	s, ok := v.(string)
	if !ok {
		return fallback
	}
	if s == "" {
		return fallback
	}
	return s
}

func contains(slice []string, item string) bool {
	for _, s := range slice {
		if s == item {
			return true
		}
	}
	return false
}
