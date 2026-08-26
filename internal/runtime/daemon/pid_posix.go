//go:build !windows

package daemon

import (
	"os"
	"syscall"
)

// isPIDAlivePlatform mirrors _is_pid_alive's POSIX branch: signal 0 probes
// existence without delivering a signal.
func isPIDAlivePlatform(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	// EPERM means the process exists but belongs to another user.
	return err == syscall.EPERM
}
