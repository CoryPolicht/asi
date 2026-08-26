package schedule

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestWatchCmdCreateFromCatalog tests create --from-catalog renders a watcher
// template into the store.
func TestWatchCmdCreateFromCatalog(t *testing.T) {
	// Set up a watcher catalog.
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})

	// Redirect ASI_HOME to a temp dir.
	asiHome := t.TempDir()
	t.Setenv("ASI_HOME", asiHome)

	// Place the catalog where resolveCatalogRoot can find it (under ASI_HOME).
	catalogDest := filepath.Join(asiHome, "catalog")
	copyDir(t, cat, catalogDest)

	rc := WatchCmd([]string{"create", "--from-catalog", "api-health-check", "--url", "https://example.test/health"})
	if rc != 0 {
		t.Fatalf("WatchCmd returned %d, want 0", rc)
	}

	storeDir := filepath.Join(asiHome, "schedules")
	renderedPath := filepath.Join(storeDir, "api-health-check.json")

	if _, err := os.Stat(renderedPath); os.IsNotExist(err) {
		t.Fatalf("watcher file not created at %s", renderedPath)
	}

	data, err := os.ReadFile(renderedPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if payload["name"] != "api-health-check" {
		t.Errorf("name = %v, want api-health-check", payload["name"])
	}

	trigger := payload["trigger"].(map[string]any)
	if trigger["kind"] != "http-poll" {
		t.Errorf("trigger.kind = %v, want http-poll", trigger["kind"])
	}
	if trigger["url"] != "https://example.test/health" {
		t.Errorf("trigger.url = %v, want https://example.test/health", trigger["url"])
	}
}

// TestWatchCmdList tests list prints trigger.kind.
func TestWatchCmdList(t *testing.T) {
	asiHome := t.TempDir()
	t.Setenv("ASI_HOME", asiHome)

	storeDir := filepath.Join(asiHome, "schedules")
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		t.Fatalf("mkdir store: %v", err)
	}

	definition := map[string]any{
		"schema_version": float64(2),
		"name":           "vault-changes",
		"trigger":        map[string]any{"kind": "filesystem"},
	}
	data, _ := json.MarshalIndent(definition, "", "  ")
	if err := os.WriteFile(filepath.Join(storeDir, "vault-changes.json"), data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	rc := WatchCmd([]string{"list"})
	if rc != 0 {
		t.Fatalf("WatchCmd list returned %d, want 0", rc)
	}
}

// TestWatchCmdRemove tests remove deletes the watcher definition.
func TestWatchCmdRemove(t *testing.T) {
	asiHome := t.TempDir()
	t.Setenv("ASI_HOME", asiHome)

	storeDir := filepath.Join(asiHome, "schedules")
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		t.Fatalf("mkdir store: %v", err)
	}

	definition := map[string]any{
		"schema_version": float64(2),
		"name":           "api-health-check",
		"trigger":        map[string]any{"kind": "http-poll"},
	}
	data, _ := json.MarshalIndent(definition, "", "  ")
	defPath := filepath.Join(storeDir, "api-health-check.json")
	if err := os.WriteFile(defPath, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	rc := WatchCmd([]string{"remove", "api-health-check"})
	if rc != 0 {
		t.Fatalf("WatchCmd remove returned %d, want 0", rc)
	}

	if _, err := os.Stat(defPath); !os.IsNotExist(err) {
		t.Error("file still exists after remove")
	}
}

// TestWatchCmdEnableDisableStatus tests enable/disable/status.
func TestWatchCmdEnableDisableStatus(t *testing.T) {
	asiHome := t.TempDir()
	t.Setenv("ASI_HOME", asiHome)

	storeDir := filepath.Join(asiHome, "schedules")
	if err := os.MkdirAll(storeDir, 0o755); err != nil {
		t.Fatalf("mkdir store: %v", err)
	}

	definition := map[string]any{
		"schema_version": float64(2),
		"name":           "vault-changes",
		"trigger":        map[string]any{"kind": "filesystem"},
	}
	data, _ := json.MarshalIndent(definition, "", "  ")
	defPath := filepath.Join(storeDir, "vault-changes.json")
	if err := os.WriteFile(defPath, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Disable.
	rc := WatchCmd([]string{"disable", "vault-changes"})
	if rc != 0 {
		t.Fatalf("WatchCmd disable returned %d, want 0", rc)
	}

	var def map[string]any
	data, _ = os.ReadFile(defPath)
	_ = json.Unmarshal(data, &def)
	if def["enabled"] != false {
		t.Errorf("enabled = %v, want false", def["enabled"])
	}

	// Status.
	rc = WatchCmd([]string{"status", "vault-changes"})
	if rc != 0 {
		t.Fatalf("WatchCmd status returned %d, want 0", rc)
	}

	// Enable.
	rc = WatchCmd([]string{"enable", "vault-changes"})
	if rc != 0 {
		t.Fatalf("WatchCmd enable returned %d, want 0", rc)
	}

	data, _ = os.ReadFile(defPath)
	_ = json.Unmarshal(data, &def)
	if def["enabled"] != true {
		t.Errorf("enabled = %v, want true", def["enabled"])
	}
}

// TestWatchCmdMissingCreateSource tests create without --from-catalog or --file.
func TestWatchCmdMissingCreateSource(t *testing.T) {
	asiHome := t.TempDir()
	t.Setenv("ASI_HOME", asiHome)

	rc := WatchCmd([]string{"create", "test-watcher"})
	if rc != 1 {
		t.Errorf("WatchCmd returned %d, want 1", rc)
	}
}

// copyDir copies all files from src to dst (simple recursive copy).
func copyDir(t *testing.T, src, dst string) {
	t.Helper()
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", src, err)
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dst, err)
	}
	for _, e := range entries {
		srcPath := filepath.Join(src, e.Name())
		dstPath := filepath.Join(dst, e.Name())
		if e.IsDir() {
			copyDir(t, srcPath, dstPath)
		} else {
			data, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatalf("ReadFile %s: %v", srcPath, err)
			}
			if err := os.WriteFile(dstPath, data, 0o644); err != nil {
				t.Fatalf("WriteFile %s: %v", dstPath, err)
			}
		}
	}
}

func TestParseKeyValue(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantKey string
		wantVal string
		wantOk  bool
	}{
		{
			name:    "simple key value",
			input:   "KEY=VALUE",
			wantKey: "KEY",
			wantVal: "VALUE",
			wantOk:  true,
		},
		{
			name:    "value contains equals sign",
			input:   "KEY=a=b",
			wantKey: "KEY",
			wantVal: "a=b",
			wantOk:  true,
		},
		{
			name:    "value with multiple equals signs",
			input:   "KEY=a=b=c",
			wantKey: "KEY",
			wantVal: "a=b=c",
			wantOk:  true,
		},
		{
			name:    "empty value",
			input:   "KEY=",
			wantKey: "KEY",
			wantVal: "",
			wantOk:  true,
		},
		{
			name:    "no equals sign",
			input:   "NOEQUALS",
			wantKey: "",
			wantVal: "",
			wantOk:  false,
		},
		{
			name:    "empty string",
			input:   "",
			wantKey: "",
			wantVal: "",
			wantOk:  false,
		},
		{
			name:    "equals at start",
			input:   "=value",
			wantKey: "",
			wantVal: "value",
			wantOk:  true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			k, v, ok := parseKeyValue(tt.input)
			if k != tt.wantKey {
				t.Errorf("parseKeyValue(%q) key = %q, want %q", tt.input, k, tt.wantKey)
			}
			if v != tt.wantVal {
				t.Errorf("parseKeyValue(%q) val = %q, want %q", tt.input, v, tt.wantVal)
			}
			if ok != tt.wantOk {
				t.Errorf("parseKeyValue(%q) ok = %v, want %v", tt.input, ok, tt.wantOk)
			}
		})
	}
}
