package store

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/corypolicht/asi/internal/asihome"
)

// defaultSettingsPath returns the default settings path: <asihome>/settings.json.
func defaultSettingsPath() string {
	return filepath.Join(asihome.Home(), "settings.json")
}

// LoadSettings loads the scheduler settings JSON, applying env-var overrides.
//
// Resolution order for the settings file path:
//
//  1. settingsPath argument when provided.
//  2. $SCHEDULER_SETTINGS environment variable.
//  3. <asihome>/settings.json (default).
//
// After loading, $CLAUDE_BIN overrides settings["claude"]["bin"] when set.
func LoadSettings(settingsPath *string) (map[string]any, error) {
	var resolved string
	if settingsPath != nil && *settingsPath != "" {
		resolved = *settingsPath
	} else if env := os.Getenv("SCHEDULER_SETTINGS"); env != "" {
		resolved = env
	} else {
		resolved = defaultSettingsPath()
	}

	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, err
	}

	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil, err
	}

	// Apply CLAUDE_BIN override.
	if claudeBin := os.Getenv("CLAUDE_BIN"); claudeBin != "" {
		if claude, ok := settings["claude"].(map[string]any); ok {
			claude["bin"] = claudeBin
		}
	}

	return settings, nil
}
