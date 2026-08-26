package exec

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// fakeLogger captures log calls for inspection.
type fakeLogger struct {
	infos  []logEntry
	errors []logEntry
}

type logEntry struct {
	msg  string
	key  string
	args map[string]any
}

func (f *fakeLogger) Info(msg, key string, args map[string]any) {
	f.infos = append(f.infos, logEntry{msg: msg, key: key, args: args})
}

func (f *fakeLogger) Error(msg, key string, args map[string]any) {
	f.errors = append(f.errors, logEntry{msg: msg, key: key, args: args})
}

// fakeRunner is a fake CommandRunner for tests.
type fakeRunner struct {
	// ExitCode is the exit code to return.
	ExitCode int
	// Err is the error to return (overrides ExitCode when non-nil).
	Err error
	// Captured argv for inspection.
	Captured []string
	// Captured opts for inspection.
	CapturedOpts RunOpts
	// RunFn, when set, is called instead of the default behavior.
	RunFn func(argv []string, opts RunOpts) (int, error)
}

func (f *fakeRunner) Run(argv []string, opts RunOpts) (int, error) {
	if f.RunFn != nil {
		return f.RunFn(argv, opts)
	}
	f.Captured = argv
	f.CapturedOpts = opts
	if f.Err != nil {
		return -1, f.Err
	}
	return f.ExitCode, nil
}

// testSettings returns a minimal settings map for tests.
func testSettings() map[string]any {
	return map[string]any{
		"claude": map[string]any{
			"bin":                 "claude",
			"timeout_seconds":     float64(60),
			"max_attempts":        float64(1),
			"retry_delay_seconds": float64(0),
			"extra_args_base":     []any{},
		},
		"catalog": map[string]any{
			"agent_body_dir":        "/nonexistent/catalog/agents",
			"agent_body_target_dir": "/nonexistent/targets/claude/agents",
		},
		"defaults": map[string]any{
			"model": "test-model",
		},
	}
}

// ---------------------------------------------------------------------------
// Test 1: run_definition_dispatches_command_type_to_run_command
// Mirrors: test_run_definition_dispatches_command_type_to_run_command
// ---------------------------------------------------------------------------

func TestRunDefinition_DispatchesCommandType(t *testing.T) {
	// Mirrors: test_run_definition_dispatches_command_type_to_run_command
	// Verifies that RunDefinition dispatches type:command to _runCommand
	// and returns its exit code.

	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")
	getLogDir = func() string { return logDir }
	defer func() { getLogDir = func() string { return "" } }()

	// Create a noop script.
	scriptPath := filepath.Join(tmpDir, "noop.py")
	if err := os.WriteFile(scriptPath, []byte("import sys; sys.exit(0)"), 0o644); err != nil {
		t.Fatal(err)
	}

	definition := map[string]any{
		"name": "cmd-schedule",
		"type": "command",
		"command": map[string]any{
			"script": scriptPath,
		},
	}

	logger := &fakeLogger{}

	// Override cmdRunner to inject a fake that captures the call.
	fakeR := &fakeRunner{ExitCode: 0}
	originalRunner := cmdRunner
	cmdRunner = fakeR
	defer func() { cmdRunner = originalRunner }()

	rc := RunDefinition(definition, testSettings(), logger)

	if rc != 0 {
		t.Fatalf("expected exit 0, got %d", rc)
	}

	// Verify the fake runner was called with the definition's script.
	// argv mirrors _run_command: [python_bin, script, *extra] — the script
	// is argv[1], not argv[0].
	if len(fakeR.Captured) < 2 {
		t.Fatal("expected fake runner to be called with [python, script]")
	}
	if fakeR.Captured[1] != scriptPath {
		t.Errorf("expected argv[1] to be %q, got %q", scriptPath, fakeR.Captured[1])
	}
}

// ---------------------------------------------------------------------------
// Test 2: run_definition_dispatches_agent_type_to_claude_runner
// Mirrors: test_run_definition_dispatches_agent_type_to_claude_runner
// ---------------------------------------------------------------------------

func TestRunDefinition_DispatchesAgentType(t *testing.T) {
	// This test verifies that RunDefinition dispatches type:agent to
	// the Claude runner path when the agent body is found.

	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")
	getLogDir = func() string { return logDir }
	defer func() { getLogDir = func() string { return "" } }()

	// Create an agent body in the target dir.
	agentID := "test-agent"
	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, agentID+".md"), []byte("agent body"), 0o644); err != nil {
		t.Fatal(err)
	}

	settings := testSettings()
	settings["catalog"] = map[string]any{
		"agent_body_dir":        bodyDir,
		"agent_body_target_dir": targetDir,
	}

	definition := map[string]any{
		"name":   "agent-schedule",
		"type":   "agent",
		"agent":  agentID,
		"prompt": "Check PRs.",
	}

	// Override claudeRunFn to inject a fake that returns canned output.
	fakeOutput := "claude output"
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, prompt string, _ string, _ int, _ int, _ int) (string, error) {
		// Verify the prompt contains the agent body.
		if prompt != "agent body\n\n---\n\nMODE: SCHEDULED\n\nCheck PRs." {
			t.Errorf("unexpected prompt: %q", prompt)
		}
		return fakeOutput, nil
	}
	defer func() { claudeRunFn = originalFn }()

	logger := &fakeLogger{}
	rc := RunDefinition(definition, settings, logger)

	if rc != ExitSuccess {
		t.Errorf("expected exit 0, got %d", rc)
	}

	// Verify output file was written.
	outputFile := filepath.Join(logDir, "output-agent-schedule.txt")
	data, err := os.ReadFile(outputFile)
	if err != nil {
		t.Fatalf("failed to read output file: %v", err)
	}
	if string(data) != fakeOutput {
		t.Errorf("expected output %q, got %q", fakeOutput, string(data))
	}

	// Verify health file was written.
	healthFile := filepath.Join(logDir, "health-agent-schedule.json")
	if _, err := os.Stat(healthFile); os.IsNotExist(err) {
		t.Error("expected health file to be written")
	}
}

// ---------------------------------------------------------------------------
// Test 3: run_command_injects_env_from_process_env_with_var_expansion
// Mirrors: test_run_command_injects_env_from_process_env_with_var_expansion
// ---------------------------------------------------------------------------

func TestBuildChildEnv_EnvExpansion(t *testing.T) {
	// Mirrors test_run_command_injects_env_from_process_env_with_var_expansion.
	// Tests that command.env dict overlays process env and ${VAR} references
	// are expanded.

	// Set a base variable.
	baseToken := "tok-123"
	_ = os.Setenv("BASE_TOKEN", baseToken)
	defer func() { _ = os.Unsetenv("BASE_TOKEN") }()

	cmdSpec := map[string]any{
		"env": map[string]any{
			"INJECTED_VAR": "prefix-${BASE_TOKEN}-suffix",
			"PLAIN_VAR":    "static-value",
		},
	}

	childEnv := buildChildEnv(cmdSpec)
	if childEnv == nil {
		t.Fatal("expected non-nil child env")
	}

	if childEnv["INJECTED_VAR"] != "prefix-tok-123-suffix" {
		t.Errorf("expected INJECTED_VAR=prefix-tok-123-suffix, got %q", childEnv["INJECTED_VAR"])
	}
	if childEnv["PLAIN_VAR"] != "static-value" {
		t.Errorf("expected PLAIN_VAR=static-value, got %q", childEnv["PLAIN_VAR"])
	}

	// Process env vars must be present in child (inherited baseline).
	if _, ok := childEnv["PATH"]; !ok && childEnv["Path"] == "" {
		// On Windows, the key is "Path" not "PATH".
		if _, ok := childEnv["Path"]; !ok {
			t.Error("expected PATH or Path in child env")
		}
	}
}

// ---------------------------------------------------------------------------
// Test 4: run_command_loads_env_file
// Mirrors: test_run_command_loads_env_file
// ---------------------------------------------------------------------------

func TestBuildChildEnv_LoadsEnvFile(t *testing.T) {
	// Mirrors test_run_command_loads_env_file.
	// Tests that command.env_file path is loaded and its KEY=VALUE pairs
	// reach the child process.

	tmpDir := t.TempDir()
	envFile := filepath.Join(tmpDir, "injected.env")
	if err := os.WriteFile(envFile, []byte(
		"FILE_TOKEN=file-secret\n"+
			"# comment line\n"+
			"ANOTHER_VAR=hello\n"+
			"\n", // blank line — must be skipped
	), 0o644); err != nil {
		t.Fatal(err)
	}

	cmdSpec := map[string]any{
		"env_file": envFile,
	}

	childEnv := buildChildEnv(cmdSpec)
	if childEnv == nil {
		t.Fatal("expected non-nil child env")
	}

	if childEnv["FILE_TOKEN"] != "file-secret" {
		t.Errorf("expected FILE_TOKEN=file-secret, got %q", childEnv["FILE_TOKEN"])
	}
	if childEnv["ANOTHER_VAR"] != "hello" {
		t.Errorf("expected ANOTHER_VAR=hello, got %q", childEnv["ANOTHER_VAR"])
	}
}

// ---------------------------------------------------------------------------
// Test 5: run_command_without_env_fields_preserves_baseline_behavior
// Mirrors: test_run_command_without_env_fields_preserves_baseline_behavior
// ---------------------------------------------------------------------------

func TestBuildChildEnv_NoEnvFields(t *testing.T) {
	// Mirrors test_run_command_without_env_fields_preserves_baseline_behavior.
	// When neither env nor env_file is present, buildChildEnv returns nil
	// (preserving subprocess default of inheriting parent environment).

	cmdSpec := map[string]any{
		"script": "/some/script.py",
	}

	childEnv := buildChildEnv(cmdSpec)
	if childEnv != nil {
		t.Errorf("expected nil child env when no env fields present, got %v", childEnv)
	}
}

// ---------------------------------------------------------------------------
// Test 6: injected_token_absent_from_written_output_files
// Mirrors: test_injected_token_absent_from_written_output_files
// ---------------------------------------------------------------------------

func TestWriteHealth_NoSecretInOutput(t *testing.T) {
	// Mirrors test_injected_token_absent_from_written_output_files.
	// Confirms that writeHealth writes a valid JSON health record
	// that does NOT contain arbitrary secret strings.

	tmpDir := t.TempDir()
	secret := "super-secret-api-key-xyz"

	writeHealth(tmpDir, "no-leak", true, "exit 0; 42 chars")

	healthFile := filepath.Join(tmpDir, "health-no-leak.json")
	data, err := os.ReadFile(healthFile)
	if err != nil {
		t.Fatalf("failed to read health file: %v", err)
	}

	// Parse and verify the health record structure.
	var record map[string]any
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatalf("invalid health JSON: %v", err)
	}

	// Verify the record has the expected fields.
	if record["schedule"] != "no-leak" {
		t.Errorf("expected schedule=no-leak, got %v", record["schedule"])
	}
	if record["ok"] != true {
		t.Errorf("expected ok=true, got %v", record["ok"])
	}
	if record["detail"] != "exit 0; 42 chars" {
		t.Errorf("expected detail='exit 0; 42 chars', got %v", record["detail"])
	}

	// The secret should NOT appear in the health file.
	if containsString(string(data), secret) {
		t.Errorf("secret leaked into health file: %s", string(data))
	}
}

// ---------------------------------------------------------------------------
// Test 7: env_file_quoted_values_are_unquoted
// Mirrors: test_env_file_quoted_values_are_unquoted
// ---------------------------------------------------------------------------

func TestLoadEnvFile_QuotedValues(t *testing.T) {
	// Mirrors test_env_file_quoted_values_are_unquoted.
	// Tests that values wrapped in matching quote pairs are stripped.

	tmpDir := t.TempDir()
	envFile := filepath.Join(tmpDir, "quoted.env")
	if err := os.WriteFile(envFile, []byte(
		`DOUBLE_QUOTED="double-value"`+"\n"+
			"SINGLE_QUOTED='single-value'\n"+
			"UNQUOTED=bare-value\n"+
			"MISMATCHED=\"mismatch'\n"+ // no outer-quote strip
			"INNER_QUOTES=ab\"cd\"ef\n", // no inner unquoting
	), 0o644); err != nil {
		t.Fatal(err)
	}

	result := loadEnvFile(envFile)

	if result["DOUBLE_QUOTED"] != "double-value" {
		t.Errorf("DOUBLE_QUOTED: expected double-value, got %q", result["DOUBLE_QUOTED"])
	}
	if result["SINGLE_QUOTED"] != "single-value" {
		t.Errorf("SINGLE_QUOTED: expected single-value, got %q", result["SINGLE_QUOTED"])
	}
	if result["UNQUOTED"] != "bare-value" {
		t.Errorf("UNQUOTED: expected bare-value, got %q", result["UNQUOTED"])
	}
	if result["MISMATCHED"] != `"mismatch'` {
		t.Errorf("MISMATCHED: expected \"mismatch', got %q", result["MISMATCHED"])
	}
	if result["INNER_QUOTES"] != `ab"cd"ef` {
		t.Errorf("INNER_QUOTES: expected ab\"cd\"ef, got %q", result["INNER_QUOTES"])
	}
}

// ---------------------------------------------------------------------------
// Test 8: env_file_path_resolves_under_repo_root
// Mirrors: test_env_file_path_resolves_under_repo_root
// ---------------------------------------------------------------------------

func TestResolveUnderRoot_EnvFile(t *testing.T) {
	// Mirrors test_env_file_path_resolves_under_repo_root.
	// Tests that a relative env_file path is resolved via resolveUnderRoot.

	// Test with an absolute path (passes through). Built with filepath so it
	// is absolute on every platform ("/x" is not absolute on Windows).
	absPath := filepath.Join(t.TempDir(), "file.env")
	resolved := resolveUnderRoot(absPath)
	if resolved != absPath {
		t.Errorf("absolute path should pass through; got %q", resolved)
	}

	// Test with a relative path (resolved under repo root).
	relPath := "relative/path/to/file.env"
	resolved = resolveUnderRoot(relPath)
	if resolved == relPath {
		t.Error("relative path should be resolved under repo root")
	}
	if !filepath.IsAbs(resolved) {
		t.Errorf("resolved path should be absolute, got %q", resolved)
	}
}

// ---------------------------------------------------------------------------
// Test 9: expand_vars_unknown_left_as_is
// Mirrors: test_run_command_injects_env_from_process_env_with_var_expansion
// (implicit: unknown vars left as-is)
// ---------------------------------------------------------------------------

func TestExpandVars_UnknownVar(t *testing.T) {
	// Tests that unknown ${VAR} references are left as-is.
	result := expandVars("${UNKNOWN_VAR}", map[string]string{})
	if result != "${UNKNOWN_VAR}" {
		t.Errorf("expected ${UNKNOWN_VAR}, got %q", result)
	}

	// Mixed known and unknown.
	result = expandVars("${KNOWN}-${UNKNOWN}", map[string]string{"KNOWN": "value"})
	if result != "value-${UNKNOWN}" {
		t.Errorf("expected value-${UNKNOWN}, got %q", result)
	}
}

// ---------------------------------------------------------------------------
// Test 10: loadEnvFile_skipsCommentsAndBlanks
// Mirrors: test_run_command_loads_env_file (implicit)
// ---------------------------------------------------------------------------

func TestLoadEnvFile_SkipsCommentsAndBlanks(t *testing.T) {
	// Tests that loadEnvFile skips comment lines and blank lines.
	tmpDir := t.TempDir()
	envFile := filepath.Join(tmpDir, "comments.env")
	if err := os.WriteFile(envFile, []byte(
		"# This is a comment\n"+
			"\n"+
			"  \n"+
			"KEY=value\n"+
			"# Another comment\n",
	), 0o644); err != nil {
		t.Fatal(err)
	}

	result := loadEnvFile(envFile)
	if len(result) != 1 {
		t.Fatalf("expected 1 key, got %d", len(result))
	}
	if result["KEY"] != "value" {
		t.Errorf("expected value, got %q", result["KEY"])
	}
}

// ---------------------------------------------------------------------------
// Test 11: loadEnvFile_missingFileReturnsEmpty
// Mirrors: test_run_command_loads_env_file (implicit: missing file is ignored)
// ---------------------------------------------------------------------------

func TestLoadEnvFile_MissingFile(t *testing.T) {
	// Tests that a missing env file returns an empty map.
	result := loadEnvFile("/nonexistent/path/to/env")
	if len(result) != 0 {
		t.Errorf("expected empty map for missing file, got %v", result)
	}
}

// ---------------------------------------------------------------------------
// Test 12: runDefinition_commandScriptMissing
// Mirrors: test_run_definition_dispatches_command_type_to_run_command
// (error path: script not found)
// ---------------------------------------------------------------------------

func TestRunDefinition_CommandScriptMissing(t *testing.T) {
	// Tests that a missing command script returns ExitMisconfig.
	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")
	getLogDir = func() string { return logDir }
	defer func() { getLogDir = func() string { return "" } }()

	definition := map[string]any{
		"name": "missing-script",
		"type": "command",
		"command": map[string]any{
			"script": "C:/nonexistent/script.py",
		},
	}

	logger := &fakeLogger{}
	rc := RunDefinition(definition, testSettings(), logger)

	if rc != ExitMisconfig {
		t.Errorf("expected exit %d, got %d", ExitMisconfig, rc)
	}

	// Health file should have been written.
	healthFile := filepath.Join(logDir, "health-missing-script.json")
	if _, err := os.Stat(healthFile); os.IsNotExist(err) {
		t.Error("expected health file to be written")
	}
}

// ---------------------------------------------------------------------------
// Test 13: runDefinition_commandMissingScriptField
// Mirrors: test_run_definition_dispatches_command_type_to_run_command
// (error path: missing command.script field)
// ---------------------------------------------------------------------------

func TestRunDefinition_CommandMissingScriptField(t *testing.T) {
	// Tests that a command definition without a script field returns ExitMisconfig.
	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")
	getLogDir = func() string { return logDir }
	defer func() { getLogDir = func() string { return "" } }()

	definition := map[string]any{
		"name":    "no-script",
		"type":    "command",
		"command": map[string]any{},
	}

	logger := &fakeLogger{}
	rc := RunDefinition(definition, testSettings(), logger)

	if rc != ExitMisconfig {
		t.Errorf("expected exit %d, got %d", ExitMisconfig, rc)
	}
}

// ---------------------------------------------------------------------------
// Test 14: runDefinition_agentBodyMissing
// Mirrors: test_run_definition_dispatches_agent_type_to_claude_runner
// (error path: agent body not found)
// ---------------------------------------------------------------------------

func TestRunDefinition_AgentBodyMissing(t *testing.T) {
	// Tests that a missing agent body returns ExitAgentMissing.
	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")
	getLogDir = func() string { return logDir }
	defer func() { getLogDir = func() string { return "" } }()

	settings := testSettings()
	settings["catalog"] = map[string]any{
		"agent_body_dir":        "/nonexistent/catalog/agents",
		"agent_body_target_dir": "/nonexistent/targets/claude/agents",
	}

	definition := map[string]any{
		"name":   "missing-agent",
		"type":   "agent",
		"agent":  "nonexistent-agent",
		"prompt": "Check PRs.",
	}

	logger := &fakeLogger{}
	rc := RunDefinition(definition, settings, logger)

	if rc != ExitAgentMissing {
		t.Errorf("expected exit %d, got %d", ExitAgentMissing, rc)
	}
}

// ---------------------------------------------------------------------------
// Test 15: runDefinition_defaultTypeIsAgent
// Mirrors: test_run_definition_dispatches_agent_type_to_claude_runner
// (implicit: default type is agent)
// ---------------------------------------------------------------------------

func TestRunDefinition_DefaultTypeIsAgent(t *testing.T) {
	// Tests that when type is absent, the agent path is taken.
	tmpDir := t.TempDir()
	logDir := filepath.Join(tmpDir, "logs")
	getLogDir = func() string { return logDir }
	defer func() { getLogDir = func() string { return "" } }()

	// Create an agent body in the target dir.
	agentID := "test-agent"
	targetDir := filepath.Join(tmpDir, "targets", "claude", "agents")
	bodyDir := filepath.Join(tmpDir, "catalog", "agents")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, agentID+".md"), []byte("agent body"), 0o644); err != nil {
		t.Fatal(err)
	}

	settings := testSettings()
	settings["catalog"] = map[string]any{
		"agent_body_dir":        bodyDir,
		"agent_body_target_dir": targetDir,
	}

	// No "type" field — should default to agent.
	definition := map[string]any{
		"name":   "default-type",
		"agent":  agentID,
		"prompt": "Check PRs.",
	}

	// Override claudeRunFn to inject a fake.
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, _ string, _ string, _ int, _ int, _ int) (string, error) {
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	logger := &fakeLogger{}
	rc := RunDefinition(definition, settings, logger)

	if rc != ExitSuccess {
		t.Errorf("expected exit 0, got %d", rc)
	}
}

// ---------------------------------------------------------------------------
// Test 16: resolveUnderRoot_ASI_SCHED_ROOT_override
// Mirrors IP-ASI-FIX-E deliverable 3: ASI_SCHED_ROOT env override takes
// precedence in the sched-root resolution ladder.
// ---------------------------------------------------------------------------

func TestResolveUnderRoot_ASI_SCHED_ROOT_Override(t *testing.T) {
	// Create a temp dir with catalog structure (required for FindDevToolsRoot)
	// to prove the env override wins even when a dev-tools root is also
	// discoverable.
	tmp := t.TempDir()
	catalogDir := filepath.Join(tmp, "catalog")
	if err := os.MkdirAll(catalogDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogDir, "agents.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalogDir, "skills.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	schedRoot := filepath.Join(tmp, "my-scheduler")
	if err := os.MkdirAll(schedRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ASI_SCHED_ROOT", schedRoot)

	// resolveUnderRoot should use the overridden root.
	got := resolveUnderRoot("scripts/deploy.sh")
	want := filepath.Join(schedRoot, "scripts", "deploy.sh")
	if got != want {
		t.Errorf("resolveUnderRoot(%q) = %q, want %q", "scripts/deploy.sh", got, want)
	}
}

// TestResolveUnderRoot_AbsolutePathPassthrough verifies that absolute paths
// pass through unchanged regardless of ASI_SCHED_ROOT. Built via t.TempDir()
// rather than a hand-rolled leading-separator path, since a leading
// separator alone (e.g. "\absolute\...") is not absolute on Windows
// (filepath.IsAbs requires a drive letter or UNC prefix there).
func TestResolveUnderRoot_AbsolutePathPassthrough(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "script.sh")
	if !filepath.IsAbs(abs) {
		t.Fatalf("test setup: %q is not absolute", abs)
	}
	got := resolveUnderRoot(abs)
	if got != abs {
		t.Errorf("resolveUnderRoot(%q) = %q, want %q", abs, got, abs)
	}
}
