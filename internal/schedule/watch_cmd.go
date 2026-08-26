package schedule

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/runtime/store"
)

// WatchCmd handles the portable watch CLI subcommand (create/list/remove/
// enable/disable/status). argv is everything after "watch".
// Returns exit code: 0 success, 1 failure, 2 usage error.
func WatchCmd(argv []string) int {
	if len(argv) == 0 {
		return watchCmdCreate(argv)
	}

	verb := argv[0]
	rest := argv[1:]

	switch verb {
	case "create":
		return watchCmdCreate(rest)
	case "list":
		return watchCmdList()
	case "remove":
		return watchCmdRemove(rest)
	case "enable":
		return watchCmdEnableDisable(rest, true)
	case "disable":
		return watchCmdEnableDisable(rest, false)
	case "status":
		return watchCmdStatus(rest)
	default:
		fmt.Fprintf(os.Stderr, "Unknown watch subcommand: %s\n", verb)
		fmt.Fprintln(os.Stderr, "Valid subcommands: create, list, remove, enable, disable, status")
		return 2
	}
}

func watchCmdCreate(argv []string) int {
	fromCatalog := false
	var watcherID string
	var vars map[string]string
	var filePath string
	var name, agent, url, paths, patterns, fieldPath, thresholdOp, thresholdValue string
	var intervalSeconds, timeoutSeconds, debounceSeconds string

	for i := 0; i < len(argv); i++ {
		switch argv[i] {
		case "--from-catalog":
			fromCatalog = true
		case "--file":
			i++
			if i < len(argv) {
				filePath = argv[i]
			}
		case "--var":
			i++
			if i < len(argv) {
				kv := argv[i]
				if !strings.Contains(kv, "=") {
					fmt.Fprintf(os.Stderr, "ERROR: --var must be KEY=VALUE, got %q\n", kv)
					return 2
				}
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					fmt.Fprintf(os.Stderr, "ERROR: --var must be KEY=VALUE, got %q\n", kv)
					return 2
				}
				if vars == nil {
					vars = make(map[string]string)
				}
				vars[k] = v
			}
		case "--name":
			i++
			if i < len(argv) {
				name = argv[i]
			}
		case "--agent":
			i++
			if i < len(argv) {
				agent = argv[i]
			}
		case "--url":
			i++
			if i < len(argv) {
				url = argv[i]
			}
		case "--paths":
			i++
			if i < len(argv) {
				paths = argv[i]
			}
		case "--patterns":
			i++
			if i < len(argv) {
				patterns = argv[i]
			}
		case "--field":
			i++
			if i < len(argv) {
				fieldPath = argv[i]
			}
		case "--op":
			i++
			if i < len(argv) {
				thresholdOp = argv[i]
			}
		case "--value":
			i++
			if i < len(argv) {
				thresholdValue = argv[i]
			}
		case "--interval-seconds":
			i++
			if i < len(argv) {
				intervalSeconds = argv[i]
			}
		case "--timeout-seconds":
			i++
			if i < len(argv) {
				timeoutSeconds = argv[i]
			}
		case "--debounce-seconds":
			i++
			if i < len(argv) {
				debounceSeconds = argv[i]
			}
		default:
			if argv[i] != "" && !strings.HasPrefix(argv[i], "-") {
				watcherID = argv[i]
			}
		}
	}

	if fromCatalog {
		if watcherID == "" {
			fmt.Fprintln(os.Stderr, "ERROR: --from-catalog requires a watcher id")
			return 1
		}

		// Resolve catalog root — try common locations.
		catalogRoot := resolveCatalogRoot()
		if catalogRoot == "" {
			fmt.Fprintln(os.Stderr, "ERROR: could not resolve catalog root")
			return 1
		}

		storeDir := store.DefaultStoreDir()

		if vars == nil {
			vars = make(map[string]string)
		}
		if vars["name"] == "" && name != "" {
			vars["name"] = name
		}
		if agent != "" {
			vars["agent"] = agent
		}
		if url != "" {
			vars["url"] = url
		}
		if paths != "" {
			vars["paths"] = paths
		}
		if patterns != "" {
			vars["patterns"] = patterns
		}
		if fieldPath != "" {
			vars["field_path"] = fieldPath
		}
		if thresholdOp != "" {
			vars["threshold_op"] = thresholdOp
		}
		if thresholdValue != "" {
			vars["threshold_value"] = thresholdValue
		}
		if intervalSeconds != "" {
			vars["interval_seconds"] = intervalSeconds
		}
		if timeoutSeconds != "" {
			vars["timeout_seconds"] = timeoutSeconds
		}
		if debounceSeconds != "" {
			vars["debounce_seconds"] = debounceSeconds
		}

		_, err := InstallWatchers(catalogRoot, storeDir, []string{watcherID}, vars, false)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: install watcher %s: %v\n", watcherID, err)
			return 1
		}
		return 0
	}

	if filePath != "" {
		data, err := os.ReadFile(filePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to read watcher definition %s: %v\n", filePath, err)
			return 1
		}

		var def map[string]any
		if err := json.Unmarshal(data, &def); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: failed to parse watcher definition %s: %v\n", filePath, err)
			return 1
		}

		watchName := watcherID
		if n, ok := def["name"].(string); ok && n != "" {
			watchName = n
		}

		storeDir := store.DefaultStoreDir()
		if err := os.MkdirAll(storeDir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: create store dir %s: %v\n", storeDir, err)
			return 1
		}

		outName := normalizeName(watchName)
		outPath := filepath.Join(storeDir, outName+".json")
		encoded, err := json.MarshalIndent(def, "", "  ")
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: marshal watcher definition: %v\n", err)
			return 1
		}

		if err := os.WriteFile(outPath, encoded, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: write %s: %v\n", outPath, err)
			return 1
		}

		msg.Info(fmt.Sprintf("Created watcher definition: %s -> %s", outName, outPath))
		return 0
	}

	fmt.Fprintln(os.Stderr, "ERROR: specify --from-catalog or --file")
	return 1
}

func watchCmdList() int {
	storeDir := store.DefaultStoreDir()
	entries, err := os.ReadDir(storeDir)
	if err != nil {
		if os.IsNotExist(err) {
			fmt.Println("No watcher definitions found.")
			return 0
		}
		fmt.Fprintf(os.Stderr, "ERROR: read store %s: %v\n", storeDir, err)
		return 1
	}

	var rows []struct {
		name    string
		kind    string
		enabled string
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}

		data, err := os.ReadFile(filepath.Join(storeDir, e.Name()))
		if err != nil {
			continue
		}

		var def map[string]any
		if json.Unmarshal(data, &def) != nil {
			continue
		}

		if !isWatcher(def) {
			continue
		}

		trigger := def["trigger"]
		kind := "unknown"
		if t, ok := trigger.(map[string]any); ok {
			if k, ok := t["kind"].(string); ok {
				kind = k
			}
		}

		enabled := "enabled"
		if en, ok := def["enabled"].(bool); ok && !en {
			enabled = "disabled"
		} else if def["enabled"] == nil {
			enabled = "enabled"
		}

		rows = append(rows, struct {
			name    string
			kind    string
			enabled string
		}{
			name:    strings.TrimSuffix(e.Name(), ".json"),
			kind:    kind,
			enabled: enabled,
		})
	}

	if len(rows) == 0 {
		fmt.Println("No watcher definitions found.")
		return 0
	}

	for _, r := range rows {
		fmt.Printf("  %-32s trigger=%-12s %s\n", r.name, r.kind, r.enabled)
	}
	fmt.Printf("\n%d watcher(s)\n", len(rows))
	return 0
}

func watchCmdRemove(argv []string) int {
	var id string
	for i := 0; i < len(argv); i++ {
		if !strings.HasPrefix(argv[i], "-") && id == "" {
			id = argv[i]
		}
	}

	if id == "" {
		fmt.Fprintln(os.Stderr, "ERROR: remove requires a watcher id")
		return 1
	}

	storeDir := store.DefaultStoreDir()
	path := filepath.Join(storeDir, normalizeName(id)+".json")

	if _, err := os.Stat(path); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Watcher not found: %s\n", normalizeName(id))
		return 1
	}

	if err := os.Remove(path); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: remove %s: %v\n", path, err)
		return 1
	}

	msg.Info(fmt.Sprintf("Removed watcher: %s", normalizeName(id)))
	return 0
}

func watchCmdEnableDisable(argv []string, enabled bool) int {
	var id string
	for i := 0; i < len(argv); i++ {
		if !strings.HasPrefix(argv[i], "-") && id == "" {
			id = argv[i]
		}
	}

	if id == "" {
		fmt.Fprintln(os.Stderr, "ERROR: enable/disable requires a watcher id")
		return 1
	}

	storeDir := store.DefaultStoreDir()
	path := filepath.Join(storeDir, normalizeName(id)+".json")

	if _, err := os.Stat(path); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Watcher not found: %s\n", normalizeName(id))
		return 1
	}

	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: read %s: %v\n", path, err)
		return 1
	}

	var def map[string]any
	if err := json.Unmarshal(data, &def); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: parse %s: %v\n", path, err)
		return 1
	}

	if !isWatcher(def) {
		fmt.Fprintf(os.Stderr, "Not a watcher definition: %s\n", normalizeName(id))
		return 1
	}

	def["enabled"] = enabled
	encoded, err := json.MarshalIndent(def, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: marshal: %v\n", err)
		return 1
	}

	if err := os.WriteFile(path, encoded, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: write %s: %v\n", path, err)
		return 1
	}

	action := "Enabled"
	if !enabled {
		action = "Disabled"
	}
	msg.Info(fmt.Sprintf("%s watcher: %s", action, normalizeName(id)))
	return 0
}

func watchCmdStatus(argv []string) int {
	var id string
	for i := 0; i < len(argv); i++ {
		if !strings.HasPrefix(argv[i], "-") && id == "" {
			id = argv[i]
		}
	}

	if id == "" {
		fmt.Fprintln(os.Stderr, "ERROR: status requires a watcher id")
		return 1
	}

	storeDir := store.DefaultStoreDir()
	path := filepath.Join(storeDir, normalizeName(id)+".json")

	if _, err := os.Stat(path); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "Watcher not found: %s\n", normalizeName(id))
		return 1
	}

	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: read %s: %v\n", path, err)
		return 1
	}

	var def map[string]any
	if err := json.Unmarshal(data, &def); err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: parse %s: %v\n", path, err)
		return 1
	}

	if !isWatcher(def) {
		fmt.Fprintf(os.Stderr, "Not a watcher definition: %s\n", normalizeName(id))
		return 1
	}

	trigger := def["trigger"]
	kind := "unknown"
	if t, ok := trigger.(map[string]any); ok {
		if k, ok := t["kind"].(string); ok {
			kind = k
		}
	}

	enabled := true
	if en, ok := def["enabled"].(bool); ok {
		enabled = en
	}

	fmt.Printf("name=%s\n", normalizeName(id))
	fmt.Printf("trigger=%s\n", kind)
	fmt.Printf("enabled=%s\n", fmt.Sprintf("%t", enabled))
	return 0
}

// normalizeName lowercases, strips non-alphanumeric (replacing with hyphens),
// and trims leading/trailing hyphens.
func normalizeName(name string) string {
	slug := regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(name), "-")
	slug = strings.TrimFunc(slug, func(r rune) bool {
		return r == '-'
	})
	if slug == "" {
		slug = "watcher"
	}
	return slug
}

func isWatcher(def map[string]any) bool {
	v, ok := def["schema_version"]
	if !ok {
		return false
	}
	f, ok := v.(float64)
	if !ok {
		return false
	}
	return f == 2 && def["trigger"] != nil
}

func resolveCatalogRoot() string {
	// Check if ASI_HOME is set and contains a catalog directory.
	if asiHome := os.Getenv("ASI_HOME"); asiHome != "" {
		catalog := filepath.Join(asiHome, "catalog")
		if _, err := os.Stat(catalog); err == nil {
			return catalog
		}
	}

	// Check if BEB_SCHEDULE_STORE (legacy) contains a catalog.
	if store := os.Getenv("BEB_SCHEDULE_STORE"); store != "" {
		catalog := filepath.Join(store, "..", "catalog")
		if _, err := os.Stat(catalog); err == nil {
			return catalog
		}
	}

	// Try common locations in order.
	candidates := []string{
		"catalog", // relative to cwd
	}

	// Check if we're in a worktree or repo root.
	if dir, ok := findDevToolsRoot("."); ok {
		catalog := filepath.Join(dir, "catalog")
		if _, err := os.Stat(catalog); err == nil {
			return catalog
		}
	}

	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func findDevToolsRoot(start string) (string, bool) {
	dir, err := os.Getwd()
	if err != nil {
		return "", false
	}
	if start != "" {
		dir = start
	}

	for {
		if _, err := os.Stat(filepath.Join(dir, "installer")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", false
}

// parseKeyValue splits a KEY=VALUE string on the first '='.
// Returns the key, value, and true on success; ("", "", false) if there is no '='.
func parseKeyValue(kv string) (string, string, bool) {
	k, v, ok := strings.Cut(kv, "=")
	if !ok {
		return "", "", false
	}
	return k, v, true
}
