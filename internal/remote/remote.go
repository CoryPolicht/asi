// Package remote provides remote repository sync helpers for installer
// source=remote mode, ported from installer/install_dev_tools/remote.py.
package remote

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/msg"
)

// gitRunner abstracts git command execution so tests can inject fakes.
type gitRunner interface {
	RunGit(args []string) error
}

// execGitRunner runs git commands via exec.Command (the production impl).
type execGitRunner struct{}

func (execGitRunner) RunGit(args []string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// tokenEnvVars is the precedence-ordered list of environment variables
// checked for a GitHub auth token. ASI_GITHUB_TOKEN is the new primary;
// BEARS_GITHUB_TOKEN is legacy and triggers a deprecation warning.
var tokenEnvVars = []string{
	"ASI_GITEA_TOKEN",
	"GITEA_TOKEN",
	"ASI_GITHUB_TOKEN",
	"BEARS_GITHUB_TOKEN",
	"GH_TOKEN",
	"GITHUB_TOKEN",
}

// ResolveAuthToken returns an auth token by checking environment variables
// in precedence order. If no token is found and nonInteractive is false,
// it prompts the user via getpass. Returns empty string when the user
// leaves the prompt blank (for public repos).
//
// Resolution order:
//  1. ASI_GITHUB_TOKEN (primary)
//  2. BEARS_GITHUB_TOKEN (legacy — emits deprecation warning)
//  3. GH_TOKEN
//  4. GITHUB_TOKEN
func ResolveAuthToken(nonInteractive bool) (string, error) {
	for _, envName := range tokenEnvVars {
		value := os.Getenv(envName)
		if value == "" {
			continue
		}
		value = strings.TrimSpace(value)
		if value != "" {
			// Legacy env var — emit one-time deprecation warning.
			if envName == "BEARS_GITHUB_TOKEN" {
				msg.Warn("BEARS_GITHUB_TOKEN is deprecated; use ASI_GITHUB_TOKEN instead")
			}
			return value, nil
		}
	}

	guidance := "no GitHub token found: set ASI_GITHUB_TOKEN, GH_TOKEN, or GITHUB_TOKEN; or run interactively to enter a token for private repos"

	if nonInteractive {
		return "", errors.New(guidance)
	}

	// Fallback: prompt in TTY.
	if !isTTYPromptAllowed() {
		return "", errors.New(guidance)
	}

	prompt := "GitHub token (leave blank for public repos): "
	token, err := getPass(prompt)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("prompt for token: %w", err)
	}
	// EOF with no newline (stdin closed/redirected immediately, e.g. a
	// non-interactive shell that still reports a char device, or piped
	// input with nothing on it) is treated the same as an empty answer —
	// the documented behavior for "leave blank for public repos".
	return strings.TrimSpace(token), nil
}

// BuildAuthenticatedGitURL embeds the provided token into an HTTPS remote URL.
// Returns the original URL unchanged when token is empty.
//
// Raises an error if token is non-empty and the URL scheme is not HTTPS.
func BuildAuthenticatedGitURL(remoteURL, token string) (string, error) {
	normalized := strings.TrimSpace(remoteURL)
	if token == "" {
		return normalized, nil
	}

	parsed, err := url.Parse(normalized)
	if err != nil {
		return "", fmt.Errorf("parse remote URL: %w", err)
	}

	if strings.ToLower(parsed.Scheme) != "https" {
		return "", fmt.Errorf("remote URL must be HTTPS when using token authentication")
	}

	// Strip any existing userinfo to avoid double-embedding.
	host := parsed.Hostname()
	if parsed.Port() != "" {
		host = parsed.Hostname() + ":" + parsed.Port()
	}

	// URL-encode the token (safe chars only).
	encodedToken := url.QueryEscape(token)

	parsed.User = url.User(encodedToken)
	parsed.Host = host

	return parsed.String(), nil
}

// StripCredentialsFromURL removes username/password credentials from a URL.
func StripCredentialsFromURL(remoteURL string) string {
	parsed, err := url.Parse(remoteURL)
	if err != nil {
		return strings.TrimSpace(remoteURL)
	}
	if parsed.User == nil {
		return strings.TrimSpace(remoteURL)
	}
	parsed.User = nil
	return parsed.String()
}

// cacheValidationFiles lists the minimal file structure expected in the
// bears-eat-beets cache directory.
var cacheValidationFiles = []string{
	filepath.Join("catalog", "agents.json"),
	filepath.Join("catalog", "skills.json"),
}

// SyncRemoteCacheDefault syncs using the production git runner (exec.Command).
// This is the entry point CLI callers should use; SyncRemoteCache itself
// takes an injectable runner for testing.
func SyncRemoteCacheDefault(cfg config.Config, nonInteractive bool) (string, error) {
	return SyncRemoteCache(cfg, nonInteractive, execGitRunner{})
}

// SyncRemoteCache clones or pulls the remote repository into the configured
// cache directory.
//
// On first run it performs a shallow clone (depth=1). On subsequent runs it
// fast-forwards with git pull --ff-only. After syncing, it strips any embedded
// credentials from the origin remote URL.
func SyncRemoteCache(cfg config.Config, nonInteractive bool, runner gitRunner) (string, error) {
	remoteURL := cfg.Remote.URL
	if remoteURL == "" {
		return "", fmt.Errorf("remote source requested but remote.url is not configured")
	}

	branch := cfg.Remote.Branch
	if branch == "" {
		branch = config.DefaultBranch
	}

	cacheDir := config.ExpandedCacheDir(cfg)

	if !gitAvailable(runner) {
		return "", fmt.Errorf("git is required for --source remote but was not found on PATH")
	}

	token, err := ResolveAuthToken(nonInteractive)
	if err != nil {
		return "", err
	}

	cloneURL, err := BuildAuthenticatedGitURL(remoteURL, token)
	if err != nil {
		return "", err
	}

	cachePath, err := filepath.Abs(cacheDir)
	if err != nil {
		return "", fmt.Errorf("resolve cache dir path: %w", err)
	}

	exists, err := dirExists(cacheDir)
	if err != nil {
		return "", err
	}

	if exists {
		if err := runner.RunGit([]string{"-C", cacheDir, "pull", "--ff-only"}); err != nil {
			return "", fmt.Errorf("git pull --ff-only: %w", err)
		}
	} else {
		if err := ensureParentDir(cacheDir); err != nil {
			return "", fmt.Errorf("create cache parent dir: %w", err)
		}
		if err := runner.RunGit([]string{
			"clone",
			"--depth", "1",
			"--branch", branch,
			cloneURL,
			cacheDir,
		}); err != nil {
			return "", fmt.Errorf("git clone: %w", err)
		}
	}

	// Strip embedded credentials from the origin remote URL after sync.
	if token != "" {
		cleanURL := StripCredentialsFromURL(remoteURL)
		if err := runner.RunGit([]string{
			"-C", cacheDir, "remote", "set-url", "origin", cleanURL,
		}); err != nil {
			return "", fmt.Errorf("git remote set-url origin: %w", err)
		}
	}

	if err := validateRemoteCache(cacheDir); err != nil {
		return "", err
	}

	return cachePath, nil
}

// --- helpers ---

func gitAvailable(runner gitRunner) bool {
	// "git version" is a cheap probe; we don't care about the output.
	err := runner.RunGit([]string{"version"})
	return err == nil
}

func dirExists(path string) (bool, error) {
	info, err := os.Stat(path)
	if err == nil {
		return info.IsDir(), nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func ensureParentDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0o755)
}

func validateRemoteCache(cacheDir string) error {
	for _, rel := range cacheValidationFiles {
		if !fileExists(filepath.Join(cacheDir, rel)) {
			return fmt.Errorf(
				"remote cache is missing expected files: %s. Ensure the repository is bears-eat-beets compatible",
				rel,
			)
		}
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return !info.IsDir()
}

// --- TTY / getpass platform abstraction ---

// isTTYPromptAllowed reports whether stdin is a TTY (for interactive prompt).
// The platform-specific check lives in remote_other.go (stdlib-only,
// os.ModeCharDevice) and remote_windows.go (always true — Windows consoles
// don't reliably report ModeCharDevice for os.Stdin, so we keep the prior
// permissive behavior there).
func isTTYPromptAllowed() bool {
	return isTTYImpl()
}

func getPass(prompt string) (string, error) {
	fmt.Print(prompt)
	reader := bufio.NewReader(os.Stdin)
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}
