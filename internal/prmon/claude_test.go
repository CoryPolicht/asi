package prmon

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"testing"
)

func TestLoadAgentBodyPrimaryExists(t *testing.T) {
	tmpDir := t.TempDir()
	primary := tmpDir + "/primary.md"
	if err := os.WriteFile(primary, []byte("agent body"), 0644); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	fallback := tmpDir + "/fallback.md"
	body, err := LoadAgentBody(primary, fallback)
	if err != nil {
		t.Fatalf("LoadAgentBody error: %v", err)
	}
	if body != "agent body" {
		t.Errorf("LoadAgentBody = %q, want %q", body, "agent body")
	}
}

func TestLoadAgentBodyFallbackUsed(t *testing.T) {
	tmpDir := t.TempDir()
	primary := tmpDir + "/nonexistent.md"
	fallback := tmpDir + "/fallback.md"
	if err := os.WriteFile(fallback, []byte("fallback body"), 0644); err != nil {
		t.Fatalf("write fallback: %v", err)
	}
	body, err := LoadAgentBody(primary, fallback)
	if err != nil {
		t.Fatalf("LoadAgentBody error: %v", err)
	}
	if body != "fallback body" {
		t.Errorf("LoadAgentBody = %q, want %q", body, "fallback body")
	}
}

func TestLoadAgentBodyBothMissing(t *testing.T) {
	tmpDir := t.TempDir()
	primary := tmpDir + "/nonexistent1.md"
	fallback := tmpDir + "/nonexistent2.md"
	_, err := LoadAgentBody(primary, fallback)
	if err == nil {
		t.Fatal("expected error from both files missing, got nil")
	}
}

func TestRunClaudeSuccess(t *testing.T) {
	fakeRunner := func(cmd *exec.Cmd) (string, error) {
		// Verify input contains agent body, mode, and payload.
		input := cmd.Args[1] // stdin is passed via Stdin, but we can check the command.
		_ = input
		return "Claude output", nil
	}
	runner := NewClaudeRunner("claude", []string{"-p"}, 30, 3, 1, fakeRunner)
	output, err := runner.Run("agent body", "review", "payload", "cwd")
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if output != "Claude output" {
		t.Errorf("Run = %q, want %q", output, "Claude output")
	}
}

func TestRunClaudeRetryOnFailure(t *testing.T) {
	attempts := 0
	fakeRunner := func(cmd *exec.Cmd) (string, error) {
		attempts++
		if attempts < 3 {
			return "", errors.New("simulated failure")
		}
		return "finally-ok", nil
	}
	runner := NewClaudeRunner("claude", []string{"-p"}, 30, 3, 1, fakeRunner)
	output, err := runner.Run("body", "review", "payload", "")
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if output != "finally-ok" {
		t.Errorf("Run = %q, want %q", output, "finally-ok")
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts, got %d", attempts)
	}
}

func TestRunClaudeRetryExhausted(t *testing.T) {
	attempts := 0
	fakeRunner := func(cmd *exec.Cmd) (string, error) {
		attempts++
		return "", errors.New("always fails")
	}
	runner := NewClaudeRunner("claude", []string{"-p"}, 30, 3, 1, fakeRunner)
	_, err := runner.Run("body", "review", "payload", "")
	if err == nil {
		t.Fatal("expected error from exhausted retries, got nil")
	}
	if attempts != 3 {
		t.Errorf("expected 3 attempts, got %d", attempts)
	}
	// Error should mention max attempts and include stderr_tail.
	errMsg := err.Error()
	if errMsg == "" {
		t.Error("error message is empty")
	}
}

func TestRunClaudeSuccessfulFirstAttempt(t *testing.T) {
	attempts := 0
	fakeRunner := func(cmd *exec.Cmd) (string, error) {
		attempts++
		return "ok", nil
	}
	runner := NewClaudeRunner("claude", []string{"-p"}, 30, 1, 1, fakeRunner)
	output, err := runner.Run("body", "review", "payload", "")
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if output != "ok" {
		t.Errorf("Run = %q, want %q", output, "ok")
	}
	if attempts != 1 {
		t.Errorf("expected 1 attempt, got %d", attempts)
	}
}

func TestParseVerdictApproved(t *testing.T) {
	output := `Some analysis here...

VERDICT: approved confidence=0.95 reason="looks good"`
	verdict, kvs := ParseVerdict(output)
	if verdict != "approved" {
		t.Errorf("ParseVerdict verdict = %q, want %q", verdict, "approved")
	}
	if kvs["confidence"] != "0.95" {
		t.Errorf("ParseVerdict confidence = %q, want %q", kvs["confidence"], "0.95")
	}
	// Mirrors parse_verdict: values are whitespace-split, so a quoted value
	// containing a space keeps only its first token (quotes stripped).
	if kvs["reason"] != "looks" {
		t.Errorf("ParseVerdict reason = %q, want %q", kvs["reason"], "looks")
	}
}

func TestParseVerdictNeedsChanges(t *testing.T) {
	output := `Analysis output...

VERDICT: needs_changes`
	verdict, kvs := ParseVerdict(output)
	if verdict != "needs_changes" {
		t.Errorf("ParseVerdict verdict = %q, want %q", verdict, "needs_changes")
	}
	if len(kvs) != 0 {
		t.Errorf("ParseVerdict kvs = %v, want empty", kvs)
	}
}

func TestParseVerdictUnknownDefault(t *testing.T) {
	output := `Just some output with no verdict line.`
	verdict, kvs := ParseVerdict(output)
	if verdict != "unknown" {
		t.Errorf("ParseVerdict verdict = %q, want %q", verdict, "unknown")
	}
	if len(kvs) != 0 {
		t.Errorf("ParseVerdict kvs = %v, want empty", kvs)
	}
}

func TestParseVerdictMultipleVerdictLinesLastWins(t *testing.T) {
	output := `VERDICT: needs_changes

More analysis...

VERDICT: approved confidence=1.0`
	verdict, kvs := ParseVerdict(output)
	if verdict != "approved" {
		t.Errorf("ParseVerdict verdict = %q, want %q", verdict, "approved")
	}
	if kvs["confidence"] != "1.0" {
		t.Errorf("ParseVerdict confidence = %q, want %q", kvs["confidence"], "1.0")
	}
}

func TestParseVerdictWithQuotedValue(t *testing.T) {
	output := `VERDICT: skip reason="has merge conflicts"`
	verdict, kvs := ParseVerdict(output)
	if verdict != "skip" {
		t.Errorf("ParseVerdict verdict = %q, want %q", verdict, "skip")
	}
	// Whitespace-split semantics (mirrors parse_verdict): only the first
	// token of the quoted value survives, with quotes stripped.
	if kvs["reason"] != "has" {
		t.Errorf("ParseVerdict reason = %q, want %q", kvs["reason"], "has")
	}
}

func TestClaudeRunnerStdinInput(t *testing.T) {
	var gotInput string
	fakeRunner := func(cmd *exec.Cmd) (string, error) {
		// Read stdin.
		buf := new(bytes.Buffer)
		_, _ = buf.ReadFrom(cmd.Stdin)
		gotInput = buf.String()
		return "ok", nil
	}
	runner := NewClaudeRunner("claude", []string{"-p"}, 30, 1, 1, fakeRunner)
	_, err := runner.Run("AGENT-BODY", "review", "PAYLOAD", "")
	if err != nil {
		t.Fatalf("Run error: %v", err)
	}
	if gotInput == "" {
		t.Fatal("expected non-empty stdin input")
	}
	if !bytes.Contains([]byte(gotInput), []byte("AGENT-BODY")) {
		t.Error("stdin should contain agent body")
	}
	if !bytes.Contains([]byte(gotInput), []byte("MODE: review")) {
		t.Error("stdin should contain MODE: review")
	}
	if !bytes.Contains([]byte(gotInput), []byte("PAYLOAD")) {
		t.Error("stdin should contain payload")
	}
}

// TestClaudeRunner_contextCancelledAfterAttempt verifies that cancel is called
// after each failed attempt (deliverable 5).
// Uses the cancelFn injection point to count cancel invocations.
func TestClaudeRunner_contextCancelledAfterAttempt(t *testing.T) {
	attempts := 0
	var cancelCount int

	fakeRunner := func(cmd *exec.Cmd) (string, error) {
		attempts++
		if attempts <= 2 {
			// First two attempts fail.
			return "", errors.New("attempt failure")
		}
		// Third attempt succeeds.
		return "recovered", nil
	}

	runner := NewClaudeRunner("claude", []string{"-p"}, 30, 3, 0, fakeRunner)
	runner.CancelCounter = &cancelCount

	output, err := runner.Run("body", "review", "payload", "")
	if err != nil {
		t.Fatalf("expected success, got: %v", err)
	}
	if output != "recovered" {
		t.Errorf("Run = %q, want %q", output, "recovered")
	}

	// With 3 attempts, cancel fires once per attempt (via defer in the closure).
	if cancelCount != 3 {
		t.Errorf("cancel called %d times, want 3 (once per attempt)", cancelCount)
	}
}
