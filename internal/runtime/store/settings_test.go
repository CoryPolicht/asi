package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSettings(t *testing.T) {
	dir := t.TempDir()

	// Create a settings file.
	settingsData := map[string]any{
		"claude": map[string]any{
			"bin":   "/default/claude",
			"model": "claude-3-opus",
		},
		"planner": map[string]any{
			"model": "claude-3-sonnet",
		},
	}

	settingsBytes, err := json.MarshalIndent(settingsData, "", "  ")
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}

	settingsPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsPath, settingsBytes, 0o644); err != nil {
		t.Fatalf("write settings: %v", err)
	}

	// Load with explicit path.
	settings, err := LoadSettings(&settingsPath)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}

	// Verify claude.bin.
	claude, ok := settings["claude"].(map[string]any)
	if !ok {
		t.Fatal("settings[\"claude\"] is not a map")
	}
	if claude["bin"] != "/default/claude" {
		t.Errorf("claude.bin = %v, want /default/claude", claude["bin"])
	}

	// Verify planner.model.
	planner, ok := settings["planner"].(map[string]any)
	if !ok {
		t.Fatal("settings[\"planner\"] is not a map")
	}
	if planner["model"] != "claude-3-sonnet" {
		t.Errorf("planner.model = %v, want claude-3-sonnet", planner["model"])
	}
}

func TestLoadSettingsClaudeBinOverride(t *testing.T) {
	dir := t.TempDir()

	settingsData := map[string]any{
		"claude": map[string]any{
			"bin": "/default/claude",
		},
	}

	settingsBytes, err := json.MarshalIndent(settingsData, "", "  ")
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}

	settingsPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsPath, settingsBytes, 0o644); err != nil {
		t.Fatalf("write settings: %v", err)
	}

	// Set CLAUDE_BIN env var.
	t.Setenv("CLAUDE_BIN", "/custom/bin/claude")

	settings, err := LoadSettings(&settingsPath)
	if err != nil {
		t.Fatalf("LoadSettings: %v", err)
	}

	claude, ok := settings["claude"].(map[string]any)
	if !ok {
		t.Fatal("settings[\"claude\"] is not a map")
	}
	if claude["bin"] != "/custom/bin/claude" {
		t.Errorf("claude.bin = %v, want /custom/bin/claude", claude["bin"])
	}
}

func TestLoadSettingsNilPath(t *testing.T) {
	// With nil path, should use SCHEDULER_SETTINGS env or default.
	// Set SCHEDULER_SETTINGS to a temp file.
	dir := t.TempDir()

	settingsData := map[string]any{
		"test": "value",
	}

	settingsBytes, err := json.MarshalIndent(settingsData, "", "  ")
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}

	settingsPath := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(settingsPath, settingsBytes, 0o644); err != nil {
		t.Fatalf("write settings: %v", err)
	}

	t.Setenv("SCHEDULER_SETTINGS", settingsPath)

	settings, err := LoadSettings(nil)
	if err != nil {
		t.Fatalf("LoadSettings(nil): %v", err)
	}

	if val, ok := settings["test"].(string); !ok || val != "value" {
		t.Errorf("settings[\"test\"] = %v, want \"value\"", settings["test"])
	}
}
