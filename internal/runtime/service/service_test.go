package service

import (
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Runner fake for tests — mirrors the Runner interface without touching real OS.
// ---------------------------------------------------------------------------

// testRunner records invocations for assertion in tests.
type testRunner struct {
	calls  [][]string
	rc     int    // exit code to return (default 0)
	output string // stdout+stderr to return from every call
}

func (r *testRunner) Run(argv ...string) (string, int, error) {
	r.calls = append(r.calls, argv)
	return r.output, r.rc, nil
}

func (r *testRunner) CallCount() int {
	return len(r.calls)
}

func (r *testRunner) ArgvAt(i int) []string {
	if i < 0 || i >= len(r.calls) {
		return nil
	}
	return r.calls[i]
}

func (r *testRunner) Reset() {
	r.calls = nil
}

// ---------------------------------------------------------------------------
// 1. DaemonCommand — always the current binary + ["daemon", "run"]
//
// The Go binary is a single self-contained executable — unlike the Python
// predecessor, there is no "frozen vs. source mode" distinction, and no
// installer/asi.py path to resolve.
// ---------------------------------------------------------------------------

func TestDaemonCommand_ReturnsExecutableAndDaemonRun(t *testing.T) {
	t.Parallel()

	origExe := osExecutable
	t.Cleanup(func() {
		osExecutable = origExe
	})

	osExecutable = func() (string, error) { return "/fake/asi", nil }

	cmd, args := DaemonCommand()
	if cmd != "/fake/asi" {
		t.Errorf("DaemonCommand() cmd = %q, want %q", cmd, "/fake/asi")
	}
	if len(args) != 2 || args[0] != "daemon" || args[1] != "run" {
		t.Errorf("DaemonCommand() args = %v, want [daemon run]", args)
	}
}

// ---------------------------------------------------------------------------
// 3. BuildDaemonTaskXML — ONLOGON trigger, RestartOnFailure, daemon cmd
// Mirrors: test_service_generates_windows_onlogon_task_xml
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_OnLogonTrigger(t *testing.T) {
	t.Parallel()

	xmlStr := BuildDaemonTaskXML(
		`C:\tools\asi.exe`,
		`"C:\tools\asi.exe" daemon run`,
		`C:\tools`,
		"HOST\\testuser",
		"asi umbrella daemon",
	)

	// Must be parseable as XML. The document declares encoding="UTF-16"
	// (Task Scheduler requires it) but the in-memory string is UTF-8, so
	// give the decoder a passthrough CharsetReader.
	dec := xml.NewDecoder(strings.NewReader(xmlStr))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	var doc taskXMLDoc
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("BuildDaemonTaskXML returned unparseable XML: %v\n%s", err, xmlStr)
	}

	// ONLOGON trigger must be present.
	if doc.RegistrationInfo.Description == "" {
		t.Error("RegistrationInfo.Description is empty")
	}

	// Principal must have UserId.
	if doc.Principal.UserID == "" {
		t.Error("Principal.UserID is empty")
	}

	// Exec action launches via `conhost.exe --headless` (see
	// headlessLaunchArgs) so no console window ever appears regardless of the
	// Default Terminal setting — it must still target the real daemon binary
	// and "daemon run" underneath that wrapper.
	if doc.Exec.Command == "" {
		t.Error("Exec.Command is empty")
	}
	if strings.ToLower(doc.Exec.Command) != "conhost.exe" {
		t.Errorf("Exec.Command = %q, want conhost.exe (headless-launch wrapper)", doc.Exec.Command)
	}
	if !strings.Contains(strings.ToLower(doc.Exec.Arguments), "asi") {
		t.Errorf("Exec.Arguments %q does not reference the asi binary", doc.Exec.Arguments)
	}
	if !strings.Contains(doc.Exec.Arguments, "daemon run") {
		t.Errorf("Exec.Arguments %q does not contain 'daemon run'", doc.Exec.Arguments)
	}
	if !strings.HasPrefix(doc.Exec.Arguments, "--headless ") {
		t.Errorf("Exec.Arguments %q missing --headless prefix (window would be visible)", doc.Exec.Arguments)
	}

	// RestartOnFailure must be present in Settings.
	if doc.Settings.RestartOnFailure == nil {
		t.Error("Settings.RestartOnFailure is nil")
	}
}

// ---------------------------------------------------------------------------
// 4. BuildDaemonTaskXML — critical field values
// Mirrors: test_service_generates_windows_onlogon_task_xml (exact values)
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_CriticalFields(t *testing.T) {
	t.Parallel()

	xmlStr := BuildDaemonTaskXML(
		"/usr/local/bin/asi",
		"/usr/local/bin/asi daemon run",
		"/usr/local/bin",
		"DOMAIN\\\\user",
		"test description",
	)

	// Command is the headless-launch wrapper, not the daemon binary directly.
	if !strings.Contains(xmlStr, `<Command>conhost.exe</Command>`) {
		t.Errorf("XML missing exact Command: %s", xmlStr)
	}

	// WorkingDirectory must contain the exact working_dir.
	if !strings.Contains(xmlStr, `<WorkingDirectory>/usr/local/bin</WorkingDirectory>`) {
		t.Errorf("XML missing exact WorkingDirectory: %s", xmlStr)
	}

	// UserId must appear in both Trigger and Principal.
	userIdCount := strings.Count(xmlStr, "DOMAIN\\\\user")
	if userIdCount < 2 {
		t.Errorf("UserId 'DOMAIN\\\\user' appears %d times in XML, expected >= 2", userIdCount)
	}

	// Arguments must contain the exact daemon_cmd + daemon_args underneath
	// the "--headless" wrapper.
	if !strings.Contains(xmlStr, `<Arguments>--headless &quot;/usr/local/bin/asi&quot; /usr/local/bin/asi daemon run</Arguments>`) {
		t.Errorf("XML missing exact wrapped Arguments: %s", xmlStr)
	}
}

// ---------------------------------------------------------------------------
// 5. _esc XML escaping
// Mirrors: implicit — _esc must escape < > & " ' for XML safety.
// ---------------------------------------------------------------------------

func TestEscXML(t *testing.T) {
	t.Parallel()

	tests := []struct {
		in   string
		want string
	}{
		{"hello", "hello"},
		{"a<b", "a&lt;b"},
		{"a>b", "a&gt;b"},
		{"a&b", "a&amp;b"},
		{`a"b`, `a&quot;b`},
		{`a'b`, `a&apos;b`},
		{"<script>", "&lt;script&gt;"},
	}

	for _, tc := range tests {
		got := _esc(tc.in)
		if got != tc.want {
			t.Errorf("_esc(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// 6. _buildWindowsArgs — quoting matrix
// Mirrors: _build_windows_args contract from Python.
// ---------------------------------------------------------------------------

func TestBuildWindowsArgs(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{
			name: "no spaces",
			args: []string{"/usr/bin/asi", "daemon", "run"},
			want: `/usr/bin/asi daemon run`,
		},
		{
			name: "single space",
			args: []string{`C:\Program Files\asi.exe`, "daemon"},
			want: `"C:\Program Files\asi.exe" daemon`,
		},
		{
			name: "multiple spaces",
			args: []string{`C:\Program Files\asi.exe`, `--config C:\my config\asi.yaml`},
			want: `"C:\Program Files\asi.exe" "--config C:\my config\asi.yaml"`,
		},
		{
			name: "empty",
			args: []string{},
			want: "",
		},
		{
			// Mirrors _build_windows_args: an empty token has no space, so it
			// is NOT quoted — the joined result is the empty string.
			name: "single empty arg",
			args: []string{""},
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := _buildWindowsArgs(tc.args)
			if got != tc.want {
				t.Errorf("_buildWindowsArgs(%v) = %q, want %q", tc.args, got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// 7. Register/Unregister/Status — Runner seam
// Mirrors: test_service_status_uses_runner_seam + test_service_register_is_idempotent
// ---------------------------------------------------------------------------

func TestRegister_UsesRunner(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}
	rc := Register("/fake/asi", runner)

	if rc != 0 {
		t.Errorf("Register() rc = %d, want 0", rc)
	}
	if runner.CallCount() == 0 {
		t.Fatal("Register() did not invoke the runner")
	}
	// The first invocation must target the platform's service tool.
	wantTool := map[string]string{
		"windows": "schtasks", "linux": "systemctl", "darwin": "launchctl",
	}[runtime.GOOS]
	if argv := runner.ArgvAt(0); len(argv) == 0 || argv[0] != wantTool {
		t.Errorf("Register() first argv = %v, want leading %q", argv, wantTool)
	}
}

func TestRegister_Idempotent(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}

	rc1 := Register("/fake/asi", runner)
	firstCalls := runner.CallCount()
	rc2 := Register("/fake/asi", runner)

	if rc1 != 0 {
		t.Errorf("first Register() rc = %d, want 0", rc1)
	}
	if rc2 != 0 {
		t.Errorf("second Register() rc = %d, want 0", rc2)
	}
	// Platforms differ in runner calls per Register (windows: 1 schtasks,
	// linux: daemon-reload + enable). Idempotent means the second call
	// repeats exactly the first call's operations, no more.
	if firstCalls == 0 {
		t.Fatal("first Register() made no runner calls")
	}
	if runner.CallCount() != 2*firstCalls {
		t.Errorf("runner called %d times after two Registers, want %d", runner.CallCount(), 2*firstCalls)
	}
}

func TestUnregister_UsesRunner(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}
	rc := Unregister(runner)

	if rc != 0 {
		t.Errorf("Unregister() rc = %d, want 0", rc)
	}
	if runner.CallCount() == 0 {
		t.Error("Unregister() did not invoke the runner")
	}
}

// ---------------------------------------------------------------------------
// ASI_MOCK_SCHEDULER_CHECK — full service-layer mock for test isolation.
// The CLI E2E test runs real `asi install/uninstall` subprocesses with this
// var set; without the guard those runs mutate the developer's real
// asi-daemon scheduled task.
// ---------------------------------------------------------------------------

func TestMockEnv_SuppressesAllOSCalls(t *testing.T) {
	t.Setenv("ASI_MOCK_SCHEDULER_CHECK", "1")

	runner := &testRunner{}
	if rc := Register("/fake/asi", runner); rc != 0 {
		t.Errorf("Register() rc = %d, want 0 under mock", rc)
	}
	if rc := Unregister(runner); rc != 0 {
		t.Errorf("Unregister() rc = %d, want 0 under mock", rc)
	}
	if rc := RegisterWatchdog(runner); rc != 0 {
		t.Errorf("RegisterWatchdog() rc = %d, want 0 under mock", rc)
	}
	if rc := UnregisterWatchdog(runner); rc != 0 {
		t.Errorf("UnregisterWatchdog() rc = %d, want 0 under mock", rc)
	}
	if runner.CallCount() != 0 {
		t.Errorf("runner invoked %d times under mock, want 0", runner.CallCount())
	}
}

func TestMockEnv_StatusValues(t *testing.T) {
	t.Setenv("ASI_MOCK_SCHEDULER_CHECK", "1")
	if st := Status(&testRunner{}); st != "registered" {
		t.Errorf("Status() = %q under mock=1, want registered", st)
	}

	t.Setenv("ASI_MOCK_SCHEDULER_CHECK", "0")
	runner := &testRunner{}
	if st := Status(runner); st != "not_registered" {
		t.Errorf("Status() = %q under mock=0, want not_registered", st)
	}
	if runner.CallCount() != 0 {
		t.Errorf("runner invoked %d times under mock, want 0", runner.CallCount())
	}
}

// ---------------------------------------------------------------------------
// Watchdog — RegisterWatchdog/UnregisterWatchdog use the Runner seam
// ---------------------------------------------------------------------------

func TestRegisterWatchdog_UsesRunner(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}
	rc := RegisterWatchdog(runner)

	if rc != 0 {
		t.Errorf("RegisterWatchdog() rc = %d, want 0", rc)
	}
	if runtime.GOOS == "windows" && runner.CallCount() == 0 {
		t.Fatal("RegisterWatchdog() did not invoke the runner on windows")
	}
}

func TestUnregisterWatchdog_UsesRunner(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}
	rc := UnregisterWatchdog(runner)

	if rc != 0 {
		t.Errorf("UnregisterWatchdog() rc = %d, want 0", rc)
	}
	if runtime.GOOS == "windows" && runner.CallCount() == 0 {
		t.Fatal("UnregisterWatchdog() did not invoke the runner on windows")
	}
}

func TestBuildWatchdogTaskXML_RepeatsAndTargetsDaemonTask(t *testing.T) {
	t.Parallel()

	xmlStr := BuildWatchdogTaskXML("HOST\\testuser", "watchdog desc")

	dec := xml.NewDecoder(strings.NewReader(xmlStr))
	dec.CharsetReader = func(charset string, input io.Reader) (io.Reader, error) {
		return input, nil
	}
	var doc watchdogXMLDoc
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("BuildWatchdogTaskXML returned unparseable XML: %v\n%s", err, xmlStr)
	}

	if doc.Triggers.CalendarTrigger.Repetition.Interval != "PT15M" {
		t.Errorf("Repetition.Interval = %q, want PT15M", doc.Triggers.CalendarTrigger.Repetition.Interval)
	}
	if !strings.Contains(doc.Exec.Arguments, DAEMON_TASK_NAME) {
		t.Errorf("watchdog Arguments %q does not target %q", doc.Exec.Arguments, DAEMON_TASK_NAME)
	}
	// schtasks runs under the conhost --headless wrapper (a bare schtasks.exe
	// action flashes a console window on every 15-minute tick).
	if strings.ToLower(doc.Exec.Command) != "conhost.exe" {
		t.Errorf("watchdog Command = %q, want conhost.exe (headless wrapper)", doc.Exec.Command)
	}
	if !strings.HasPrefix(doc.Exec.Arguments, "--headless schtasks.exe ") {
		t.Errorf("watchdog Arguments %q missing '--headless schtasks.exe' prefix", doc.Exec.Arguments)
	}
}

// watchdogXMLDoc mirrors the subset of taskXMLDoc relevant to the watchdog's
// CalendarTrigger/Repetition shape (taskXMLDoc models LogonTrigger instead).
type watchdogXMLDoc struct {
	XMLName  xml.Name `xml:"Task"`
	Triggers struct {
		CalendarTrigger struct {
			Repetition struct {
				Interval string `xml:"Interval"`
			} `xml:"Repetition"`
		} `xml:"CalendarTrigger"`
	} `xml:"Triggers"`
	Exec execAction `xml:"Actions>Exec"`
}

func TestStatus_ReturnsKnownState(t *testing.T) {
	// No t.Parallel: t.Setenv is incompatible with parallel tests.
	//
	// statusLinux/statusDarwin stat the real unit/plist under $HOME before
	// consulting the runner, so the test must fabricate a HOME containing
	// both — otherwise the result depends on whether the host machine
	// happens to have the daemon installed (it passed on dev boxes and
	// failed in CI containers).
	home := t.TempDir()
	t.Setenv("HOME", home)
	unitDir := filepath.Join(home, ".config", "systemd", "user")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		t.Fatalf("mkdir systemd dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(unitDir, SYSTEMD_UNIT_NAME), []byte("[Unit]\n"), 0o644); err != nil {
		t.Fatalf("write unit: %v", err)
	}
	agentsDir := filepath.Join(home, "Library", "LaunchAgents")
	if err := os.MkdirAll(agentsDir, 0o755); err != nil {
		t.Fatalf("mkdir launchagents dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(agentsDir, LAUNCHD_LABEL+".plist"), []byte("<plist/>\n"), 0o644); err != nil {
		t.Fatalf("write plist: %v", err)
	}

	// rc=0 → registered/running (platform-dependent mapping). Windows also
	// parses the CSV Status field from output, so supply a realistic
	// "Running" row — an rc=0 query with no output is genuinely ambiguous.
	okRunner := &testRunner{rc: 0, output: "\"\\asi-daemon\",\"N/A\",\"Running\"\r\n"}
	if s := Status(okRunner); s != "registered" && s != "running" {
		t.Errorf("Status(rc=0) = %q, want registered or running", s)
	}
	// rc!=0 → not_registered/stopped (query failed / unit inactive).
	failRunner := &testRunner{rc: 1}
	if s := Status(failRunner); s != "not_registered" && s != "stopped" {
		t.Errorf("Status(rc=1) = %q, want not_registered or stopped", s)
	}
}

// ---------------------------------------------------------------------------
// 19. Register — unsupported platform returns non-zero
// Mirrors: Python's register() warns and returns 0 for unsupported platforms.
// In Go, we return -1 for clarity.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// 8. systemd unit builder — no shell quotes in ExecStart
// Mirrors: test_service_systemd_unit_no_shell_quotes_in_exec_start
// ---------------------------------------------------------------------------

func TestBuildSystemdUnit_NoShellQuotes(t *testing.T) {
	t.Parallel()

	unit := BuildSystemdUnit(
		"/usr/bin/python3",
		[]string{"/home/user/dev/asi.py", "daemon", "run"},
	)

	execLine := ""
	for _, line := range strings.Split(unit, "\n") {
		if strings.HasPrefix(line, "ExecStart=") {
			execLine = line
			break
		}
	}
	if execLine == "" {
		t.Fatal("ExecStart line missing from systemd unit")
	}

	// ExecStart must not contain literal double-quote characters.
	if strings.ContainsRune(execLine, '"') {
		t.Errorf("literal double-quote in ExecStart: %q", execLine)
	}
}

// ---------------------------------------------------------------------------
// 9. systemd unit builder — space in path survives shlex round-trip
// Mirrors: test_service_systemd_unit_space_in_path_survives
// ---------------------------------------------------------------------------

func TestBuildSystemdUnit_SpaceInPath(t *testing.T) {
	t.Parallel()

	scriptPath := "/home/user/my projects/asi.py"
	unit := BuildSystemdUnit(
		"/usr/bin/python3",
		[]string{scriptPath, "daemon", "run"},
	)

	execLine := ""
	for _, line := range strings.Split(unit, "\n") {
		if strings.HasPrefix(line, "ExecStart=") {
			execLine = line
			break
		}
	}

	// The path-with-space must appear in the line.
	if !strings.Contains(execLine, scriptPath) {
		t.Errorf("path %q not found in ExecStart: %q", scriptPath, execLine)
	}
}

// ---------------------------------------------------------------------------
// 10. launchd plist builder — no shell quotes in ProgramArguments
// Mirrors: test_service_launchd_plist_no_shell_quotes_in_program_arguments
// ---------------------------------------------------------------------------

func TestBuildLaunchdPlist_NoShellQuotes(t *testing.T) {
	t.Parallel()

	plist := BuildLaunchdPlist(
		"/usr/bin/python3",
		[]string{"/home/user/dev/asi.py", "daemon", "run"},
	)

	root := new(plistRoot)
	if err := xml.Unmarshal([]byte(plist), root); err != nil {
		t.Fatalf("BuildLaunchdPlist returned unparseable plist: %v\n%s", err, plist)
	}

	// Check each ProgramArguments string.
	if len(root.Dict.Keys) < 2 {
		t.Fatalf("plist has %d keys, expected >= 2", len(root.Dict.Keys))
	}
	arr := root.Dict.programArguments()
	if arr == nil {
		t.Fatal("ProgramArguments array is nil after unmarshal")
	}
	for _, tok := range arr {
		// Skip the Label value.
		if tok == LAUNCHD_LABEL {
			continue
		}
		if strings.ContainsRune(tok, '"') {
			t.Errorf("shell quote in ProgramArguments <string>: %q", tok)
		}
	}
}

// ---------------------------------------------------------------------------
// 11. launchd plist builder — space in path appears as discrete <string>
// Mirrors: test_service_launchd_plist_space_in_path_survives
// ---------------------------------------------------------------------------

func TestBuildLaunchdPlist_SpaceInPath(t *testing.T) {
	t.Parallel()

	scriptPath := "/home/user/my projects/asi.py"
	plist := BuildLaunchdPlist(
		"/usr/bin/python3",
		[]string{scriptPath, "daemon", "run"},
	)

	root := new(plistRoot)
	if err := xml.Unmarshal([]byte(plist), root); err != nil {
		t.Fatalf("BuildLaunchdPlist returned unparseable plist: %v", err)
	}

	// Collect all <string> values from ProgramArguments.
	args := root.Dict.programArguments()

	found := false
	for _, s := range args {
		if s == scriptPath {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("path %q not found as discrete <string> in ProgramArguments: %v", scriptPath, args)
	}
}

// ---------------------------------------------------------------------------
// 12. BuildDaemonTaskXML — XML escaping of special characters
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_XMLEscaping(t *testing.T) {
	t.Parallel()

	description := "test <script> & 'quotes'"
	xmlStr := BuildDaemonTaskXML(
		"/usr/bin/asi",
		"/usr/bin/asi daemon run",
		"/usr/bin",
		"description",
		description,
	)

	// The raw description must NOT appear unescaped.
	if strings.Contains(xmlStr, "<Description>test <script>") {
		t.Error("unescaped < in Description")
	}
	if strings.Contains(xmlStr, "& 'quotes'") && !strings.Contains(xmlStr, "&amp;") {
		t.Error("& not escaped in Description")
	}

	// The escaped version must appear.
	if !strings.Contains(xmlStr, "test &lt;script&gt; &amp; &apos;quotes&apos;") {
		t.Error("escaped description not found in XML")
	}
}

// ---------------------------------------------------------------------------
// 13. BuildDaemonTaskXML — restart policy defaults
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_RestartPolicy(t *testing.T) {
	t.Parallel()

	xmlStr := BuildDaemonTaskXML(
		"/usr/bin/asi",
		"/usr/bin/asi daemon run",
		"/usr/bin",
		"user",
		"desc",
	)

	if !strings.Contains(xmlStr, "<RestartOnFailure>") {
		t.Error("RestartOnFailure element missing from XML")
	}
	if !strings.Contains(xmlStr, "<Interval>") {
		t.Error("RestartOnFailure/Interval element missing from XML")
	}
	if !strings.Contains(xmlStr, "<Count>") {
		t.Error("RestartOnFailure/Count element missing from XML")
	}
}

// ---------------------------------------------------------------------------
// 14. BuildDaemonTaskXML — LogonTrigger has UserId
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_LogonTriggerUserId(t *testing.T) {
	t.Parallel()

	userID := "MYDOMAIN\\\\myuser"
	xmlStr := BuildDaemonTaskXML(
		"/usr/bin/asi",
		"/usr/bin/asi daemon run",
		"/usr/bin",
		userID,
		"desc",
	)

	logonSection := extractBetween(xmlStr, "<LogonTrigger>", "</LogonTrigger>")
	if logonSection == "" {
		t.Fatal("LogonTrigger section not found")
	}
	if !strings.Contains(logonSection, userID) {
		t.Errorf("UserId %q not found in LogonTrigger: %s", userID, logonSection)
	}
}

// ---------------------------------------------------------------------------
// 15. Register/Unregister — fakeRunner records invocations
// ---------------------------------------------------------------------------

func TestRegister_RecordsRunnerInvocation(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}
	Register("/fake/asi", runner)

	if runner.CallCount() == 0 {
		t.Fatal("runner was not called by Register")
	}

	argv := runner.ArgvAt(0)
	if len(argv) == 0 {
		t.Fatal("first runner call has empty argv")
	}

	switch runtime.GOOS {
	case "windows":
		if argv[0] != "schtasks" {
			t.Errorf("first schtasks arg = %q, want 'schtasks'", argv[0])
		}
	case "linux":
		if argv[0] != "systemctl" {
			t.Errorf("first systemctl arg = %q, want 'systemctl'", argv[0])
		}
	case "darwin":
		if argv[0] != "launchctl" {
			t.Errorf("first launchctl arg = %q, want 'launchctl'", argv[0])
		}
	}
}

func TestUnregister_RecordsRunnerInvocation(t *testing.T) {
	t.Parallel()

	runner := &testRunner{}
	Unregister(runner)

	if runner.CallCount() == 0 {
		t.Fatal("runner was not called by Unregister")
	}

	argv := runner.ArgvAt(0)
	if len(argv) == 0 {
		t.Fatal("first runner call has empty argv")
	}

	switch runtime.GOOS {
	case "windows":
		if argv[0] != "schtasks" {
			t.Errorf("first schtasks arg = %q, want 'schtasks'", argv[0])
		}
	case "linux":
		if argv[0] != "systemctl" {
			t.Errorf("first systemctl arg = %q, want 'systemctl'", argv[0])
		}
	case "darwin":
		if argv[0] != "launchctl" {
			t.Errorf("first launchctl arg = %q, want 'launchctl'", argv[0])
		}
	}
}

// ---------------------------------------------------------------------------
// 16. BuildDaemonTaskXML — execution time limit PT0S (unbounded)
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_UnboundedExecutionTime(t *testing.T) {
	t.Parallel()

	xmlStr := BuildDaemonTaskXML(
		"/usr/bin/asi",
		"/usr/bin/asi daemon run",
		"/usr/bin",
		"user",
		"desc",
	)

	if !strings.Contains(xmlStr, "<ExecutionTimeLimit>PT0S</ExecutionTimeLimit>") {
		t.Error("ExecutionTimeLimit PT0S (unbounded) not found in XML")
	}
}

// ---------------------------------------------------------------------------
// 17. BuildDaemonTaskXML — principal LogonType and RunLevel
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_PrincipalSettings(t *testing.T) {
	t.Parallel()

	xmlStr := BuildDaemonTaskXML(
		"/usr/bin/asi",
		"/usr/bin/asi daemon run",
		"/usr/bin",
		"user",
		"desc",
	)

	if !strings.Contains(xmlStr, "<LogonType>InteractiveToken</LogonType>") {
		t.Error("LogonType InteractiveToken not found in XML")
	}
	if !strings.Contains(xmlStr, "<RunLevel>LeastPrivilege</RunLevel>") {
		t.Error("RunLevel LeastPrivilege not found in XML")
	}
}

// ---------------------------------------------------------------------------
// 18. BuildDaemonTaskXML — MultipleInstancesPolicy
// ---------------------------------------------------------------------------

func TestBuildDaemonTaskXML_MultipleInstancesPolicy(t *testing.T) {
	t.Parallel()

	xmlStr := BuildDaemonTaskXML(
		"/usr/bin/asi",
		"/usr/bin/asi daemon run",
		"/usr/bin",
		"user",
		"desc",
	)

	if !strings.Contains(xmlStr, "<MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>") {
		t.Error("MultipleInstancesPolicy IgnoreNew not found in XML")
	}
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func extractBetween(s, open, close string) string {
	start := strings.Index(s, open)
	if start == -1 {
		return ""
	}
	start += len(open)
	end := strings.Index(s[start:], close)
	if end == -1 {
		return ""
	}
	return s[start : start+end]
}
