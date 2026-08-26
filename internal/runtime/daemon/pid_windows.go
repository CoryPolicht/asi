//go:build windows

package daemon

import "golang.org/x/sys/windows"

// isPIDAlivePlatform mirrors _is_pid_alive's Windows branch: OpenProcess +
// GetExitCodeProcess. os.FindProcess always succeeds on Windows and a signal
// probe would kill a live daemon, so query the exit code instead.
func isPIDAlivePlatform(pid int) bool {
	const stillActive = 259

	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		// Access denied means the process exists but we cannot query it —
		// treat as alive (mirrors ERROR_ACCESS_DENIED handling).
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(handle)

	var exitCode uint32
	if err := windows.GetExitCodeProcess(handle, &exitCode); err != nil {
		// Query failed — err on the side of alive; never steal a
		// possibly-live daemon's pidfile.
		return true
	}
	return exitCode == stillActive
}
