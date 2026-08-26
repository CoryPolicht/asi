package prmon

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// newMockGiteaReviewer returns a *GiteaReviewer backed by an httptest server that serves the
// minimal PR-bundle responses BundlePR needs (a PR object, an empty diff, and empty list
// endpoints), so ExecuteReview/ExecuteAddressFeedback can be exercised in-process without Python.
func newMockGiteaReviewer(t *testing.T) *GiteaReviewer {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, ".diff"):
			_, _ = w.Write([]byte("diff --git a/x b/x\n"))
		case strings.Contains(r.URL.Path, "/pulls/") && !strings.Contains(r.URL.Path, "/files") &&
			!strings.Contains(r.URL.Path, "/reviews") && !strings.Contains(r.URL.Path, "/commits"):
			_, _ = w.Write([]byte(`{"number":1,"title":"T","state":"open","body":"",` +
				`"base":{"ref":"main","sha":"base1234"},"head":{"ref":"feature","sha":"head1234"}}`))
		case strings.Contains(r.URL.Path, "/issues/") && strings.Contains(r.URL.Path, "/comments") && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":1,"html_url":"http://example/c/1"}`))
		default:
			// files / reviews / commits / issue comments (GET) → empty list.
			_, _ = w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(server.Close)
	return NewGiteaReviewer(server.URL, "admin", "tok", 1, 0)
}

// TestExecuteAddressFeedback_checkoutPullFailure tests that git checkout and
// git pull errors are surfaced as errors (deliverable 1).
func TestExecuteAddressFeedback_checkoutPullFailure(t *testing.T) {
	// Create a bare repo to act as remote.
	bareDir := t.TempDir()
	bareRepo := filepath.Join(bareDir, "bare.git")
	if err := os.MkdirAll(bareRepo, 0755); err != nil {
		t.Fatalf("mkdir bare: %v", err)
	}
	if _, err := runGitErr(bareRepo, "init", "--bare"); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}

	// Create a working clone with a commit.
	cloneDir := filepath.Join(bareDir, "clone")
	if err := os.MkdirAll(cloneDir, 0755); err != nil {
		t.Fatalf("mkdir clone: %v", err)
	}
	runGit(t, cloneDir, "init")
	runGit(t, cloneDir, "config", "user.email", "test@test.com")
	runGit(t, cloneDir, "config", "user.name", "Test")
	runGit(t, cloneDir, "remote", "add", "origin", bareRepo)

	tmpFile := filepath.Join(cloneDir, "README.md")
	_ = os.WriteFile(tmpFile, []byte("hello"), 0644)
	runGit(t, cloneDir, "add", ".")
	runGit(t, cloneDir, "commit", "-m", "initial")
	runGit(t, cloneDir, "branch", "-m", "main")
	runGit(t, cloneDir, "push", "-u", "origin", "main")

	// Create a local branch that has NO remote tracking branch.
	// git pull --ff-only origin no-remote will fail because there is no
	// remote ref to merge.
	runGit(t, cloneDir, "checkout", "-b", "no-remote")

	// First verify pull actually fails.
	if _, err := runGitErr(cloneDir, "pull", "--ff-only", "origin", "no-remote"); err == nil {
		t.Fatal("expected git pull --ff-only to fail for branch without remote tracking")
	}

	// Reset to main so workspace is clean for the function.
	runGit(t, cloneDir, "checkout", "main")

	settings := map[string]any{
		"claude": map[string]any{
			"bin":          "/dev/null",
			"max_attempts": float64(1),
		},
	}
	repoCfg := map[string]any{
		"local_path":            cloneDir,
		"default_branch":        "main",
		"obsidian_root":         t.TempDir(),
		"obsidian_project_path": "projects/test",
	}
	pr := map[string]any{
		"number": float64(1),
		"head": map[string]any{
			"ref": "no-remote",
		},
	}

	// The git pull fails before the PR bundle is fetched, so the reviewer is never called.
	result, err := ExecuteAddressFeedback("owner", "repo", pr, repoCfg, newMockGiteaReviewer(t), settings, "agent body", false)
	if err == nil {
		t.Fatalf("expected error from git pull failure, got nil; result=%q", result)
	}
	// The error should mention the pull failure.
	if !strings.Contains(err.Error(), "pull") && !strings.Contains(err.Error(), "git") {
		t.Errorf("error should mention pull/git failure, got: %v", err)
	}
}

// TestExecuteAddressFeedback_pushFailure tests that a push failure returns an
// error (not "push_failed", nil) and includes the unpushed commit SHA
// (deliverable 2). Uses FakeRunner to drive the verdict through the claude
// seam so the test genuinely reaches the push path.
func TestExecuteAddressFeedback_pushFailure(t *testing.T) {
	bareDir := t.TempDir()
	bareRepo := filepath.Join(bareDir, "bare.git")
	if err := os.MkdirAll(bareRepo, 0755); err != nil {
		t.Fatalf("mkdir bare: %v", err)
	}
	if _, err := runGitErr(bareRepo, "init", "--bare"); err != nil {
		t.Fatalf("git init --bare: %v", err)
	}

	cloneDir := filepath.Join(bareDir, "clone")
	if err := os.MkdirAll(cloneDir, 0755); err != nil {
		t.Fatalf("mkdir clone: %v", err)
	}
	runGit(t, cloneDir, "init")
	runGit(t, cloneDir, "config", "user.email", "test@test.com")
	runGit(t, cloneDir, "config", "user.name", "Test")
	runGit(t, cloneDir, "remote", "add", "origin", bareRepo)

	tmpFile := filepath.Join(cloneDir, "README.md")
	_ = os.WriteFile(tmpFile, []byte("hello"), 0644)
	runGit(t, cloneDir, "add", ".")
	runGit(t, cloneDir, "commit", "-m", "initial")
	runGit(t, cloneDir, "branch", "-m", "main")
	runGit(t, cloneDir, "push", "-u", "origin", "main")

	// Create a feature branch and push it so pull succeeds.
	runGit(t, cloneDir, "checkout", "-b", "feature")
	runGit(t, cloneDir, "push", "-u", "origin", "feature")

	// Now make a local change on feature (no remote counterpart).
	_ = os.WriteFile(tmpFile, []byte("world"), 0644)
	runGit(t, cloneDir, "add", ".")
	runGit(t, cloneDir, "commit", "-m", "local change")

	// Get the local commit SHA for assertion.
	shaOut, err := runGitErr(cloneDir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("rev-parse: %v", err)
	}
	localSHA := strings.TrimSpace(shaOut)
	if len(localSHA) > 8 {
		localSHA = localSHA[:8]
	}

	// Override newClaudeRunner with a FakeRunner that returns changes_applied.
	oldNewClaudeRunner := newClaudeRunner
	newClaudeRunner = func(claudeBin string, extraArgs []string, timeoutSeconds, maxAttempts int, retryDelaySec float64, fakeRunner func(*exec.Cmd) (string, error)) *ClaudeRunner {
		fake := func(cmd *exec.Cmd) (string, error) {
			return "Reviewed PR #1\n\nVERDICT: changes_applied", nil
		}
		return NewClaudeRunner(claudeBin, extraArgs, timeoutSeconds, maxAttempts, retryDelaySec, fake)
	}
	t.Cleanup(func() { newClaudeRunner = oldNewClaudeRunner })

	// Point ExecuteAddressFeedback at this branch.
	settings := map[string]any{
		"claude": map[string]any{
			"bin":             "/dev/null",
			"max_attempts":    float64(1),
			"timeout_seconds": float64(1),
		},
	}
	repoCfg := map[string]any{
		"local_path":            cloneDir,
		"default_branch":        "main",
		"obsidian_root":         t.TempDir(),
		"obsidian_project_path": "projects/test",
	}
	pr := map[string]any{
		"number": float64(1),
		"head": map[string]any{
			"ref": "feature",
		},
	}

	// Install a pre-receive hook on the bare repo that rejects every push.
	// pre-receive fires only on receive-pack (push), so fetch/pull still
	// succeed and ExecuteAddressFeedback reaches the push step, where the
	// hook forces a genuine, deterministic push failure.
	hookPath := filepath.Join(bareRepo, "hooks", "pre-receive")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatalf("write pre-receive hook: %v", err)
	}

	result, err := ExecuteAddressFeedback("owner", "repo", pr, repoCfg, newMockGiteaReviewer(t), settings, "agent body", false)
	if err == nil {
		t.Fatalf("expected error from push failure, got nil; result=%q", result)
	}
	// The error message should mention the unpushed commit.
	errMsg := err.Error()
	if !strings.Contains(errMsg, "push") {
		t.Errorf("error should mention 'push', got: %v", err)
	}
	if !strings.Contains(errMsg, localSHA) {
		t.Errorf("error should mention unpushed commit %q, got: %v", localSHA, err)
	}
	// The result should NOT be "push_failed" (the old buggy behavior).
	if result == "push_failed" {
		t.Error("result should NOT be the string 'push_failed'; it should be an error")
	}
}

// runGit is a helper that runs git and fails the test on error.
func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	out, err := runGitErr(dir, args...)
	if err != nil {
		t.Fatalf("git %s in %s failed: %v (output: %s)", strings.Join(args, " "), dir, err, out)
	}
	_ = out
}

// runGitErr runs git and returns stdout + error.
func runGitErr(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), err
	}
	return string(out), nil
}
