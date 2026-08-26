package prmon

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// ClaudeRunner wraps headless claude invocation with retry.
// Mirrors claude_runner.py:run() and load_agent_body().
type ClaudeRunner struct {
	ClaudeBin      string
	ExtraArgs      []string
	TimeoutSeconds int
	MaxAttempts    int
	RetryDelaySec  float64
	// FakeRunner is an injection point for testing. When non-nil, it's called
	// instead of exec.CommandContext.
	FakeRunner func(cmd *exec.Cmd) (string, error)
	// CancelCounter is an optional pointer to an int. After Run returns, it
	// holds the number of times the per-attempt cancel was invoked.
	// Used by tests to verify the context leak fix.
	CancelCounter *int
}

// newClaudeRunner is a package-level constructor, overridable in tests.
var newClaudeRunner = NewClaudeRunner

// NewClaudeRunner creates a ClaudeRunner.
func NewClaudeRunner(claudeBin string, extraArgs []string, timeoutSeconds, maxAttempts int, retryDelaySec float64, fakeRunner func(*exec.Cmd) (string, error)) *ClaudeRunner {
	// Guard: MaxAttempts < 1 would skip the loop entirely, leaving lastErr nil
	// and producing a malformed terminal error ("%!s(<nil>)").
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	return &ClaudeRunner{
		ClaudeBin:      claudeBin,
		ExtraArgs:      extraArgs,
		TimeoutSeconds: timeoutSeconds,
		MaxAttempts:    maxAttempts,
		RetryDelaySec:  retryDelaySec,
		FakeRunner:     fakeRunner,
	}
}

// Run invokes claude headlessly. Returns stdout (the agent's reply).
// Mirrors claude_runner.py:run().
func (r *ClaudeRunner) Run(agentBody, mode, payload, cwd string) (string, error) {
	prompt := agentBody + "\n\n---\n\n" + "MODE: " + mode + "\n\n" + payload

	cmdArgs := append([]string{r.ClaudeBin}, r.ExtraArgs...)
	var lastErr error
	var lastStderr bytes.Buffer

	for attempt := 1; attempt <= r.MaxAttempts; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(r.TimeoutSeconds)*time.Second)

		// Execute the attempt and capture the result.
		attemptRun := func() (string, bytes.Buffer, error) {
			// Wrap cancel to count invocations for testing.
			cancelWithCount := func() {
				cancel()
				if r.CancelCounter != nil {
					*r.CancelCounter++
				}
			}
			defer cancelWithCount()

			cmd := exec.CommandContext(ctx, cmdArgs[0])
			cmd.Args = cmdArgs
			cmd.Stdin = strings.NewReader(prompt)
			if cwd != "" {
				cmd.Dir = cwd
			}

			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr

			var err error
			if r.FakeRunner != nil {
				err = r.runWithFake(cmd, &stdout, &stderr)
			} else {
				err = r.runWithReal(cmd, &stdout, &stderr)
			}

			if err == nil {
				return strings.TrimSpace(stdout.String()), stderr, nil
			}

			return "", stderr, err
		}

		output, stderr, err := attemptRun()
		if err == nil {
			return output, nil
		}

		lastErr = err
		if attempt < r.MaxAttempts {
			time.Sleep(time.Duration(r.RetryDelaySec*1000) * time.Millisecond)
		} else {
			// Capture stderr for the error message.
			lastStderr.Reset()
			lastStderr.Write(stderr.Bytes())
		}
	}

	return "", fmt.Errorf("claude failed after %d attempt(s): %s (stderr_tail: %s)", r.MaxAttempts, lastErr, truncate(lastStderr.String(), 500))
}

func (r *ClaudeRunner) runWithReal(cmd *exec.Cmd, stdout, stderr *bytes.Buffer) error {
	return cmd.Run()
}

func (r *ClaudeRunner) runWithFake(cmd *exec.Cmd, stdout, stderr *bytes.Buffer) error {
	output, err := r.FakeRunner(cmd)
	if err != nil {
		stderr.WriteString(truncate(err.Error(), 500))
		return err
	}
	stdout.WriteString(output)
	return nil
}

// LoadAgentBody reads the agent body from primary path, falling back to fallback.
// Mirrors claude_runner.py:load_agent_body().
func LoadAgentBody(primary, fallback string) (string, error) {
	// Try primary first.
	if data, err := readFile(primary); err == nil && len(data) > 0 {
		return string(data), nil
	}
	// Fall back.
	data, err := readFile(fallback)
	if err != nil {
		return "", fmt.Errorf("agent body: neither %s nor %s found", primary, fallback)
	}
	return string(data), nil
}

// readFile is a testable file read.
var readFile = os.ReadFile

// ParseVerdict reads the last VERDICT: line from output.
// Returns (verdict, kv_pairs). Mirrors claude_runner.py:parse_verdict().
func ParseVerdict(output string) (string, map[string]string) {
	verdict := "unknown"
	kvs := make(map[string]string)

	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(strings.ToLower(line), "verdict:") {
			continue
		}
		tail := strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
		parts := strings.Fields(tail)
		if len(parts) > 0 {
			verdict = strings.TrimRight(parts[0], ",")
			for _, part := range parts[1:] {
				if k, v, ok := strings.Cut(part, "="); ok {
					kvs[k] = strings.Trim(v, "\"")
				}
			}
		}
		break
	}
	return verdict, kvs
}

// truncate returns the first n characters of s, or s if shorter.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
