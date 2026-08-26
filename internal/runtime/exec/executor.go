package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/corypolicht/asi/internal/asihome"
	"github.com/corypolicht/asi/internal/fsutil"
)

// Exit codes returned by RunDefinition, mirroring the Python executor.
const (
	ExitSuccess      = 0
	ExitRunnerError  = 1 // subprocess timeout / claude failure
	ExitAgentMissing = 3 // agent body not found
	ExitMisconfig    = 4 // command script missing / misconfigured
)

// CommandRunner abstracts subprocess execution so tests can inject a fake.
type CommandRunner interface {
	// Run executes the given argv in a subprocess, returning the exit code.
	// A return code of -1 signals an error that should be surfaced to the
	// caller (timeout, FileNotFoundError, etc.).
	Run(argv []string, opts RunOpts) (int, error)
}

// RunOpts carries the non-argv parameters for a subprocess invocation.
type RunOpts struct {
	Cwd        string
	Env        map[string]string
	Timeout    int // seconds; 0 means no timeout
	CaptureOut bool
}

// computeSchedRoot returns the dev-tools/scheduler directory under the repo
// root. Resolution ladder (checked in order):
//
//	1. ASI_SCHED_ROOT env override if set — treated as the repo root, so
//	   dev-tools/scheduler is appended (same shape as the other branches)
//	   to keep resolveUnderRoot's parents[1] math correct.
//	2. fsutil.FindDevToolsRoot from os.Executable()'s dir, then cwd,
//	   appending dev-tools/scheduler.
//	3. runtime.Caller(0) source-file location as last fallback.
//
// Evaluated lazily (not cached at package init) so ASI_SCHED_ROOT can be
// set at test/runtime — mirroring resolveUnderRoot being called fresh
// each time rather than baked into a package-level constant.
func computeSchedRoot() string {
	if env := os.Getenv("ASI_SCHED_ROOT"); env != "" {
		return filepath.Join(env, "dev-tools", "scheduler")
	}
	// Try FindDevToolsRoot from the executable's directory.
	if exe, err := os.Executable(); err == nil {
		if root, ok := fsutil.FindDevToolsRoot(filepath.Dir(exe)); ok {
			return filepath.Join(root, "dev-tools", "scheduler")
		}
	}
	// Try FindDevToolsRoot from cwd.
	if root, ok := fsutil.FindDevToolsRoot("."); ok {
		return filepath.Join(root, "dev-tools", "scheduler")
	}
	// Last fallback: runtime.Caller(0) source location.
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return filepath.Join(".", "dev-tools", "scheduler")
	}
	repoRoot := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(file))))
	return filepath.Join(repoRoot, "dev-tools", "scheduler")
}

// RunDefinition dispatches a schedule definition and returns an exit code.
//
// Mirrors asi_runtime.executor.run_definition:
//
//	type "command" → _runCommand
//	type "agent"  → _runAgent (default when type is absent)
func RunDefinition(definition map[string]any, settings map[string]any, log Logger) int {
	logDir := getLogDir()
	scheduleType := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", definition["type"])))

	if scheduleType == "command" {
		return runCommand(definition, settings, log, logDir)
	}
	return runAgent(definition, settings, log, logDir)
}

// getLogDir returns the active log/health directory.
// Indirected through a variable so tests can override it.
var getLogDir = func() string {
	return asihome.LogsDir()
}

// cmdRunner is the CommandRunner used by runCommand.
// Overridden in tests to inject a fake.
var cmdRunner CommandRunner = defaultRunner{}

// resolveUnderRoot resolves a value against the repo root when relative.
// Absolute paths pass through unchanged. Mirrors _resolve_under_root:
// repo root is _SCHEDULER_ROOT.parents[1] (two levels above dev-tools/scheduler).
func resolveUnderRoot(value string) string {
	if filepath.IsAbs(value) {
		return value
	}
	repoRoot := filepath.Dir(filepath.Dir(computeSchedRoot()))
	return filepath.Join(repoRoot, value)
}

// ---------------------------------------------------------------------------
// Command executor
// ---------------------------------------------------------------------------

func runCommand(definition map[string]any, settings map[string]any, log Logger, logDir string) int {
	// Ensure log directory exists so health records can be written for
	// misconfiguration errors even before the main run begins.
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		writeHealth(logDir, fmt.Sprintf("%v", definition["name"]), false, fmt.Sprintf("mkdir log dir: %v", err))
		return ExitRunnerError
	}

	name := fmt.Sprintf("%v", definition["name"])
	cmdSpec, _ := definition["command"].(map[string]any)
	scriptRaw := cmdSpec["script"]
	if scriptRaw == nil || fmt.Sprintf("%v", scriptRaw) == "" {
		detail := "command schedule missing 'command.script'"
		log.Error("command_misconfigured", name, map[string]any{"error": detail})
		writeHealth(logDir, name, false, detail)
		return ExitMisconfig
	}

	scriptPath := resolveUnderRoot(fmt.Sprintf("%v", scriptRaw))
	if _, err := os.Stat(scriptPath); os.IsNotExist(err) {
		detail := fmt.Sprintf("dispatcher script not found: %s", scriptPath)
		log.Error("command_script_missing", name, map[string]any{"error": detail})
		writeHealth(logDir, name, false, detail)
		return ExitMisconfig
	}

	cwdRaw := cmdSpec["cwd"]
	var cwd string
	if cwdRaw != nil && fmt.Sprintf("%v", cwdRaw) != "" {
		cwd = resolveUnderRoot(fmt.Sprintf("%v", cwdRaw))
	} else {
		cwd = filepath.Dir(scriptPath)
	}

	var extraArgs []string
	if rawArgs, ok := cmdSpec["args"].([]any); ok {
		for _, a := range rawArgs {
			extraArgs = append(extraArgs, fmt.Sprintf("%v", a))
		}
	}

	// Mirrors _run_command: cmd_spec.get("python") or sys.executable. The Go
	// daemon has no embedded interpreter, so the equivalent of sys.executable
	// is the python on PATH (dispatcher scripts are Python).
	pythonBin, _ := cmdSpec["python"].(string)
	if pythonBin == "" {
		if p, err := exec.LookPath("python"); err == nil {
			pythonBin = p
		} else if p, err := exec.LookPath("python3"); err == nil {
			pythonBin = p
		} else {
			pythonBin = "python"
		}
	}

	timeoutSeconds := 600 // default
	if _, ok := cmdSpec["timeout_seconds"]; !ok {
		if claude, ok := settings["claude"].(map[string]any); ok {
			if to, ok := claude["timeout_seconds"]; ok {
				if v, ok := toInt(to); ok {
					timeoutSeconds = v
				}
			}
		}
	} else if v, ok := toInt(cmdSpec["timeout_seconds"]); ok {
		timeoutSeconds = v
	}

	argv := append([]string{pythonBin}, scriptPath)
	argv = append(argv, extraArgs...)

	log.Info("command_run_start", name, map[string]any{
		"argv": strings.Join(argv, " "),
		"cwd":  cwd,
	})

	childEnv := buildChildEnv(cmdSpec)
	runOpts := RunOpts{
		Cwd:        cwd,
		Timeout:    timeoutSeconds,
		CaptureOut: true,
	}
	if childEnv != nil {
		runOpts.Env = childEnv
	}

	exitCode, err := cmdRunner.Run(argv, runOpts)
	if err != nil {
		detail := fmt.Sprintf("command failed: %v", err)
		log.Error("command_run_failed", name, map[string]any{"error": detail})
		writeHealth(logDir, name, false, detail)
		return ExitRunnerError
	}

	// Write health record.
	detail := fmt.Sprintf("exit %d", exitCode)
	log.Info("command_run_done", name, map[string]any{
		"returncode": exitCode,
	})
	writeHealth(logDir, name, exitCode == 0, detail)
	return exitCode
}

// ---------------------------------------------------------------------------
// Agent executor
// ---------------------------------------------------------------------------

func runAgent(definition map[string]any, settings map[string]any, log Logger, logDir string) int {
	// Mirrors _run_agent: log_dir is created on entry so output/health
	// records always have a home.
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		writeHealth(logDir, fmt.Sprintf("%v", definition["name"]), false, fmt.Sprintf("mkdir log dir: %v", err))
		return ExitRunnerError
	}
	name := fmt.Sprintf("%v", definition["name"])
	agentID := fmt.Sprintf("%v", definition["agent"])
	prompt := fmt.Sprintf("%v", definition["prompt"])

	catalog, _ := settings["catalog"].(map[string]any)
	bodyDir := fmt.Sprintf("%v", catalog["agent_body_dir"])
	targetDir := fmt.Sprintf("%v", catalog["agent_body_target_dir"])

	// Mirrors _run_agent: definition-level model wins, then settings default.
	defaultModel, _ := definition["model"].(string)
	if defaultModel == "" {
		defaultModel, _ = settings["defaults"].(map[string]any)["model"].(string)
	}

	body, model, err := ResolveAgentBody(agentID, bodyDir, targetDir, defaultModel)
	if err != nil {
		log.Error("agent_body_missing", name, map[string]any{
			"agent": agentID,
			"error": err.Error(),
		})
		writeHealth(logDir, name, false, err.Error())
		return ExitAgentMissing
	}

	claudeCfg, _ := settings["claude"].(map[string]any)
	claudeBin, _ := claudeCfg["bin"].(string)
	if claudeBin == "" {
		claudeBin = "claude"
	}

	extraArgsBase, _ := claudeCfg["extra_args_base"].([]any)
	extraArgs := make([]string, 0, len(extraArgsBase)+1)
	for _, a := range extraArgsBase {
		extraArgs = append(extraArgs, fmt.Sprintf("%v", a))
	}
	extraArgs = append(extraArgs, "--model", model)

	timeoutSeconds := 600
	if to, ok := claudeCfg["timeout_seconds"]; ok {
		if v, ok := toInt(to); ok {
			timeoutSeconds = v
		}
	}

	maxAttempts := 1
	if ma, ok := claudeCfg["max_attempts"]; ok {
		if v, ok := toInt(ma); ok {
			maxAttempts = v
		}
	}

	retryDelay := 0
	if rd, ok := claudeCfg["retry_delay_seconds"]; ok {
		if v, ok := toInt(rd); ok {
			retryDelay = v
		}
	}

	log.Info("schedule_run_start", name, map[string]any{
		"agent": agentID,
		"model": model,
	})

	output, err := RunClaude(RunClaudeOpts{
		ClaudeBin:         claudeBin,
		ExtraArgs:         extraArgs,
		AgentBody:         body,
		Mode:              "SCHEDULED",
		Payload:           prompt,
		Cwd:               "",
		TimeoutSeconds:    timeoutSeconds,
		MaxAttempts:       maxAttempts,
		RetryDelaySeconds: retryDelay,
	})
	if err != nil {
		detail := fmt.Sprintf("claude runner failed: %v", err)
		log.Error("schedule_run_failed", name, map[string]any{"error": detail})
		writeHealth(logDir, name, false, detail)
		return ExitRunnerError
	}

	outPath := filepath.Join(logDir, fmt.Sprintf("output-%s.txt", name))
	if err := os.WriteFile(outPath, []byte(output), 0o644); err != nil {
		detail := fmt.Sprintf("write output: %v", err)
		log.Error("output_write_failed", name, map[string]any{"error": detail})
		writeHealth(logDir, name, false, detail)
		return ExitRunnerError
	}

	detail := fmt.Sprintf("%d chars -> %s", len(output), filepath.Base(outPath))
	log.Info("schedule_run_done", name, map[string]any{
		"stdout_chars": len(output),
		"output":       outPath,
	})
	writeHealth(logDir, name, true, detail)
	return ExitSuccess
}

// ---------------------------------------------------------------------------
// Environment helpers
// ---------------------------------------------------------------------------

var varRe = regexp.MustCompile(`\$\{([^}]+)\}`)

// expandVars expands ${VAR} references in value against env.
// Unknown variables are left as-is (no expansion, no error).
func expandVars(value string, env map[string]string) string {
	return varRe.ReplaceAllStringFunc(value, func(m string) string {
		sub := varRe.FindStringSubmatch(m)
		if len(sub) < 2 {
			return m
		}
		if v, ok := env[sub[1]]; ok {
			return v
		}
		return m
	})
}

// loadEnvFile parses a KEY=VALUE file into a map.
// Lines starting with # and blank lines are skipped. A missing file
// returns an empty map.
//
// Values are stripped; a matching surrounding quote pair ("…" or '…')
// is removed so GITEA_TOKEN="abc" yields abc, not "abc".
func loadEnvFile(path string) map[string]string {
	result := make(map[string]string)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return result
		}
		return result // silently ignore other errors
	}
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx < 0 {
			continue
		}
		key := strings.TrimSpace(line[:idx])
		val := strings.TrimSpace(line[idx+1:])
		// Strip a matching outer quote pair.
		if len(val) >= 2 && val[0] == val[len(val)-1] && (val[0] == '"' || val[0] == '\'') {
			val = val[1 : len(val)-1]
		}
		result[key] = val
	}
	return result
}

// buildChildEnv builds the child process environment for a type:command schedule.
//
// Build order:
//
//  1. os.Environ()
//  2. Overlay env_file values (if present).
//  3. Overlay env values (if present), expanding ${VAR} against the child env.
//
// Returns nil when neither env nor env_file is present (preserves subprocess
// default of inheriting the parent environment).
func buildChildEnv(cmdSpec map[string]any) map[string]string {
	hasEnvFile := cmdSpec["env_file"] != nil
	hasEnv := cmdSpec["env"] != nil

	if !hasEnvFile && !hasEnv {
		return nil
	}

	child := make(map[string]string)
	for _, kv := range os.Environ() {
		if i := strings.Index(kv, "="); i > 0 {
			child[kv[:i]] = kv[i+1:]
		}
	}

	if hasEnvFile {
		envFileRaw := cmdSpec["env_file"]
		envFilePath := resolveUnderRoot(fmt.Sprintf("%v", envFileRaw))
		loaded := loadEnvFile(envFilePath)
		for k, v := range loaded {
			child[k] = v
		}
	}

	if hasEnv {
		envRaw, _ := cmdSpec["env"].(map[string]any)
		for key, rawVal := range envRaw {
			child[key] = expandVars(fmt.Sprintf("%v", rawVal), child)
		}
	}

	return child
}

// ---------------------------------------------------------------------------
// Health file writer
// ---------------------------------------------------------------------------

// writeHealth writes a health-check record to healthDir/health-<name>.json.
func writeHealth(healthDir, name string, ok bool, detail string) {
	if err := os.MkdirAll(healthDir, 0o755); err != nil {
		return // best effort
	}
	record := map[string]any{
		"schema_version": float64(1),
		"updated_at":     time.Now().UTC().Format(time.RFC3339),
		"pid":            float64(os.Getpid()),
		"schedule":       name,
		"ok":             ok,
		"detail":         detail,
	}
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(healthDir, fmt.Sprintf("health-%s.json", name)), data, 0o644)
}

// ---------------------------------------------------------------------------
// Default runner (real subprocess)
// ---------------------------------------------------------------------------

type defaultRunner struct{}

func (defaultRunner) Run(argv []string, opts RunOpts) (int, error) {
	if len(argv) == 0 {
		return -1, fmt.Errorf("empty argv")
	}

	var cmd *exec.Cmd
	if opts.Timeout > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(opts.Timeout)*time.Second)
		defer cancel()
		cmd = exec.CommandContext(ctx, argv[0], argv[1:]...)
	} else {
		cmd = exec.Command(argv[0], argv[1:]...)
	}
	cmd.Dir = opts.Cwd
	if opts.Env != nil {
		env := make([]string, 0, len(opts.Env))
		for k, v := range opts.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}

	var stdout, stderr bytes.Buffer
	if opts.CaptureOut {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return exitErr.ExitCode(), err
		}
		return -1, err
	}
	return 0, nil
}

// ---------------------------------------------------------------------------
// Logger interface (mirrors Python logging.Logger)
// ---------------------------------------------------------------------------

// Logger is the minimal logging interface expected by the executor.
type Logger interface {
	Info(msg, key string, args map[string]any)
	Error(msg, key string, args map[string]any)
}

// helper: convert any value to int.
func toInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case float64:
		return int(x), true
	case int64:
		return int(x), true
	}
	return 0, false
}
