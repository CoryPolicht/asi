package prmon

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Trust Gate: stale_lock_takedown — a stale lock (old mtime) is taken over
// and a fresh (live) lock returns the distinct held error.
func TestStaleLockTakedown(t *testing.T) {
	tmpDir := t.TempDir()

	// --- stale lock (mtime > 2h old) should be taken over ---
	staleLock := filepath.Join(tmpDir, "stale.lock")
	if err := os.WriteFile(staleLock, []byte("12345"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}
	oldTime := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(staleLock, oldTime, oldTime); err != nil {
		t.Fatalf("setup: %v", err)
	}

	ok, err := acquireLock(staleLock)
	if err != nil {
		t.Fatalf("acquireLock on stale lock returned error: %v", err)
	}
	if !ok {
		t.Fatal("acquireLock on stale lock returned ok=false; expected true (lock taken over)")
	}

	// --- fresh lock held by a live process should return the distinct held error ---
	freshLock := filepath.Join(tmpDir, "fresh.lock")
	if err := os.WriteFile(freshLock, []byte("99999"), 0644); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// mtime is now (fresh) — no Chtimes call needed.

	ok2, err2 := acquireLock(freshLock)
	if err2 == nil {
		t.Fatal("acquireLock on fresh lock returned nil error; expected distinct held-error")
	}
	if ok2 {
		t.Fatal("acquireLock on fresh lock returned ok=true; expected false (lock held)")
	}
	if !errors.Is(err2, errLockHeld) {
		t.Fatalf("fresh-lock error does not wrap errLockHeld: %v", err2)
	}
}

// Trust Gate: stale_lock_release_safe — releaseLock is a no-op-safe removal
// even if the lock file was taken over / already gone.
func TestReleaseLockSafeWhenMissing(t *testing.T) {
	tmpDir := t.TempDir()
	missing := filepath.Join(tmpDir, "does-not-exist.lock")

	// Must not panic and must not error visibly.
	releaseLock(missing)
}

// Trust Gate: malformed_pr_filter_returns_error
// parsePRFilter is the extracted seam Run() uses; testing it directly
// avoids any dependency on Gitea/network/scripts.
func TestParsePRFilterMalformedReturnsError(t *testing.T) {
	cases := []string{
		"test-repo#abc", // non-numeric PR number
		"test-repo#",    // missing PR number
		"test-repo",     // missing '#' separator entirely
		"a#b#123",       // too many '#' separators
	}
	for _, in := range cases {
		t.Run(in, func(t *testing.T) {
			_, _, err := parsePRFilter(in)
			if err == nil {
				t.Fatalf("parsePRFilter(%q) returned nil error; expected error", in)
			}
		})
	}
}

func TestParsePRFilterValid(t *testing.T) {
	cases := map[string]struct {
		repo string
		num  int
	}{
		"test-repo#42":        {"test-repo", 42},
		"homelab/test-repo#7": {"test-repo", 7},
		"":                    {"", 0},
	}
	for in, want := range cases {
		t.Run(in, func(t *testing.T) {
			repo, num, err := parsePRFilter(in)
			if err != nil {
				t.Fatalf("parsePRFilter(%q) returned unexpected error: %v", in, err)
			}
			if repo != want.repo || num != want.num {
				t.Fatalf("parsePRFilter(%q) = (%q, %d); want (%q, %d)", in, repo, num, want.repo, want.num)
			}
		})
	}
}

// Trust Gate: malformed_pr_filter_short_circuits_before_network
// A malformed --pr value returned from Run() must fail before any
// Gitea/network call is made. We assert this by never standing up a
// Gitea server at all — if Run() tried to reach the configured host it
// would get a connection error, not our expected parse error, and the
// test config intentionally points at an address nothing is listening on.
func TestRunMalformedPRFilterShortCircuits(t *testing.T) {
	tmpDir := t.TempDir()

	reposJSON := ReposConfig{
		Defaults: map[string]any{
			"host":          "http://127.0.0.1:1", // nothing listens here
			"reviewer_user": "reviewer-agent",
		},
		Repos: []map[string]any{
			{
				"owner":          "homelab",
				"name":           "test-repo",
				"local_path":     filepath.Join(tmpDir, "local_repo"),
				"default_branch": "main",
			},
		},
	}
	reposPath := filepath.Join(tmpDir, "repos.json")
	reposBytes, _ := json.Marshal(reposJSON)
	_ = os.WriteFile(reposPath, reposBytes, 0644)

	settingsPath := filepath.Join(tmpDir, "settings.json")
	_ = os.WriteFile(settingsPath, marshalSettings(t, tmpDir), 0644)

	setupPRMonRoot(t, tmpDir)

	_ = os.Setenv("GITEA_TOKEN", "fake-token")
	defer func() { _ = os.Unsetenv("GITEA_TOKEN") }()

	opts := OrchestratorOptions{
		ConfigPath:   reposPath,
		SettingsPath: settingsPath,
		PRFilter:     "test-repo#abc", // malformed: "abc" is not a number
		DryRun:       true,
	}

	origWd, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origWd) }()

	err := Run(opts)
	if err == nil {
		t.Fatal("Run with malformed --pr filter returned nil; expected error")
	}
	if !strings.Contains(err.Error(), "invalid --pr filter") {
		t.Fatalf("Run error does not look like the parse error: %v", err)
	}
}

// Trust Gate: err_leak_between_iterations
// An error in one PR iteration must not leak into the next. This drives
// the full Run() loop against a local httptest Gitea mock (no real
// network) and stubs the action executor functions (no real Claude
// binary, no python scripts) to deterministically fail PR #1 and skip
// PR #2.
func TestErrLeakBetweenIterations(t *testing.T) {
	origReview := executeReviewFn
	defer func() { executeReviewFn = origReview }()
	executeReviewFn = func(owner, repo string, pr map[string]any, gitea *GiteaReviewer, settings map[string]any, agentBody string, dryRun bool) (string, error) {
		return "", fmt.Errorf("forced failure for %s/%s PR#%v", owner, repo, pr["number"])
	}

	pr1 := map[string]any{
		"number": 1,
		"draft":  false, // non-draft, no prior review -> ActionReview -> fails via stub
		"head":   map[string]any{"sha": "abc123"},
		"user":   map[string]any{"login": "author1"},
	}
	pr2 := map[string]any{
		"number": 2,
		"draft":  true, // draft -> ActionSkip -> never assigns an error
		"head":   map[string]any{"sha": "def456"},
		"user":   map[string]any{"login": "author2"},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/api/v1/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"version": "1.21.0"}`))
		case r.URL.Path == "/api/v1/repos/homelab/test-repo/pulls":
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode([]any{pr1, pr2})
		case r.URL.Path == "/api/v1/repos/homelab/test-repo/branches":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/reviews"):
			// Empty reviews list -> Classify returns ActionReview for a
			// non-draft PR with no prior review.
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	tmpDir := t.TempDir()

	reposJSON := ReposConfig{
		Defaults: map[string]any{
			"host":          server.URL,
			"reviewer_user": "reviewer-agent",
		},
		Repos: []map[string]any{
			{
				"owner":          "homelab",
				"name":           "test-repo",
				"local_path":     filepath.Join(tmpDir, "local_repo"),
				"default_branch": "main",
			},
		},
	}
	reposPath := filepath.Join(tmpDir, "repos.json")
	reposBytes, _ := json.Marshal(reposJSON)
	_ = os.WriteFile(reposPath, reposBytes, 0644)

	settingsPath := filepath.Join(tmpDir, "settings.json")
	_ = os.WriteFile(settingsPath, marshalSettings(t, tmpDir), 0644)

	setupPRMonRoot(t, tmpDir)

	_ = os.Setenv("GITEA_TOKEN", "fake-token")
	defer func() { _ = os.Unsetenv("GITEA_TOKEN") }()

	opts := OrchestratorOptions{
		ConfigPath:   reposPath,
		SettingsPath: settingsPath,
		DryRun:       false, // non-dry-run so the stubbed executeReviewFn actually runs
	}

	origWd, _ := os.Getwd()
	_ = os.Chdir(tmpDir)
	defer func() { _ = os.Chdir(origWd) }()

	if err := Run(opts); err != nil {
		t.Fatalf("Run returned unexpected error: %v", err)
	}

	// Run() redirects the log package's global output to its own log file
	// for the duration of the call (and restores it afterward), so read
	// the log file it wrote rather than trying to intercept log.SetOutput.
	logBytes, readErr := os.ReadFile(filepath.Join(tmpDir, "dev-tools", "pr-monitor", "logs", "pr_monitor.log"))
	if readErr != nil {
		t.Fatalf("failed to read pr_monitor.log: %v", readErr)
	}
	logOutput := string(logBytes)
	if !strings.Contains(logOutput, "Action review failed for PR #1") {
		t.Fatalf("expected PR #1 review failure to be logged; log was:\n%s", logOutput)
	}
	// The key assertion: PR #1's error must not leak into PR #2's skip
	// handling. With the bug, the stale err from PR #1 would still be
	// non-nil when PR #2 (ActionSkip, which never assigns an error) is
	// checked, producing a spurious "Action skip failed" log line.
	if strings.Contains(logOutput, "Action skip failed for PR #2") {
		t.Fatal("err from PR #1 leaked into PR #2 skip iteration")
	}
	if !strings.Contains(logOutput, "PR #2 outcome: skipped") {
		t.Fatalf("expected PR #2 to be reported as a successful skip; log was:\n%s", logOutput)
	}
}

func marshalSettings(t *testing.T, tmpDir string) []byte {
	t.Helper()
	settingsJSON := map[string]any{
		"run": map[string]any{
			"lock_file":        "logs/pr_monitor.lock",
			"health_file":      "logs/health.json",
			"max_prs_per_repo": 5,
		},
		"logging": map[string]any{
			"dir":   "logs",
			"level": "INFO",
		},
		"claude": map[string]any{
			// A path guaranteed to exist and be executable so the
			// preflight ClaudeBinary check passes; the executor
			// function vars are stubbed in tests, so this binary is
			// never actually invoked.
			"bin":                     os.Args[0],
			"extra_args":              []any{},
			"agent_body_path":         "config/agent_body.txt",
			"agent_body_fallback":     "config/agent_body_fallback.txt",
			"evaluator_body_path":     "config/evaluator_body.txt",
			"evaluator_body_fallback": "config/evaluator_body_fallback.txt",
		},
	}
	b, err := json.Marshal(settingsJSON)
	if err != nil {
		t.Fatalf("marshalSettings: %v", err)
	}
	return b
}

// setupPRMonRoot creates the go.mod marker and pr-monitor config tree that
// getPRMonitorRoot()/LoadAgentBody() expect to find, without needing any
// real python/claude binaries on PATH.
func setupPRMonRoot(t *testing.T, tmpDir string) {
	t.Helper()
	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module test"), 0644)
	_ = os.MkdirAll(filepath.Join(tmpDir, "dev-tools", "pr-monitor", "config"), 0755)

	prMonRoot := filepath.Join(tmpDir, "dev-tools", "pr-monitor")
	_ = os.WriteFile(filepath.Join(prMonRoot, "config", "agent_body.txt"), []byte("agent"), 0644)
	_ = os.WriteFile(filepath.Join(prMonRoot, "config", "evaluator_body.txt"), []byte("evaluator"), 0644)
}
