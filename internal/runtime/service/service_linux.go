//go:build linux

package service

import (
	"os"
	"path/filepath"
)

func registerLinux(daemonCmd string, argsList []string, runner Runner) int {
	// Build the systemd unit file content.
	unitContent := BuildSystemdUnit(daemonCmd, argsList)

	// Write to ~/.config/systemd/user/asi-daemon.service.
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	unitDir := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return 1
	}
	unitPath := filepath.Join(unitDir, SYSTEMD_UNIT_NAME)
	if err := os.WriteFile(unitPath, []byte(unitContent), 0o644); err != nil {
		return 1
	}

	// systemctl --user daemon-reload
	if _, _, err := runner.Run("systemctl", "--user", "daemon-reload"); err != nil {
		return 1
	}

	// systemctl --user enable --now asi-daemon.service
	_, rc, _ := runner.Run("systemctl", "--user", "enable", "--now", SYSTEMD_UNIT_NAME)
	return rc
}

func unregisterLinux(runner Runner) int {
	_, _, _ = runner.Run("systemctl", "--user", "disable", "--now", SYSTEMD_UNIT_NAME)

	// Remove the unit file.
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	unitPath := filepath.Join(home, ".config", "systemd", "user", SYSTEMD_UNIT_NAME)
	_ = os.Remove(unitPath)

	_, _, _ = runner.Run("systemctl", "--user", "daemon-reload")
	return 0
}

func statusLinux(runner Runner) string {
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	unitPath := filepath.Join(home, ".config", "systemd", "user", SYSTEMD_UNIT_NAME)
	if _, err := os.Stat(unitPath); os.IsNotExist(err) {
		return "not_registered"
	}

	_, rc, _ := runner.Run("systemctl", "--user", "is-active", SYSTEMD_UNIT_NAME)
	if rc == 0 {
		return "running"
	}
	return "stopped"
}

// Platform bindings for the shared dispatchers in service.go.
func registerPlatform(daemonCmd string, argsList []string, runner Runner) int {
	return registerLinux(daemonCmd, argsList, runner)
}
func unregisterPlatform(runner Runner) int { return unregisterLinux(runner) }
func statusPlatform(runner Runner) string  { return statusLinux(runner) }

// No watchdog needed on Linux: systemd's Restart=on-failure (unit.go) already
// respawns the daemon without depending on an interactive logon session.
func registerWatchdogPlatform(runner Runner) int   { return 0 }
func unregisterWatchdogPlatform(runner Runner) int { return 0 }
