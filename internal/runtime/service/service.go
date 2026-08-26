// Package service provides cross-OS single-daemon service registration.
//
// Registers ONE service/task that runs "asi daemon run" on login/boot.
//
// # Platforms
//
// - Windows: Scheduled Task named "asi-daemon" via schtasks /Create /XML.
// - Linux: systemd user unit at ~/.config/systemd/user/asi-daemon.service.
// - macOS: launchd plist at ~/Library/LaunchAgents/com.asi.daemon.plist.
//
// All functions are idempotent (re-runnable).
package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Runner is the seam for executing OS-level service commands.
// Injected in tests to avoid real schtasks/systemctl/launchctl calls.
type Runner interface {
	Run(argv ...string) (output string, exitCode int, err error)
}

// osExecutable is the path to the current OS executable.
// Override in tests.
var osExecutable = os.Executable

// mockEnv returns the value of ASI_MOCK_SCHEDULER_CHECK — the same switch the
// tui status check honours ("1" simulates a registered service, "0" a missing
// one). When set to any non-empty value, this package suppresses ALL real
// schtasks/systemctl/launchctl calls. This is load-bearing for test isolation:
// the CLI E2E test runs real `asi install/uninstall` subprocesses, and without
// this guard those runs register the developer's real asi-daemon task against
// a soon-deleted temp binary and then delete the task outright.
func mockEnv() string {
	return os.Getenv("ASI_MOCK_SCHEDULER_CHECK")
}

// DaemonCommand returns the executable and argument list to launch the ASI
// daemon: the current binary's own path plus ["daemon", "run"].
//
// Unlike the Python predecessor (which distinguished a PyInstaller-frozen
// build from running an interpreter against installer/asi.py), the Go binary
// is always a single self-contained executable — there is no source mode.
func DaemonCommand() (string, []string) {
	exe, _ := osExecutable()
	return exe, []string{"daemon", "run"}
}

// BuildDaemonTaskXML builds a Windows Task Scheduler XML document for the umbrella daemon.
//
// The task uses an ONLOGON trigger with RestartOnFailure so the daemon is
// automatically restarted. The execution time limit is unbounded (PT0S).
//
// This function is pure — no I/O. It is safe to call on any platform.
func BuildDaemonTaskXML(
	daemonCmd,
	daemonArgs,
	workingDir,
	userID,
	description string,
) string {
	return buildDaemonTaskXML(
		daemonCmd,
		daemonArgs,
		workingDir,
		userID,
		description,
		1,      // restartIntervalMinutes
		3,      // restartCount
		"PT0S", // executionTimeLimit
	)
}

func buildDaemonTaskXML(
	daemonCmd,
	daemonArgs,
	workingDir,
	userID,
	description string,
	restartIntervalMinutes,
	restartCount int,
	executionTimeLimit string,
) string {
	riInterval := "PT" + itoa(restartIntervalMinutes) + "M"
	return `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task version="1.2" xmlns="` + TASK_NS + `">` + "\n" +
		`  <RegistrationInfo>` + "\n" +
		`    <Description>` + _esc(description) + `</Description>` + "\n" +
		`  </RegistrationInfo>` + "\n" +
		`  <Triggers>` + "\n" +
		`    <LogonTrigger>` + "\n" +
		`      <Enabled>true</Enabled>` + "\n" +
		`      <UserId>` + _esc(userID) + `</UserId>` + "\n" +
		`    </LogonTrigger>` + "\n" +
		`  </Triggers>` + "\n" +
		`  <Principals>` + "\n" +
		`    <Principal id="Author">` + "\n" +
		`      <UserId>` + _esc(userID) + `</UserId>` + "\n" +
		`      <LogonType>InteractiveToken</LogonType>` + "\n" +
		`      <RunLevel>LeastPrivilege</RunLevel>` + "\n" +
		`    </Principal>` + "\n" +
		`  </Principals>` + "\n" +
		`  <Settings>` + "\n" +
		`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\n" +
		`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\n" +
		`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\n" +
		`    <AllowHardTerminate>true</AllowHardTerminate>` + "\n" +
		`    <StartWhenAvailable>true</StartWhenAvailable>` + "\n" +
		`    <Enabled>true</Enabled>` + "\n" +
		`    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>` + "\n" +
		`    <ExecutionTimeLimit>` + _esc(executionTimeLimit) + `</ExecutionTimeLimit>` + "\n" +
		`    <Priority>7</Priority>` + "\n" +
		`    <RestartOnFailure>` + "\n" +
		`      <Interval>` + riInterval + `</Interval>` + "\n" +
		`      <Count>` + itoa(restartCount) + `</Count>` + "\n" +
		`    </RestartOnFailure>` + "\n" +
		`  </Settings>` + "\n" +
		`  <Actions Context="Author">` + "\n" +
		`    <Exec>` + "\n" +
		`      <Command>conhost.exe</Command>` + "\n" +
		`      <Arguments>` + _esc(headlessLaunchArgs(daemonCmd, daemonArgs)) + `</Arguments>` + "\n" +
		`      <WorkingDirectory>` + _esc(workingDir) + `</WorkingDirectory>` + "\n" +
		`    </Exec>` + "\n" +
		`  </Actions>` + "\n" +
		`</Task>` + "\n"
}

// headlessLaunchArgs builds a conhost.exe command line that launches
// daemonCmd with daemonArgs so no console window ever appears in the
// interactive session Task Scheduler runs it in (LogonType=InteractiveToken).
//
// `conhost.exe --headless <cmd>` hosts the child on a pseudo-console with no
// window at all. This is the only launch shape that stays invisible
// regardless of the user's Default Terminal setting: a `powershell.exe
// -WindowStyle Hidden` wrapper (the previous approach) is itself a console
// app, and when "Let Windows decide" resolves to Windows Terminal the hidden
// hint is ignored and a visible window opens anyway. Launching conhost.exe
// explicitly bypasses that delegation. conhost also lives as long as the
// child, so Task Scheduler reports Running for the daemon's lifetime
// (statusWindows() and the IgnoreNew watchdog guard depend on this). Note
// that `schtasks /End` still only kills the conhost wrapper — the daemon
// itself survives orphaned; stop it via its PID (pidfile in ~/.asi) instead.
func headlessLaunchArgs(daemonCmd, daemonArgs string) string {
	return `--headless "` + daemonCmd + `" ` + daemonArgs
}

// BuildWatchdogTaskXML builds a Windows Task Scheduler XML document for a
// watchdog task that periodically re-triggers DAEMON_TASK_NAME.
//
// The umbrella daemon's own LogonTrigger + RestartOnFailure only covers a
// short crash-loop window (a few retries within the same logon session) — if
// the daemon exits outside that window (e.g. the interactive session that
// spawned it ends), nothing brings it back until the next interactive logon.
// This watchdog closes that gap: it runs `schtasks /Run /TN asi-daemon`
// every 15 minutes, all day. Because the daemon task's
// MultipleInstancesPolicy is IgnoreNew, re-running it while it is already
// alive is a safe no-op — the watchdog does not need to check state first.
//
// This function is pure — no I/O. It is safe to call on any platform.
func BuildWatchdogTaskXML(userID, description string) string {
	return `<?xml version="1.0" encoding="UTF-16"?>` + "\n" +
		`<Task version="1.2" xmlns="` + TASK_NS + `">` + "\n" +
		`  <RegistrationInfo>` + "\n" +
		`    <Description>` + _esc(description) + `</Description>` + "\n" +
		`  </RegistrationInfo>` + "\n" +
		`  <Triggers>` + "\n" +
		`    <CalendarTrigger>` + "\n" +
		`      <StartBoundary>2020-01-01T00:00:00</StartBoundary>` + "\n" +
		`      <Enabled>true</Enabled>` + "\n" +
		`      <ScheduleByDay>` + "\n" +
		`        <DaysInterval>1</DaysInterval>` + "\n" +
		`      </ScheduleByDay>` + "\n" +
		`      <Repetition>` + "\n" +
		`        <Interval>PT15M</Interval>` + "\n" +
		`        <Duration>P1D</Duration>` + "\n" +
		`        <StopAtDurationEnd>false</StopAtDurationEnd>` + "\n" +
		`      </Repetition>` + "\n" +
		`    </CalendarTrigger>` + "\n" +
		`  </Triggers>` + "\n" +
		`  <Principals>` + "\n" +
		`    <Principal id="Author">` + "\n" +
		`      <UserId>` + _esc(userID) + `</UserId>` + "\n" +
		`      <LogonType>InteractiveToken</LogonType>` + "\n" +
		`      <RunLevel>LeastPrivilege</RunLevel>` + "\n" +
		`    </Principal>` + "\n" +
		`  </Principals>` + "\n" +
		`  <Settings>` + "\n" +
		`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\n" +
		`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\n" +
		`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\n" +
		`    <AllowHardTerminate>true</AllowHardTerminate>` + "\n" +
		`    <StartWhenAvailable>true</StartWhenAvailable>` + "\n" +
		`    <Enabled>true</Enabled>` + "\n" +
		`    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>` + "\n" +
		`    <ExecutionTimeLimit>PT2M</ExecutionTimeLimit>` + "\n" +
		`    <Priority>7</Priority>` + "\n" +
		`  </Settings>` + "\n" +
		`  <Actions Context="Author">` + "\n" +
		`    <Exec>` + "\n" +
		// schtasks.exe is a console app; run it under conhost --headless for
		// the same reason as the daemon action above — launched bare in the
		// interactive session, it flashes a terminal window on every
		// 15-minute watchdog tick.
		`      <Command>conhost.exe</Command>` + "\n" +
		`      <Arguments>--headless schtasks.exe /Run /TN ` + _esc(DAEMON_TASK_NAME) + `</Arguments>` + "\n" +
		`    </Exec>` + "\n" +
		`  </Actions>` + "\n" +
		`</Task>` + "\n"
}

// RegisterWatchdog registers (idempotently replaces) the watchdog task that
// periodically restarts the umbrella daemon if it has stopped running.
//
// runner is the OS command executor — when nil, the default Runner is used.
func RegisterWatchdog(runner Runner) int {
	if mockEnv() != "" {
		return 0
	}
	if runner == nil {
		runner = &defaultRunner{}
	}
	return registerWatchdogPlatform(runner)
}

// UnregisterWatchdog removes the watchdog task registration.
//
// Idempotent: safe to call even if the watchdog is not registered.
func UnregisterWatchdog(runner Runner) int {
	if mockEnv() != "" {
		return 0
	}
	if runner == nil {
		runner = &defaultRunner{}
	}
	return unregisterWatchdogPlatform(runner)
}

// Register registers (idempotently replaces) the umbrella daemon service.
//
// daemonCmd is the executable path; when empty, DaemonCommand() is used.
// runner is the OS command executor — when nil, the default Runner is used.
func Register(daemonCmd string, runner Runner) int {
	if mockEnv() != "" {
		return 0
	}
	if runner == nil {
		runner = &defaultRunner{}
	}

	resolvedCmd, argsList := DaemonCommand()
	if daemonCmd != "" {
		resolvedCmd = daemonCmd
	}

	// registerPlatform is supplied by the build-tagged service_*.go file for
	// the current GOOS; unsupported platforms get the stub in service_other.go.
	return registerPlatform(resolvedCmd, argsList, runner)
}

// Unregister removes the umbrella daemon service registration.
//
// Idempotent: safe to call even if the service is not registered.
func Unregister(runner Runner) int {
	if mockEnv() != "" {
		return 0
	}
	if runner == nil {
		runner = &defaultRunner{}
	}

	return unregisterPlatform(runner)
}

// Status returns the registration/runtime status of the umbrella daemon.
//
// Returns one of: "registered", "running", "stopped", "not_registered", "unknown".
func Status(runner Runner) string {
	switch mockEnv() {
	case "":
		// not mocked — fall through to the real platform check
	case "1":
		return "registered"
	default:
		return "not_registered"
	}
	if runner == nil {
		runner = &defaultRunner{}
	}

	return statusPlatform(runner)
}

// defaultRunner executes commands via os/exec.
type defaultRunner struct{}

func (r *defaultRunner) Run(argv ...string) (string, int, error) {
	if len(argv) == 0 {
		return "", 1, fmt.Errorf("service: empty argv")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr != nil {
			return string(out), exitErr.ExitCode(), err
		}
		return string(out), 1, err
	}
	return string(out), 0, nil
}

// errUnsupportedPlatform returns a non-zero exit code for unsupported platforms.
//
//nolint:unused // called from service_other.go (non-linux/darwin/windows build)
func errUnsupportedPlatform(goos string) int {
	// Return -1 to indicate unsupported platform (non-zero = error).
	_ = goos
	return -1
}

// itoa converts an int to a string. Avoids importing strconv.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b strings.Builder
	for n > 0 {
		b.WriteByte(byte('0' + n%10))
		n /= 10
	}
	if neg {
		b.WriteByte('-')
	}
	// Reverse.
	s := b.String()
	runes := []rune(s)
	for i, j := 0, len(runes)-1; i < j; i, j = i+1, j-1 {
		runes[i], runes[j] = runes[j], runes[i]
	}
	return string(runes)
}
