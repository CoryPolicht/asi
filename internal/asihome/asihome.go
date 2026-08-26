// Package asihome provides centralized user-space path resolution for the ASI
// runtime, ported from installer/asi_runtime/paths.py.
package asihome

import (
	"fmt"
	"os"
	"path/filepath"
)

// Home returns the ASI user-space root directory.
// Respects $ASI_HOME when set; otherwise ~/.asi.
func Home() string {
	if override := os.Getenv("ASI_HOME"); override != "" {
		return expandHome(override)
	}
	return filepath.Join(expandTilde("~"), ".asi")
}

// SchedulesDir returns the schedule store directory (<asi_home>/schedules).
func SchedulesDir() string {
	return filepath.Join(Home(), "schedules")
}

// StateDir returns the runtime state directory (<asi_home>/state).
func StateDir() string {
	return filepath.Join(Home(), "state")
}

// LogsDir returns the logs directory (<asi_home>/logs).
func LogsDir() string {
	return filepath.Join(Home(), "logs")
}

// ConfigPath returns the ASI config file path (<asi_home>/config.json).
func ConfigPath() string {
	return filepath.Join(Home(), "config.json")
}

// MigrateLegacyStore copies schedule JSON files from the legacy store to
// SchedulesDir(). It is a copy-not-move operation and idempotent at the
// per-file level.
func MigrateLegacyStore() error {
	dest := SchedulesDir()
	src := legacyStore()

	srcInfo, err := os.Stat(src)
	if err != nil || !srcInfo.IsDir() {
		return nil
	}

	if err := os.MkdirAll(dest, 0o755); err != nil {
		return fmt.Errorf("migrate legacy store: create dest %s: %w", dest, err)
	}

	entries, err := os.ReadDir(src)
	if err != nil {
		return fmt.Errorf("migrate legacy store: read dir %s: %w", src, err)
	}

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		target := filepath.Join(dest, entry.Name())
		if _, err := os.Stat(target); err == nil {
			// File already exists — skip (idempotent).
			continue
		}
		srcPath := filepath.Join(src, entry.Name())
		data, err := os.ReadFile(srcPath)
		if err != nil {
			// Skip unreadable files.
			continue
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return fmt.Errorf("migrate legacy store: copy %s -> %s: %w", srcPath, target, err)
		}
	}

	return nil
}

func legacyStore() string {
	if override := os.Getenv("BEB_SCHEDULE_STORE"); override != "" {
		return override
	}
	return filepath.Join(expandTilde("~"), ".config", "bears-eat-beets", "schedules")
}

func expandHome(p string) string {
	if p == "~" {
		home, err := os.UserHomeDir()
		if err == nil {
			return home
		}
		return p
	}
	if len(p) >= 2 && p[0] == '~' && (p[1] == os.PathSeparator || p[1] == '/') {
		home, err := os.UserHomeDir()
		if err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func expandTilde(p string) string {
	return expandHome(p)
}
