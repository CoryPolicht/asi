// Package msg provides output formatting with support for live-output
// suppression and deferred warning collection, ported from
// installer/install_dev_tools/utils.py.
package msg

import (
	"fmt"
	"os"
	"sync"
)

var (
	suppressLiveOutput bool
	warningCollector   []string
	warningCollecting  bool
	mu                 sync.Mutex
)

// SetSuppressLiveOutput toggles suppression of per-line Info output.
// When true, Info becomes a no-op so a deferred summary can own the screen.
func SetSuppressLiveOutput(value bool) {
	mu.Lock()
	defer mu.Unlock()
	suppressLiveOutput = value
}

// Info prints an [install] info message.
// Silently skipped when live output is suppressed.
func Info(message string) {
	mu.Lock()
	suppressed := suppressLiveOutput
	mu.Unlock()

	if suppressed {
		return
	}
	if stdoutIsTTY() {
		fmt.Printf("\033[32m[install] %s\033[0m\n", message)
	} else {
		fmt.Printf("[install] %s\n", message)
	}
}

// StartWarningCollection clears the warning collector and enables capture mode.
// Subsequent Warn calls are appended to the collector until DrainWarnings is
// called.
func StartWarningCollection() {
	mu.Lock()
	defer mu.Unlock()
	warningCollector = warningCollector[:0] // reuse backing array
	warningCollecting = true
}

// DrainWarnings returns collected warnings and disables capture mode.
func DrainWarnings() []string {
	mu.Lock()
	defer mu.Unlock()
	drained := make([]string, len(warningCollector))
	copy(drained, warningCollector)
	warningCollector = warningCollector[:0]
	warningCollecting = false
	return drained
}

// Warn prints an [install] WARN message, or collects it if collection is active.
func Warn(message string) {
	mu.Lock()
	collecting := warningCollecting
	mu.Unlock()

	if collecting {
		mu.Lock()
		warningCollector = append(warningCollector, message)
		mu.Unlock()
		return
	}
	if stdoutIsTTY() {
		fmt.Printf("\033[33m[install] WARN %s\033[0m\n", message)
	} else {
		fmt.Printf("[install] WARN %s\n", message)
	}
}

func stdoutIsTTY() bool {
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
