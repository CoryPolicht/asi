package prmon

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
)

// Config holds preflight configuration.
type Config struct {
	ClaudeBin             string
	GiteaHost             string
	GiteaUser             string
	GiteaToken            string
	AgentBodyPath         string
	AgentBodyFallback     string
	EvaluatorBodyPath     string
	EvaluatorBodyFallback string
}

// CheckResult holds the outcome of a single preflight check.
type CheckResult struct {
	Name   string
	OK     bool
	Detail string
}

// httpDoer is the minimal HTTP interface for testability.
type httpDoer interface {
	Do(*http.Request) (*http.Response, error)
}

// maskToken returns a safe, low-information disclosure of the token.
// Mirrors preflight.py:_mask_token().
func maskToken(token string) string {
	if token == "" {
		return "***"
	}
	if len(token) < 4 {
		return "***" + strings.Repeat("x", len(token))
	}
	return "***" + token[len(token)-4:]
}

// CheckClaudeBinary checks if the claude binary is available.
// Mirrors preflight.py:check_claude_binary().
func CheckClaudeBinary(binPath string) CheckResult {
	// Try on PATH first.
	if _, err := exec.LookPath(binPath); err == nil {
		return CheckResult{Name: "claude_binary", OK: true, Detail: "found on PATH: " + binPath}
	}
	// Try as absolute path.
	if _, err := os.Stat(binPath); err == nil {
		return CheckResult{Name: "claude_binary", OK: true, Detail: "found at: " + binPath}
	}
	return CheckResult{Name: "claude_binary", OK: false, Detail: "not found: " + binPath}
}

// CheckGiteaConnectivity checks Gitea API connectivity by probing /api/v1/version.
// Mirrors preflight.py:check_gitea_connectivity().
// Accepts an httpDoer for testability; nil uses http.DefaultClient.
func CheckGiteaConnectivity(host, token string, client httpDoer) CheckResult {
	if client == nil {
		client = http.DefaultClient
	}
	masked := maskToken(token)
	url := strings.TrimRight(host, "/") + "/api/v1/version"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return CheckResult{
			Name:   "gitea_connectivity",
			OK:     false,
			Detail: "request build error: " + err.Error(),
		}
	}
	req.SetBasicAuth("", token)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return CheckResult{
			Name:   "gitea_connectivity",
			OK:     false,
			Detail: "network error: " + err.Error(),
		}
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)

	if resp.StatusCode == 200 {
		return CheckResult{Name: "gitea_connectivity", OK: true, Detail: "HTTP 200 from " + url}
	}
	return CheckResult{
		Name:   "gitea_connectivity",
		OK:     false,
		Detail: fmt.Sprintf("HTTP %d from %s (token_suffix=%s)", resp.StatusCode, url, masked),
	}
}

// CheckAgentBody checks that an agent body file exists (primary or fallback).
// Mirrors preflight.py:check_agent_body().
func CheckAgentBody(primary, fallback, label string) CheckResult {
	if info, err := os.Stat(primary); err == nil && info.Size() > 0 {
		return CheckResult{Name: label, OK: true, Detail: "primary exists (" + formatSize(info.Size()) + ")"}
	}
	if info, err := os.Stat(fallback); err == nil && info.Size() > 0 {
		return CheckResult{Name: label, OK: true, Detail: "fallback exists (" + formatSize(info.Size()) + ")"}
	}
	return CheckResult{Name: label, OK: false, Detail: "neither primary (" + primary + ") nor fallback (" + fallback + ") found"}
}

// RunAll runs all preflight checks. Mirrors preflight.py:run_all().
func RunAll(cfg Config) []CheckResult {
	results := []CheckResult{
		CheckClaudeBinary(cfg.ClaudeBin),
		CheckGiteaConnectivity(cfg.GiteaHost, cfg.GiteaToken, nil),
		CheckAgentBody(cfg.AgentBodyPath, cfg.AgentBodyFallback, "pr-monitor agent body"),
		CheckAgentBody(cfg.EvaluatorBodyPath, cfg.EvaluatorBodyFallback, "pr-candidate-evaluator body"),
	}
	return results
}

// Evaluate returns true if all checks passed. Mirrors preflight.py:evaluate().
func Evaluate(results []CheckResult) bool {
	for _, r := range results {
		if !r.OK {
			return false
		}
	}
	return true
}

// formatSize formats a file size in bytes to a human-readable string.
func formatSize(size int64) string {
	return fmt.Sprintf("%d bytes", size)
}
