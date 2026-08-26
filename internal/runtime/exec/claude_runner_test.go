package exec

import (
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// Test 1: RunClaude_promptAssembly
// ---------------------------------------------------------------------------

func TestRunClaude_PromptAssembly(t *testing.T) {
	// Tests that RunClaude assembles the prompt correctly:
	// agent_body + "\n\n---\n\n" + header + payload

	agentBody := "You are a test agent."
	mode := "SCHEDULED"
	payload := "Check PRs."

	var capturedPrompt string
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, prompt string, _ string, _ int, _ int, _ int) (string, error) {
		capturedPrompt = prompt
		return "output", nil
	}
	defer func() { claudeRunFn = originalFn }()

	opts := RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      agentBody,
		Mode:           mode,
		Payload:        payload,
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	}

	_, err := RunClaude(opts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedHeader := "MODE: " + mode + "\n\n"
	expectedPrompt := agentBody + "\n\n---\n\n" + expectedHeader + payload

	if capturedPrompt != expectedPrompt {
		t.Errorf("unexpected prompt:\ngot:  %q\nwant: %q", capturedPrompt, expectedPrompt)
	}
}

// ---------------------------------------------------------------------------
// Test 2: RunClaude_agentBodyAppearsInPrompt
// ---------------------------------------------------------------------------

func TestRunClaude_AgentBodyAppearsInPrompt(t *testing.T) {
	// Confirms the agent body is present in the constructed prompt.

	agentBody := "agent body text with special chars: <>&\"'"
	payload := "do something"

	var capturedPrompt string
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, prompt string, _ string, _ int, _ int, _ int) (string, error) {
		capturedPrompt = prompt
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      agentBody,
		Payload:        payload,
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !strings.Contains(capturedPrompt, agentBody) {
		t.Errorf("agent body not found in prompt; prompt: %q", capturedPrompt)
	}
}

// ---------------------------------------------------------------------------
// Test 3: RunClaude_modeHeaderAppearsInPrompt
// ---------------------------------------------------------------------------

func TestRunClaude_ModeHeaderAppearsInPrompt(t *testing.T) {
	// Confirms the MODE: header appears when mode is non-empty.

	mode := "INVESTIGATE"
	payload := "Look at logs"

	var capturedPrompt string
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, prompt string, _ string, _ int, _ int, _ int) (string, error) {
		capturedPrompt = prompt
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Mode:           mode,
		Payload:        payload,
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expectedHeader := "MODE: " + mode + "\n\n"
	if !strings.Contains(capturedPrompt, expectedHeader) {
		t.Errorf("mode header %q not found in prompt: %q", expectedHeader, capturedPrompt)
	}
}

// ---------------------------------------------------------------------------
// Test 4: RunClaude_emptyModeNoHeader
// ---------------------------------------------------------------------------

func TestRunClaude_EmptyModeNoHeader(t *testing.T) {
	// When mode is empty, no MODE: header should appear.

	var capturedPrompt string
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, prompt string, _ string, _ int, _ int, _ int) (string, error) {
		capturedPrompt = prompt
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Mode:           "", // empty mode
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if strings.Contains(capturedPrompt, "MODE:") {
		t.Errorf("MODE: header should not appear when mode is empty; prompt: %q", capturedPrompt)
	}
}

// ---------------------------------------------------------------------------
// Test 5: RunClaude_extraArgsAppendedToCmd
// ---------------------------------------------------------------------------

func TestRunClaude_ExtraArgsAppendedToCmd(t *testing.T) {
	// Tests that ExtraArgs are appended to the claude command.

	var capturedCmd []string
	originalFn := claudeRunFn
	claudeRunFn = func(cmd []string, _ string, _ string, _ int, _ int, _ int) (string, error) {
		capturedCmd = cmd
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		ExtraArgs:      []string{"--model", "sonnet", "--output-format", "json"},
		AgentBody:      "body",
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(capturedCmd) != 5 {
		t.Fatalf("expected 5 cmd elements, got %d: %v", len(capturedCmd), capturedCmd)
	}
	if capturedCmd[0] != "claude" {
		t.Errorf("expected cmd[0]=claude, got %q", capturedCmd[0])
	}
	expectedArgs := []string{"--model", "sonnet", "--output-format", "json"}
	for i, arg := range expectedArgs {
		if capturedCmd[i+1] != arg {
			t.Errorf("expected cmd[%d]=%q, got %q", i+1, arg, capturedCmd[i+1])
		}
	}
}

// ---------------------------------------------------------------------------
// Test 6: RunClaude_firstAttemptSucceeds (retry seam exercised via RunClaude)
// ---------------------------------------------------------------------------

func TestRunClaude_FirstAttemptSucceeds(t *testing.T) {
	// Tests that when the first attempt succeeds, output is returned
	// immediately without retries. We exercise the retry loop inside
	// defaultClaudeRun by injecting a fake via runAttemptFn.

	attemptCount := 0
	wantAttempts := 1
	originalFn := runAttemptFn
	runAttemptFn = func(_ []string, _ string, _ string, _ int) (string, error) {
		attemptCount++
		return "first-success", nil
	}
	defer func() { runAttemptFn = originalFn }()

	output, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    wantAttempts,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output != "first-success" {
		t.Errorf("expected first-success, got %q", output)
	}
	if attemptCount != wantAttempts {
		t.Errorf("expected %d attempt, got %d", wantAttempts, attemptCount)
	}
}

// ---------------------------------------------------------------------------
// Test 7: RunClaude_retriesOnFailure
// ---------------------------------------------------------------------------

func TestRunClaude_RetriesOnFailure(t *testing.T) {
	// Tests that RunClaude retries up to maxAttempts when all attempts
	// fail, returning an error with the max-attempts message.
	// We inject a fake via runAttemptFn to exercise the retry loop inside
	// defaultClaudeRun.

	attemptCount := 0
	originalFn := runAttemptFn
	runAttemptFn = func(_ []string, _ string, _ string, _ int) (string, error) {
		attemptCount++
		return "", &testRetryError{msg: "attempt-" + string(rune('0'+attemptCount)) + " error"}
	}
	defer func() { runAttemptFn = originalFn }()

	maxAttempts := 3
	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    maxAttempts,
	})
	if err == nil {
		t.Fatal("expected error after all retries, got nil")
	}

	if attemptCount != maxAttempts {
		t.Errorf("expected %d attempts, got %d", maxAttempts, attemptCount)
	}

	// Error should mention the max attempts.
	expected := "claude failed after 3 attempt(s)"
	if !strings.Contains(err.Error(), expected) {
		t.Errorf("error should contain %q; got: %s", expected, err.Error())
	}
}

// ---------------------------------------------------------------------------
// Test 8: RunClaude_returnsFirstSuccess
// ---------------------------------------------------------------------------

func TestRunClaude_ReturnsFirstSuccess(t *testing.T) {
	// Tests that the first successful attempt's output is returned,
	// even if subsequent attempts would also succeed.
	// We inject a fake via runAttemptFn to exercise the retry loop.

	attemptCount := 0
	originalFn := runAttemptFn
	runAttemptFn = func(_ []string, _ string, _ string, _ int) (string, error) {
		attemptCount++
		if attemptCount == 1 {
			return "", &testRetryError{msg: "fail-1"}
		}
		return "second-win", nil
	}
	defer func() { runAttemptFn = originalFn }()

	output, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    3,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if output != "second-win" {
		t.Errorf("expected second-win, got %q", output)
	}
	// Should stop after the first success.
	if attemptCount != 2 {
		t.Errorf("expected 2 attempts (stop on first success), got %d", attemptCount)
	}
}

// ---------------------------------------------------------------------------
// Test 9: RunClaude_usesMaxAttempts
// ---------------------------------------------------------------------------

func TestRunClaude_UsesMaxAttempts(t *testing.T) {
	// Tests that RunClaude passes maxAttempts through to claudeRunFn.

	maxAttempts := 5
	var capturedMaxAttempts int
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, _ string, _ string, _ int, maxAttempts int, _ int) (string, error) {
		capturedMaxAttempts = maxAttempts
		return "", &testRetryError{msg: "always fail"}
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    maxAttempts,
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if capturedMaxAttempts != maxAttempts {
		t.Errorf("expected maxAttempts=%d passed to claudeRunFn, got %d", maxAttempts, capturedMaxAttempts)
	}
}

// ---------------------------------------------------------------------------
// Test 10: RunClaude_CwdPassedToFn
// ---------------------------------------------------------------------------

func TestRunClaude_CwdPassedToFn(t *testing.T) {
	// Tests that the Cwd field is passed to claudeRunFn.

	expectedCwd := "/tmp/test-cwd"
	var capturedCwd string
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, _ string, cwd string, _ int, _ int, _ int) (string, error) {
		capturedCwd = cwd
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "body",
		Payload:        "payload",
		Cwd:            expectedCwd,
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if capturedCwd != expectedCwd {
		t.Errorf("expected Cwd=%q, got %q", expectedCwd, capturedCwd)
	}
}

// ---------------------------------------------------------------------------
// Test 11: RunClaude_promptContainsSeparator
// ---------------------------------------------------------------------------

func TestRunClaude_PromptContainsSeparator(t *testing.T) {
	// Tests that the "\n\n---\n\n" separator appears between agent body
	// and the mode header.

	var capturedPrompt string
	originalFn := claudeRunFn
	claudeRunFn = func(_ []string, prompt string, _ string, _ int, _ int, _ int) (string, error) {
		capturedPrompt = prompt
		return "ok", nil
	}
	defer func() { claudeRunFn = originalFn }()

	_, err := RunClaude(RunClaudeOpts{
		ClaudeBin:      "claude",
		AgentBody:      "agent-body",
		Mode:           "TEST",
		Payload:        "payload",
		TimeoutSeconds: 60,
		MaxAttempts:    1,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	separator := "\n\n---\n\n"
	if !strings.Contains(capturedPrompt, separator) {
		t.Errorf("separator %q not found in prompt: %q", separator, capturedPrompt)
	}

	// Verify the separator is between agent body and header.
	parts := strings.Split(capturedPrompt, separator)
	if len(parts) != 2 {
		t.Fatalf("expected exactly 2 parts split by separator, got %d", len(parts))
	}
	if parts[0] != "agent-body" {
		t.Errorf("expected part[0]=agent-body, got %q", parts[0])
	}
	if !strings.HasPrefix(parts[1], "MODE: TEST") {
		t.Errorf("expected part[1] to start with 'MODE: TEST', got %q", parts[1])
	}
}

// testRetryError is a minimal error type for testing retries.
type testRetryError struct {
	msg string
}

func (e *testRetryError) Error() string { return e.msg }
