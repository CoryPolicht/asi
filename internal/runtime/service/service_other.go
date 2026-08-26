//go:build !windows && !linux && !darwin

package service

// Stubs for platforms without a service backend. Mirrors service.py's
// "unsupported platform" behavior.
func registerPlatform(daemonCmd string, argsList []string, runner Runner) int {
	return errUnsupportedPlatform("unsupported")
}
func unregisterPlatform(runner Runner) int { return 0 }
func statusPlatform(runner Runner) string  { return "unknown" }

func registerWatchdogPlatform(runner Runner) int   { return 0 }
func unregisterWatchdogPlatform(runner Runner) int { return 0 }
