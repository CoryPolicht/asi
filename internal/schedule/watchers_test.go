package schedule

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildWatcherCatalog creates a minimal catalog with watcher configs.
// Returns the catalog root path.
func buildWatcherCatalog(t *testing.T, configs map[string]map[string]any) string {
	t.Helper()

	tmp := t.TempDir()
	catalogRoot := filepath.Join(tmp, "catalog")
	watchersDir := filepath.Join(catalogRoot, "watchers")
	if err := os.MkdirAll(watchersDir, 0o755); err != nil {
		t.Fatalf("create watchers dir: %v", err)
	}

	for wid, cfg := range configs {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			t.Fatalf("marshal watcher %s: %v", wid, err)
		}
		if err := os.WriteFile(filepath.Join(watchersDir, wid+".json"), data, 0o644); err != nil {
			t.Fatalf("write watcher %s: %v", wid, err)
		}
	}

	return catalogRoot
}

// httpWatcherConfig returns a minimal HTTP watcher template.
func httpWatcherConfig() map[string]any {
	return map[string]any{
		"name":          "{{name|api-health-check}}",
		"agent":         "{{agent|qwen-35b-workhorse}}",
		"prompt":        "Investigate the health check failure and report findings.",
		"schemaVersion": 2,
		"trigger": map[string]any{
			"kind":            "http-poll",
			"url":             "{{url}}",
			"intervalSeconds": "{{interval_seconds|300}}",
			"timeoutSeconds":  "{{timeout_seconds|30}}",
			"debounceSeconds": "{{debounce_seconds|30}}",
			"fieldExtraction": map[string]any{"path": "{{field_path|status}}", "type": "string"},
			"threshold":       map[string]any{"op": "{{threshold_op|not_equals}}", "value": "{{threshold_value|healthy}}"},
			"onFirePrompt":    "Health check fired: status was '{{status|fired}}' — investigate.",
		},
	}
}

// TestRenderTemplateRequiredVar tests {{url}} renders correctly when provided.
func TestRenderTemplateRequiredVar(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})

	tpl, err := LoadWatcherTemplate(cat, "api-health-check")
	if err != nil {
		t.Fatalf("LoadWatcherTemplate: %v", err)
	}

	tplData, err := json.Marshal(tpl)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	result, err := RenderTemplate(string(tplData), map[string]string{"url": "https://example.com/health"})
	if err != nil {
		t.Fatalf("RenderTemplate: %v", err)
	}
	if !strings.Contains(result, "https://example.com/health") {
		t.Errorf("result = %q, want to contain 'https://example.com/health'", result)
	}
}

// TestRenderTemplateMissingRequiredVar tests {{url}} (no default) raises if key absent.
func TestRenderTemplateMissingRequiredVar(t *testing.T) {
	tplStr := `{"url": "{{url}}"}`
	_, err := RenderTemplate(tplStr, map[string]string{})
	if err == nil {
		t.Fatal("RenderTemplate returned nil error, want error for missing required var")
	}
	if !strings.Contains(err.Error(), "url") {
		t.Errorf("error = %q, want to mention 'url'", err.Error())
	}
}

// TestRenderTemplateOptionalDefault tests {{interval_seconds|300}} returns 300 when var not supplied.
func TestRenderTemplateOptionalDefault(t *testing.T) {
	tplStr := `{"interval_seconds": "{{interval_seconds|300}}"}`
	result, err := RenderTemplate(tplStr, map[string]string{})
	if err != nil {
		t.Fatalf("RenderTemplate: %v", err)
	}
	// After post-processing, "300" becomes 300 (number).
	if !strings.Contains(result, `300`) {
		t.Errorf("result = %q, want to contain '300'", result)
	}
}

// TestRenderTemplateProvidedValueOverDefault tests {{interval_seconds|300}} returns provided value.
func TestRenderTemplateProvidedValueOverDefault(t *testing.T) {
	tplStr := `{"interval_seconds": "{{interval_seconds|300}}"}`
	result, err := RenderTemplate(tplStr, map[string]string{"interval_seconds": "600"})
	if err != nil {
		t.Fatalf("RenderTemplate: %v", err)
	}
	if !strings.Contains(result, "600") {
		t.Errorf("result = %q, want to contain '600'", result)
	}
}

// TestRenderTemplateNestedJSON tests template rendering works inside nested JSON.
func TestRenderTemplateNestedJSON(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})

	tpl, err := LoadWatcherTemplate(cat, "api-health-check")
	if err != nil {
		t.Fatalf("LoadWatcherTemplate: %v", err)
	}

	tplData, err := json.Marshal(tpl)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	result, err := RenderTemplate(string(tplData), map[string]string{"url": "https://example.com/health"})
	if err != nil {
		t.Fatalf("RenderTemplate: %v", err)
	}
	// json.Marshal emits compact JSON (no space after the colon).
	if !strings.Contains(result, `"url":"https://example.com/health"`) {
		t.Errorf("result does not contain expected url field, got: %s", result)
	}
}

// TestLoadWatcherTemplateReturnsParsed tests load returns parsed config.
func TestLoadWatcherTemplateReturnsParsed(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})

	def, err := LoadWatcherTemplate(cat, "api-health-check")
	if err != nil {
		t.Fatalf("LoadWatcherTemplate: %v", err)
	}

	trigger, ok := def["trigger"].(map[string]any)
	if !ok {
		t.Fatal("trigger is not a map")
	}
	if trigger["kind"] != "http-poll" {
		t.Errorf("kind = %v, want http-poll", trigger["kind"])
	}
}

// TestLoadWatcherTemplateMissingFile tests missing file raises error.
func TestLoadWatcherTemplateMissingFile(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{})

	_, err := LoadWatcherTemplate(cat, "ghost")
	if err == nil {
		t.Fatal("LoadWatcherTemplate returned nil error, want error for missing file")
	}
}

// TestInstallWatchersWritesRenderedFile tests install writes the rendered file.
func TestInstallWatchersWritesRenderedFile(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})
	store := t.TempDir()

	assets, err := InstallWatchers(cat, store, []string{"api-health-check"}, map[string]string{"url": "https://example.com/health"}, false)
	if err != nil {
		t.Fatalf("InstallWatchers: %v", err)
	}
	if len(assets) != 1 {
		t.Fatalf("got %d assets, want 1", len(assets))
	}

	// Check the file exists.
	files, err := os.ReadDir(store)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("got %d files, want 1", len(files))
	}

	// Check the content.
	data, err := os.ReadFile(filepath.Join(store, files[0].Name()))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var def map[string]any
	if err := json.Unmarshal(data, &def); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	trigger := def["trigger"].(map[string]any)
	if trigger["url"] != "https://example.com/health" {
		t.Errorf("url = %v, want https://example.com/health", trigger["url"])
	}
}

// TestInstallWatchersIdempotent tests re-installing unchanged template produces no write.
func TestInstallWatchersIdempotent(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})
	store := t.TempDir()

	_, err := InstallWatchers(cat, store, []string{"api-health-check"}, map[string]string{"url": "https://example.com/health"}, false)
	if err != nil {
		t.Fatalf("InstallWatchers first: %v", err)
	}

	firstFiles, _ := os.ReadDir(store)

	// Re-install.
	_, err = InstallWatchers(cat, store, []string{"api-health-check"}, map[string]string{"url": "https://example.com/health"}, false)
	if err != nil {
		t.Fatalf("InstallWatchers second: %v", err)
	}

	secondFiles, _ := os.ReadDir(store)
	if len(firstFiles) != len(secondFiles) {
		t.Errorf("file count changed: %d -> %d", len(firstFiles), len(secondFiles))
	}
}

// TestInstallWatchersDryRun tests dry run writes no files.
func TestInstallWatchersDryRun(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})
	store := t.TempDir()

	assets, err := InstallWatchers(cat, store, []string{"api-health-check"}, map[string]string{"url": "https://example.com/health"}, true)
	if err != nil {
		t.Fatalf("InstallWatchers: %v", err)
	}
	if len(assets) != 1 {
		t.Fatalf("got %d assets, want 1", len(assets))
	}

	files, err := os.ReadDir(store)
	if err != nil && !os.IsNotExist(err) {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(files) != 0 {
		t.Errorf("got %d files in store, want 0", len(files))
	}
}

// TestInstallWatchersEmptyList tests empty watcher IDs is a no-op.
func TestInstallWatchersEmptyList(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})
	store := t.TempDir()

	assets, err := InstallWatchers(cat, store, []string{}, map[string]string{}, false)
	if err != nil {
		t.Fatalf("InstallWatchers: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("got %d assets, want 0", len(assets))
	}
}

// TestInstallWatchersMissingCatalogWarns tests missing catalog watcher is skipped.
func TestInstallWatchersMissingCatalog(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{})
	store := t.TempDir()

	assets, err := InstallWatchers(cat, store, []string{"ghost"}, map[string]string{}, false)
	if err != nil {
		t.Fatalf("InstallWatchers: %v", err)
	}
	if len(assets) != 0 {
		t.Errorf("got %d assets, want 0", len(assets))
	}
}

// TestInstallWatchersUsesDefaultForMissingVars tests defaults from template are used.
func TestInstallWatchersUsesDefaults(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})
	store := t.TempDir()

	_, err := InstallWatchers(cat, store, []string{"api-health-check"}, map[string]string{"url": "https://example.com/health"}, false)
	if err != nil {
		t.Fatalf("InstallWatchers: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(store, "api-health-check.json"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var def map[string]any
	if err := json.Unmarshal(data, &def); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	// agent defaults to qwen-35b-workhorse.
	if def["agent"] != "qwen-35b-workhorse" {
		t.Errorf("agent = %v, want qwen-35b-workhorse", def["agent"])
	}
}

// TestInstallWatchersPreservesStringTypeForNumericLookingValue tests that a
// watcher template field with a non-numeric default (e.g. "name", default
// "api-health-check") retains JSON string type after rendering even when
// the caller supplies a numeric-looking value for it. A blind regex over
// the rendered JSON would corrupt this into a bare JSON number.
func TestInstallWatchersPreservesStringTypeForNumericLookingValue(t *testing.T) {
	cat := buildWatcherCatalog(t, map[string]map[string]any{
		"api-health-check": httpWatcherConfig(),
	})
	store := t.TempDir()

	_, err := InstallWatchers(cat, store, []string{"api-health-check"}, map[string]string{
		"url":  "https://example.com/health",
		"name": "12345",
	}, false)
	if err != nil {
		t.Fatalf("InstallWatchers: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(store, "12345.json"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}

	var def map[string]any
	if err := json.Unmarshal(data, &def); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	name, ok := def["name"].(string)
	if !ok {
		t.Fatalf("name field was converted to a non-string type: %v (%T)", def["name"], def["name"])
	}
	if name != "12345" {
		t.Errorf("name = %q, want %q", name, "12345")
	}

	// Declared-numeric fields must still be emitted unquoted.
	trigger := def["trigger"].(map[string]any)
	if _, ok := trigger["intervalSeconds"].(float64); !ok {
		t.Errorf("intervalSeconds should still be a bare JSON number, got %v (%T)", trigger["intervalSeconds"], trigger["intervalSeconds"])
	}
}

// TestUninstallWatcherFilesRemovesMatching tests removal of matching files.
func TestUninstallWatcherFilesRemovesMatching(t *testing.T) {
	store := t.TempDir()
	filename := "api-health-check.json"
	filePath := filepath.Join(store, filename)
	if err := os.WriteFile(filePath, []byte("{}"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	// Compute the actual hash of "{}".
	hash := "sha256:" + computeHash("{}")

	claims := []WatcherAsset{
		{Type: "watcher", ID: "api-health-check", Path: filePath, TemplateHash: hash},
	}

	removed, err := UninstallWatcherFiles(store, claims, false, false)
	if err != nil {
		t.Fatalf("UninstallWatcherFiles: %v", err)
	}
	if len(removed) != 1 || removed[0] != filename {
		t.Errorf("removed = %v, want [%s]", removed, filename)
	}

	if _, err := os.Stat(filePath); !os.IsNotExist(err) {
		t.Error("file still exists after uninstall")
	}
}

// TestUninstallWatcherFilesSkipsNonWatcher tests non-watcher claims are skipped.
func TestUninstallWatcherFilesSkipsNonWatcher(t *testing.T) {
	store := t.TempDir()
	filename := "api-health-check.json"
	filePath := filepath.Join(store, filename)
	if err := os.WriteFile(filePath, []byte("{}"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	claims := []WatcherAsset{
		{Type: "hook", ID: "x", Path: filePath, TemplateHash: ""},
	}

	removed, err := UninstallWatcherFiles(store, claims, false, false)
	if err != nil {
		t.Fatalf("UninstallWatcherFiles: %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %v, want []", removed)
	}

	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Error("file was removed but should have been skipped")
	}
}

// TestUninstallWatcherFilesDriftDetected tests drift detection skips with warning.
func TestUninstallWatcherFilesDriftDetected(t *testing.T) {
	store := t.TempDir()
	filename := "api-health-check.json"
	filePath := filepath.Join(store, filename)
	// Write different content than the claim expects.
	if err := os.WriteFile(filePath, []byte(`{"edited": true}`), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	originalHash := "sha256:" + computeHash("{}")

	claims := []WatcherAsset{
		{Type: "watcher", ID: "x", Path: filePath, TemplateHash: originalHash},
	}

	removed, err := UninstallWatcherFiles(store, claims, false, false)
	if err != nil {
		t.Fatalf("UninstallWatcherFiles: %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %v, want [] (drift should skip)", removed)
	}

	// File should still exist.
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Error("file was removed but should have been skipped due to drift")
	}
}

// TestUninstallWatcherFilesDryRun tests dry run makes no changes.
func TestUninstallWatcherFilesDryRun(t *testing.T) {
	store := t.TempDir()
	filename := "api-health-check.json"
	filePath := filepath.Join(store, filename)
	if err := os.WriteFile(filePath, []byte("{}"), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	hash := "sha256:" + computeHash("{}")

	claims := []WatcherAsset{
		{Type: "watcher", ID: "x", Path: filePath, TemplateHash: hash},
	}

	removed, err := UninstallWatcherFiles(store, claims, true, false)
	if err != nil {
		t.Fatalf("UninstallWatcherFiles: %v", err)
	}
	if len(removed) != 1 {
		t.Errorf("removed = %v, want [filename]", removed)
	}

	// File should still exist.
	if _, err := os.Stat(filePath); os.IsNotExist(err) {
		t.Error("file was removed during dry run")
	}
}

// TestUninstallWatcherFilesMissingFile tests missing file is skipped.
func TestUninstallWatcherFilesMissingFile(t *testing.T) {
	store := t.TempDir()

	claims := []WatcherAsset{
		{Type: "watcher", ID: "x", Path: filepath.Join(store, "ghost.json"), TemplateHash: "sha256:0"},
	}

	removed, err := UninstallWatcherFiles(store, claims, false, false)
	if err != nil {
		t.Fatalf("UninstallWatcherFiles: %v", err)
	}
	if len(removed) != 0 {
		t.Errorf("removed = %v, want []", removed)
	}
}

// computeHash returns sha256 hex of the given string.
func computeHash(s string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(s)))
}
