package remote

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corypolicht/asi/internal/config"
)

// fakeGitRunner records commands and optionally simulates git behavior.
type fakeGitRunner struct {
	Commands [][]string
	// OnClone, if set, is called with the clone args before the clone "succeeds".
	OnClone func(args []string) error
	// MissingGit, if true, makes gitAvailable return false.
	MissingGit bool
}

func (f *fakeGitRunner) RunGit(args []string) error {
	f.Commands = append(f.Commands, args)
	if f.MissingGit {
		return fmt.Errorf("git not found")
	}
	if f.OnClone != nil && len(args) >= 2 && args[0] == "clone" {
		return f.OnClone(args)
	}
	return nil
}

// --- ResolveAuthToken tests ---

// clearTokenEnv blanks every variable in tokenEnvVars so a test starts from a
// known-empty state. ASI_GITEA_TOKEN and GITEA_TOKEN outrank the GitHub vars in
// tokenEnvVars, and a developer shell commonly exports GITEA_TOKEN, so a test
// that only stubs the GitHub vars silently reads the ambient one instead.
func clearTokenEnv(t *testing.T) {
	t.Helper()
	for _, k := range tokenEnvVars {
		t.Setenv(k, "")
	}
}

func TestResolveAuthTokenPrefersAsiGithubToken(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "asi-token")
	t.Setenv("BEARS_GITHUB_TOKEN", "bears-token")
	t.Setenv("GH_TOKEN", "gh-token")
	t.Setenv("GITHUB_TOKEN", "github-token")

	token, err := ResolveAuthToken(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "asi-token" {
		t.Errorf("expected asi-token, got %q", token)
	}
}

func TestResolveAuthTokenFallsBackToBearsGithubToken(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "")
	t.Setenv("BEARS_GITHUB_TOKEN", "bears-token")
	t.Setenv("GH_TOKEN", "gh-token")

	token, err := ResolveAuthToken(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "bears-token" {
		t.Errorf("expected bears-token, got %q", token)
	}
}

func TestResolveAuthTokenFallsBackToGhToken(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "")
	t.Setenv("BEARS_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "gh-token")
	t.Setenv("GITHUB_TOKEN", "github-token")

	token, err := ResolveAuthToken(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "gh-token" {
		t.Errorf("expected gh-token, got %q", token)
	}
}

func TestResolveAuthTokenFallsBackToGithubToken(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "")
	t.Setenv("BEARS_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "github-token")

	token, err := ResolveAuthToken(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "github-token" {
		t.Errorf("expected github-token, got %q", token)
	}
}

func TestResolveAuthTokenNonInteractiveNoEnvRaises(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "")
	t.Setenv("BEARS_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	_, err := ResolveAuthToken(true)
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if !strings.Contains(err.Error(), "no GitHub token found") {
		t.Errorf("expected 'no GitHub token found' in error, got: %v", err)
	}
}

func TestResolveAuthTokenEmptyStringIgnored(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "   ")
	t.Setenv("BEARS_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	_, err := ResolveAuthToken(true)
	if err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
}

func TestResolveAuthTokenEmptyEnvVarSkipped(t *testing.T) {
	clearTokenEnv(t)
	// Clear all env vars completely
	for _, k := range []string{"ASI_GITHUB_TOKEN", "BEARS_GITHUB_TOKEN", "GH_TOKEN", "GITHUB_TOKEN"} {
		t.Setenv(k, "")
	}

	_, err := ResolveAuthToken(true)
	if err == nil {
		t.Fatal("expected error when all env vars are empty, got nil")
	}
}

// --- BuildAuthenticatedGitURL tests ---

func TestBuildAuthenticatedGitURLInjectsToken(t *testing.T) {
	url, err := BuildAuthenticatedGitURL("https://github.com/user/repo.git", "token123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "https://token123@github.com/user/repo.git" {
		t.Errorf("expected 'https://token123@github.com/user/repo.git', got %q", url)
	}
}

func TestBuildAuthenticatedGitURLEmptyTokenReturnsUnmodified(t *testing.T) {
	url, err := BuildAuthenticatedGitURL("https://github.com/user/repo.git", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "https://github.com/user/repo.git" {
		t.Errorf("expected unchanged URL, got %q", url)
	}
}

func TestBuildAuthenticatedGitURLSSHRaises(t *testing.T) {
	_, err := BuildAuthenticatedGitURL("ssh://git@github.com/user/repo.git", "token123")
	if err == nil {
		t.Fatal("expected error for SSH URL, got nil")
	}
	if !strings.Contains(err.Error(), "HTTPS") {
		t.Errorf("expected 'HTTPS' in error, got: %v", err)
	}
}

func TestBuildAuthenticatedGitURLTrimsWhitespace(t *testing.T) {
	url, err := BuildAuthenticatedGitURL("  https://github.com/user/repo.git  ", "tok")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if url != "https://tok@github.com/user/repo.git" {
		t.Errorf("expected trimmed URL, got %q", url)
	}
}

func TestBuildAuthenticatedGitURLEmptyURLReturnsEmpty(t *testing.T) {
	got, err := BuildAuthenticatedGitURL("", "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty URL, got %q", got)
	}
}

func TestBuildAuthenticatedGitURLHTTPRaises(t *testing.T) {
	_, err := BuildAuthenticatedGitURL("http://github.com/user/repo.git", "token")
	if err == nil {
		t.Fatal("expected error for HTTP URL, got nil")
	}
	if !strings.Contains(err.Error(), "HTTPS") {
		t.Errorf("expected 'HTTPS' in error, got: %v", err)
	}
}

// --- StripCredentialsFromURL tests ---

func TestStripCredentialsFromURLNoCredentials(t *testing.T) {
	url := "https://github.com/user/repo.git"
	result := StripCredentialsFromURL(url)
	if result != url {
		t.Errorf("expected %q, got %q", url, result)
	}
}

func TestStripCredentialsFromURLWithCredentials(t *testing.T) {
	input := "https://token@github.com/user/repo.git"
	expected := "https://github.com/user/repo.git"
	result := StripCredentialsFromURL(input)
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

// --- SyncRemoteCache tests ---

func TestSyncRemoteCacheClonesOnFirstRun(t *testing.T) {
	clearTokenEnv(t)
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL:    "https://github.com/user/repo.git",
			Branch: "main",
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			// Simulate successful clone: create catalog structure.
			catDir := filepath.Join(cacheDir, "catalog")
			if err := os.MkdirAll(catDir, 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(catDir, "skills.json"), []byte("[]\n"), 0o644)
		},
	}

	// Set a fake token so ResolveAuthToken returns a value (public repo).
	t.Setenv("ASI_GITHUB_TOKEN", "fake-token")

	result, err := SyncRemoteCache(cfg, true, fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify clone command was issued with correct args.
	var cloneCmd []string
	for _, cmd := range fake.Commands {
		if len(cmd) >= 2 && cmd[0] == "clone" {
			cloneCmd = cmd
			break
		}
	}
	if len(cloneCmd) == 0 {
		t.Fatal("expected a git clone command in recorded commands")
	}
	if cloneCmd[0] != "clone" {
		t.Errorf("expected first arg to be 'clone', got %v", cloneCmd[:1])
	}
	if cloneCmd[1] != "--depth" || cloneCmd[2] != "1" {
		t.Errorf("expected --depth 1, got %v", cloneCmd[1:3])
	}
	if cloneCmd[3] != "--branch" || cloneCmd[4] != "main" {
		t.Errorf("expected --branch main, got %v", cloneCmd[3:5])
	}
	if cloneCmd[5] != "https://fake-token@github.com/user/repo.git" {
		t.Errorf("expected URL with fake token, got %q", cloneCmd[5])
	}
	if cloneCmd[6] != cacheDir {
		t.Errorf("expected target %q, got %q", cacheDir, cloneCmd[6])
	}

	// Verify return value.
	absCache, err := filepath.Abs(cacheDir)
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	if result != absCache {
		t.Errorf("expected %q, got %q", absCache, result)
	}
}

func TestSyncRemoteCachePullsForExistingRepo(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")

	// Pre-create .git dir to simulate existing repo.
	if err := os.MkdirAll(filepath.Join(cacheDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	catDir := filepath.Join(cacheDir, "catalog")
	if err := os.MkdirAll(catDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644)
	_ = os.WriteFile(filepath.Join(catDir, "skills.json"), []byte("[]\n"), 0o644)

	cfg := config.Config{
		Remote: config.Remote{
			URL:    "https://github.com/user/repo.git",
			Branch: "main",
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{}

	// Set a fake token so ResolveAuthToken returns a value (public repo).
	t.Setenv("ASI_GITHUB_TOKEN", "fake-token")

	_, err := SyncRemoteCache(cfg, true, fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify pull command was issued.
	var pullCmd []string
	for _, cmd := range fake.Commands {
		if len(cmd) >= 4 && cmd[0] == "-C" && cmd[2] == "pull" {
			pullCmd = cmd
			break
		}
	}
	if len(pullCmd) == 0 {
		t.Fatal("expected a git pull command in recorded commands")
	}
	// Verify subcommand is at args[2] ("-C <dir>" precedes it).
	if pullCmd[2] != "pull" {
		t.Errorf("expected subcommand 'pull' at args[2], got %q", pullCmd[2])
	}
	if pullCmd[3] != "--ff-only" {
		t.Errorf("expected --ff-only, got %q", pullCmd[3])
	}
}

func TestSyncRemoteCacheErrorsWhenGitMissing(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.Config{
		Remote: config.Remote{
			URL: "https://github.com/user/repo.git",
		},
		CacheDir: filepath.Join(tmpDir, "cache"),
	}

	fake := &fakeGitRunner{MissingGit: true}

	_, err := SyncRemoteCache(cfg, true, fake)
	if err == nil {
		t.Fatal("expected error when git is unavailable, got nil")
	}
	if !strings.Contains(err.Error(), "git is required") {
		t.Errorf("expected 'git is required' in error, got: %v", err)
	}
}

func TestSyncRemoteCacheValidatesExpectedLayout(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL: "https://github.com/user/repo.git",
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			// Clone succeeds but does NOT create catalog files.
			return nil
		},
	}

	// Set a fake token so ResolveAuthToken returns a value (public repo).
	t.Setenv("ASI_GITHUB_TOKEN", "fake-token")

	_, err := SyncRemoteCache(cfg, true, fake)
	if err == nil {
		t.Fatal("expected error for missing catalog files, got nil")
	}
	if !strings.Contains(err.Error(), "missing expected files") {
		t.Errorf("expected 'missing expected files' in error, got: %v", err)
	}
}

func TestSyncRemoteCacheRequiresSkillsCatalog(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL: "https://github.com/user/repo.git",
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			// Create only agents.json — skills.json is missing.
			catDir := filepath.Join(cacheDir, "catalog")
			if err := os.MkdirAll(catDir, 0o755); err != nil {
				return err
			}
			_ = os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644)
			return nil
		},
	}

	// Set a fake token so ResolveAuthToken returns a value (public repo).
	t.Setenv("ASI_GITHUB_TOKEN", "fake-token")

	_, err := SyncRemoteCache(cfg, true, fake)
	if err == nil {
		t.Fatal("expected error for missing skills.json, got nil")
	}
	if !strings.Contains(err.Error(), "skills.json") {
		t.Errorf("expected 'skills.json' in error, got: %v", err)
	}
}

func TestSyncRemoteCacheNoRemoteURLRaises(t *testing.T) {
	tmpDir := t.TempDir()
	cfg := config.Config{
		Remote: config.Remote{
			URL: "",
		},
		CacheDir: filepath.Join(tmpDir, "cache"),
	}

	_, err := SyncRemoteCache(cfg, true, &fakeGitRunner{})
	if err == nil {
		t.Fatal("expected error for missing remote URL, got nil")
	}
	if !strings.Contains(err.Error(), "remote.url is not configured") {
		t.Errorf("expected 'remote.url is not configured' in error, got: %v", err)
	}
}

func TestSyncRemoteCacheCustomBranch(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL:    "https://github.com/user/repo.git",
			Branch: "develop",
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			catDir := filepath.Join(cacheDir, "catalog")
			if err := os.MkdirAll(catDir, 0o755); err != nil {
				return err
			}
			_ = os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644)
			return os.WriteFile(filepath.Join(catDir, "skills.json"), []byte("[]\n"), 0o644)
		},
	}

	// Set a fake token so ResolveAuthToken returns a value (public repo).
	t.Setenv("ASI_GITHUB_TOKEN", "fake-token")

	_, err := SyncRemoteCache(cfg, true, fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var cloneCmd []string
	for _, cmd := range fake.Commands {
		if len(cmd) >= 2 && cmd[0] == "clone" {
			cloneCmd = cmd
			break
		}
	}
	if len(cloneCmd) == 0 {
		t.Fatal("expected a git clone command")
	}
	// branch value is at index 4 (--branch at 3, value at 4).
	if cloneCmd[4] != "develop" {
		t.Errorf("expected branch 'develop', got %q", cloneCmd[4])
	}
}

// --- Credential stripping tests ---

func TestSyncRemoteCacheStripsCredentials(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL:    "https://github.com/user/repo.git",
			Branch: "main",
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			catDir := filepath.Join(cacheDir, "catalog")
			if err := os.MkdirAll(catDir, 0o755); err != nil {
				return err
			}
			_ = os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644)
			return os.WriteFile(filepath.Join(catDir, "skills.json"), []byte("[]\n"), 0o644)
		},
	}

	// Set a token so credential stripping is triggered.
	t.Setenv("ASI_GITHUB_TOKEN", "secret-token")

	_, err := SyncRemoteCache(cfg, false, fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Find the set-url command.
	var setURLCmd []string
	for _, cmd := range fake.Commands {
		if len(cmd) >= 6 && cmd[0] == "-C" && cmd[2] == "remote" && cmd[3] == "set-url" {
			setURLCmd = cmd
			break
		}
	}
	if len(setURLCmd) == 0 {
		t.Fatal("expected a git remote set-url command")
	}
	// Verify subcommand is at args[2] ("-C <dir>" precedes it).
	if setURLCmd[2] != "remote" {
		t.Errorf("expected subcommand 'remote' at args[2], got %q", setURLCmd[2])
	}
	// The clean URL should NOT contain "secret-token".
	cleanURL := setURLCmd[5]
	if strings.Contains(cleanURL, "secret-token") {
		t.Errorf("set-url URL should not contain token, got %q", cleanURL)
	}
	expectedClean := "https://github.com/user/repo.git"
	if cleanURL != expectedClean {
		t.Errorf("expected %q, got %q", expectedClean, cleanURL)
	}
}

// --- Token resolution edge cases ---

func TestResolveAuthTokenLegacyWarningEmitted(t *testing.T) {
	clearTokenEnv(t)
	// Clear primary token; set legacy token.
	t.Setenv("ASI_GITHUB_TOKEN", "")
	t.Setenv("BEARS_GITHUB_TOKEN", "legacy-token")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	// We can't easily capture msg.Warn output in a test without a seam.
	// The warning is emitted via msg.Warn which writes to stdout/stderr.
	// We verify the token is still returned correctly.
	token, err := ResolveAuthToken(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "legacy-token" {
		t.Errorf("expected legacy-token, got %q", token)
	}
}

func TestResolveAuthTokenTokenWithWhitespace(t *testing.T) {
	clearTokenEnv(t)
	t.Setenv("ASI_GITHUB_TOKEN", "  tok-123  ")
	t.Setenv("BEARS_GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")

	token, err := ResolveAuthToken(true)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if token != "tok-123" {
		t.Errorf("expected trimmed 'tok-123', got %q", token)
	}
}

// --- URL edge cases ---

func TestBuildAuthenticatedGitURLPreservesQueryAndFragment(t *testing.T) {
	url, err := BuildAuthenticatedGitURL(
		"https://github.com/user/repo.git?query=1#frag",
		"tok",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(url, "query=1") {
		t.Errorf("expected query preserved, got %q", url)
	}
	if !strings.Contains(url, "frag") {
		t.Errorf("expected fragment preserved, got %q", url)
	}
}

func TestBuildAuthenticatedGitURLTokenWithSpecialChars(t *testing.T) {
	// Token with URL-special characters should be percent-encoded.
	got, err := BuildAuthenticatedGitURL(
		"https://github.com/user/repo.git",
		"tok+en@cod=ed",
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The token should be URL-encoded in the userinfo.
	if !strings.Contains(got, "tok") {
		t.Errorf("expected token content in URL, got %q", got)
	}
	// Verify it doesn't break the URL structure.
	parsed, err := url.Parse(got)
	if err != nil {
		t.Fatalf("resulting URL should be valid, got parse error: %v", err)
	}
	if parsed.User == nil {
		t.Error("expected userinfo in resulting URL")
	}
}

// --- StripCredentialsFromURL edge cases ---

func TestStripCredentialsFromURLPortPreserved(t *testing.T) {
	input := "https://token@github.com:8443/user/repo.git"
	expected := "https://github.com:8443/user/repo.git"
	result := StripCredentialsFromURL(input)
	if result != expected {
		t.Errorf("expected %q, got %q", expected, result)
	}
}

// --- gitRunner interface contract ---

func TestExecGitRunnerRunsGit(t *testing.T) {
	runner := execGitRunner{}
	// "git version" should succeed on any system with git.
	err := runner.RunGit([]string{"version"})
	if err != nil {
		t.Skipf("git not available: %v", err)
	}
}

// --- SyncRemoteCache default branch ---

func TestSyncRemoteCacheDefaultBranch(t *testing.T) {
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL: "https://github.com/user/repo.git",
			// Branch is empty — should default to "main".
		},
		CacheDir: cacheDir,
	}

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			catDir := filepath.Join(cacheDir, "catalog")
			if err := os.MkdirAll(catDir, 0o755); err != nil {
				return err
			}
			_ = os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644)
			return os.WriteFile(filepath.Join(catDir, "skills.json"), []byte("[]\n"), 0o644)
		},
	}

	// Set a fake token so ResolveAuthToken returns a value.
	t.Setenv("ASI_GITHUB_TOKEN", "fake-token")

	_, err := SyncRemoteCache(cfg, true, fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var cloneCmd []string
	for _, cmd := range fake.Commands {
		if len(cmd) >= 2 && cmd[0] == "clone" {
			cloneCmd = cmd
			break
		}
	}
	if len(cloneCmd) == 0 {
		t.Fatal("expected a git clone command")
	}
	if cloneCmd[4] != "main" {
		t.Errorf("expected default branch 'main', got %q", cloneCmd[4])
	}
}

// --- SyncRemoteCache uses ResolveAuthToken ---

func TestSyncRemoteCacheUsesResolvedToken(t *testing.T) {
	clearTokenEnv(t)
	tmpDir := t.TempDir()
	cacheDir := filepath.Join(tmpDir, "cache")
	cfg := config.Config{
		Remote: config.Remote{
			URL:    "https://github.com/user/repo.git",
			Branch: "main",
		},
		CacheDir: cacheDir,
	}

	// Set a specific token value.
	t.Setenv("ASI_GITHUB_TOKEN", "my-secret")

	fake := &fakeGitRunner{
		OnClone: func(args []string) error {
			catDir := filepath.Join(cacheDir, "catalog")
			if err := os.MkdirAll(catDir, 0o755); err != nil {
				return err
			}
			_ = os.WriteFile(filepath.Join(catDir, "agents.json"), []byte("[]\n"), 0o644)
			return os.WriteFile(filepath.Join(catDir, "skills.json"), []byte("[]\n"), 0o644)
		},
	}

	_, err := SyncRemoteCache(cfg, false, fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var cloneCmd []string
	for _, cmd := range fake.Commands {
		if len(cmd) >= 2 && cmd[0] == "clone" {
			cloneCmd = cmd
			break
		}
	}
	if len(cloneCmd) == 0 {
		t.Fatal("expected a git clone command")
	}
	if !strings.Contains(cloneCmd[5], "my-secret") {
		t.Errorf("expected clone URL to contain resolved token 'my-secret', got %q", cloneCmd[5])
	}
}

// --- Integration: execGitRunner actually runs git ---

func TestExecGitRunnerVersion(t *testing.T) {
	runner := execGitRunner{}
	err := runner.RunGit([]string{"version"})
	if err != nil {
		t.Skipf("git not available: %v", err)
	}
}
