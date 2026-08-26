//go:build darwin

package service

import (
	"os"
	"path/filepath"
)

func registerDarwin(daemonCmd string, argsList []string, runner Runner) int {
	// Build the launchd plist content.
	plistContent := BuildLaunchdPlist(daemonCmd, argsList)

	// Write to ~/Library/LaunchAgents/com.asi.daemon.plist.
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	agentsDir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		return 1
	}
	plistPath := filepath.Join(agentsDir, LAUNCHD_LABEL+".plist")
	if err := os.WriteFile(plistPath, []byte(plistContent), 0o644); err != nil {
		return 1
	}

	// launchctl unload (idempotent — ignore error if not loaded).
	runner.Run("launchctl", "unload", plistPath)

	// launchctl load.
	_, rc, _ := runner.Run("launchctl", "load", plistPath)
	return rc
}

func unregisterDarwin(runner Runner) int {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", LAUNCHD_LABEL+".plist")
	if _, err := os.Stat(plistPath); err == nil {
		runner.Run("launchctl", "unload", plistPath)
		os.Remove(plistPath)
	}
	return 0
}

func statusDarwin(runner Runner) string {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	plistPath := filepath.Join(home, "Library", "LaunchAgents", LAUNCHD_LABEL+".plist")
	if _, err := os.Stat(plistPath); os.IsNotExist(err) {
		return "not_registered"
	}

	_, rc, _ := runner.Run("launchctl", "list", LAUNCHD_LABEL)
	if rc == 0 {
		return "running"
	}
	return "stopped"
}

// Platform bindings for the shared dispatchers in service.go.
func registerPlatform(daemonCmd string, argsList []string, runner Runner) int {
	return registerDarwin(daemonCmd, argsList, runner)
}
func unregisterPlatform(runner Runner) int { return unregisterDarwin(runner) }
func statusPlatform(runner Runner) string  { return statusDarwin(runner) }

// No watchdog needed on macOS: launchd's KeepAlive (unit.go) already
// respawns the daemon without depending on an interactive logon session.
func registerWatchdogPlatform(runner Runner) int   { return 0 }
func unregisterWatchdogPlatform(runner Runner) int { return 0 }
