package exec

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"
)

// RunClaudeOpts carries the parameters for a headless Claude invocation.
type RunClaudeOpts struct {
	ClaudeBin         string   // path to the claude binary
	ExtraArgs         []string // extra CLI args (e.g. --model <model>)
	AgentBody         string   // resolved agent body text
	Mode              string   // mode label (e.g. "SCHEDULED")
	Payload           string   // user prompt / task
	Cwd               string   // working directory (empty = inherit)
	TimeoutSeconds    int      // per-attempt timeout in seconds
	MaxAttempts       int      // number of retry attempts
	RetryDelaySeconds int      // delay between retries in seconds
}

// claudeRunFn is the function used by RunClaude to invoke claude.
// Overridden in tests to inject a fake.
var claudeRunFn func(cmd []string, prompt string, cwd string, timeoutSeconds int, maxAttempts int, retryDelaySeconds int) (string, error) = defaultClaudeRun

// runAttemptFn is the function used by defaultClaudeRun for each attempt.
// Overridden in tests to inject a fake that counts retries.
var runAttemptFn func(cmd []string, prompt, cwd string, timeoutSeconds int) (string, error)

func defaultClaudeRun(cmd []string, prompt string, cwd string, timeoutSeconds int, maxAttempts int, retryDelaySeconds int) (string, error) {
	var lastErr error
	var output string
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		// runAttemptFn allows tests to inject a fake for each attempt.
		fn := runAttemptFn
		if fn == nil {
			fn = runClaudeAttempt
		}
		output, lastErr = fn(cmd, prompt, cwd, timeoutSeconds)
		if lastErr == nil {
			return output, nil
		}
		if attempt < maxAttempts && retryDelaySeconds > 0 {
			time.Sleep(time.Duration(retryDelaySeconds) * time.Second)
		}
	}
	return "", fmt.Errorf("claude failed after %d attempt(s): %w", maxAttempts, lastErr)
}

// RunClaude invokes claude -p headlessly, concatenating the agent body
// with a mode-prefixed payload and feeding it via stdin.
//
// Mirrors asi_runtime.claude_runner.run:
//
//	prompt = agent_body + "\n\n---\n\n" + header + payload
//	cmd = [claude_bin, *extra_args]
//	stdout → reply
//
// Returns the agent's stdout reply, or an error after all attempts fail.
func RunClaude(opts RunClaudeOpts) (string, error) {
	header := ""
	if opts.Mode != "" {
		header = fmt.Sprintf("MODE: %s\n\n", opts.Mode)
	}
	prompt := opts.AgentBody + "\n\n---\n\n" + header + opts.Payload

	cmd := []string{opts.ClaudeBin}
	cmd = append(cmd, opts.ExtraArgs...)

	return claudeRunFn(cmd, prompt, opts.Cwd, opts.TimeoutSeconds, opts.MaxAttempts, opts.RetryDelaySeconds)
}

// runClaudeAttempt runs a single claude -p attempt.
// Returns (stdout, nil) on success, ("", err) on failure.
func runClaudeAttempt(cmd []string, prompt, cwd string, timeoutSeconds int) (string, error) {
	var stdoutBuf, stderrBuf bytes.Buffer
	ctx := context.Background()
	cancel := func() {}
	if timeoutSeconds > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(timeoutSeconds)*time.Second)
	}
	defer cancel()

	execCmd := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	execCmd.Stdin = bytes.NewReader([]byte(prompt))
	execCmd.Stdout = &stdoutBuf
	execCmd.Stderr = &stderrBuf
	if cwd != "" {
		execCmd.Dir = cwd
	}

	err := execCmd.Run()
	if err != nil {
		return "", err
	}
	return stdoutBuf.String(), nil
}
