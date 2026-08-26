//go:build windows

package service

import (
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
)

func registerWindows(daemonCmd string, argsList []string, runner Runner) int {
	// Build the Windows-style quoted argument string for <Arguments>.
	daemonArgs := _buildWindowsArgs(argsList)

	// Build working directory from the daemon command path.
	workingDir := filepath.Dir(daemonCmd)

	// Get current user identity.
	userID := _currentUser()

	xmlStr := BuildDaemonTaskXML(
		daemonCmd,
		daemonArgs,
		workingDir,
		userID,
		"ASI umbrella daemon — runs all scheduled agents in-process.",
	)

	return createScheduledTaskFromXML(DAEMON_TASK_NAME, xmlStr, runner)
}

func unregisterWindows(runner Runner) int {
	argv := []string{
		"schtasks", "/Delete",
		"/TN", DAEMON_TASK_NAME,
		"/F",
	}
	_, rc, _ := runner.Run(argv...)
	return rc
}

func registerWatchdogWindows(runner Runner) int {
	userID := _currentUser()
	xmlStr := BuildWatchdogTaskXML(
		userID,
		"ASI daemon watchdog — restarts asi-daemon if it is not running.",
	)
	return createScheduledTaskFromXML(DAEMON_WATCHDOG_TASK_NAME, xmlStr, runner)
}

func unregisterWatchdogWindows(runner Runner) int {
	argv := []string{
		"schtasks", "/Delete",
		"/TN", DAEMON_WATCHDOG_TASK_NAME,
		"/F",
	}
	_, rc, _ := runner.Run(argv...)
	return rc
}

// createScheduledTaskFromXML writes xmlStr to a temp UTF-16LE file (Task
// Scheduler v1.2 requires a file, not stdin, and requires UTF-16) and runs
// `schtasks /Create /TN taskName /XML <tmp> /F` via runner.
func createScheduledTaskFromXML(taskName, xmlStr string, runner Runner) int {
	tmpDir := os.TempDir()
	tmpFile, err := os.CreateTemp(tmpDir, "asi-task-*.xml")
	if err != nil {
		return 1
	}
	tmpPath := tmpFile.Name()
	tmpFile.Close()

	// Write as UTF-16LE (Task Scheduler v1.2 requires UTF-16).
	// Prepend BOM.
	bom := []byte{0xFF, 0xFE}
	content := bom
	for _, r := range xmlStr {
		if r > 0xFFFF {
			// Surrogate pair for runes outside BMP.
			r1, r2 := utf16.EncodeRune(r)
			content = append(content, byte(r1&0xFF), byte((r1>>8)&0xFF))
			content = append(content, byte(r2&0xFF), byte((r2>>8)&0xFF))
		} else {
			content = append(content, byte(r&0xFF), byte((r>>8)&0xFF))
		}
	}
	if err := os.WriteFile(tmpPath, content, 0o600); err != nil {
		os.Remove(tmpPath)
		return 1
	}
	defer os.Remove(tmpPath)

	argv := []string{
		"schtasks", "/Create",
		"/TN", taskName,
		"/XML", tmpPath,
		"/F",
	}
	_, rc, _ := runner.Run(argv...)
	return rc
}

func statusWindows(runner Runner) string {
	argv := []string{
		"schtasks", "/Query",
		"/TN", DAEMON_TASK_NAME,
		"/FO", "CSV",
		"/NH",
	}
	out, rc, err := runner.Run(argv...)
	if err != nil || rc != 0 {
		return "not_registered"
	}

	return parseSchtasksStatus(out)
}

// parseSchtasksStatus extracts the Status field from a single-row,
// no-header CSV line produced by `schtasks /Query /FO CSV /NH`:
// "\asi-daemon","N/A","Running"
func parseSchtasksStatus(csvLine string) string {
	line := strings.TrimSpace(csvLine)
	fields := strings.Split(line, ",")
	if len(fields) == 0 {
		return "unknown"
	}
	status := strings.Trim(strings.TrimSpace(fields[len(fields)-1]), `"`)
	switch status {
	case "Running":
		return "running"
	case "":
		return "unknown"
	default:
		return "stopped"
	}
}

// Platform bindings for the shared dispatchers in service.go.
func registerPlatform(daemonCmd string, argsList []string, runner Runner) int {
	return registerWindows(daemonCmd, argsList, runner)
}
func unregisterPlatform(runner Runner) int { return unregisterWindows(runner) }
func statusPlatform(runner Runner) string  { return statusWindows(runner) }

func registerWatchdogPlatform(runner Runner) int   { return registerWatchdogWindows(runner) }
func unregisterWatchdogPlatform(runner Runner) int { return unregisterWatchdogWindows(runner) }
