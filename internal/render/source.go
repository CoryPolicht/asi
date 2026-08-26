package render

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// VALID_SOURCES lists the accepted source modes.
var VALID_SOURCES = []string{"local", "remote"}

// DetermineSource normalizes and returns the source mode.
//
// The Python prompt_source() function prompts the user for input; in Go
// this package has no TUI dependency, so it simply normalizes the provided
// string.  Blank/empty strings default to "local".
//
// For interactive prompting behavior, the caller (cli package) should
// invoke its own prompt helper before calling this function.
func DetermineSource(source string, config map[string]interface{}, nonInteractive bool) string {
	if trimmed := strings.TrimSpace(strings.ToLower(source)); trimmed != "" {
		return trimmed
	}

	if nonInteractive {
		return "local"
	}

	// When source is omitted and interactive: check if remote is configured.
	// If remote URL is configured, the Python code would prompt.
	// In Go we default to "local" since this package has no I/O.
	remoteCfg, ok := config["remote"].(map[string]interface{})
	if !ok {
		return "local"
	}
	remoteURL, _ := remoteCfg["url"].(string)
	if strings.TrimSpace(remoteURL) == "" {
		return "local"
	}

	// Remote is configured but we can't prompt — default to local.
	return "local"
}

// ResolveDevToolsRootForSource determines the dev-tools root directory based
// on the selected source mode.
//
// Args:
//
//	source: "local" or "remote".
//	config: Installer config (must contain "remote" and "cache_dir").
//	defaultDevToolsRoot: Local repository dev-tools root path.
//	skipSync: Whether to skip remote sync.
//	nonInteractive: Whether prompting is disallowed.
//
// Returns:
//
//	Path to the dev-tools root directory.
//
// Errors:
//
//	ValueError-equivalent for invalid source values.
//	RuntimeError-equivalent for missing remote URL or invalid cache layout.
func ResolveDevToolsRootForSource(source string, config map[string]interface{}, defaultDevToolsRoot string, skipSync bool, nonInteractive bool) (string, error) {
	normalized := strings.TrimSpace(strings.ToLower(source))

	if normalized == "local" {
		return defaultDevToolsRoot, nil
	}

	if normalized != "remote" {
		return "", fmt.Errorf("invalid source %q. Must be one of: %s", source, strings.Join(VALID_SOURCES, ", "))
	}

	// Check remote URL.
	remoteCfg, ok := config["remote"].(map[string]interface{})
	if !ok {
		return "", fmt.Errorf("remote source requested but remote.url is not configured. Use --set-remote <url> first")
	}
	remoteURL, _ := remoteCfg["url"].(string)
	if strings.TrimSpace(remoteURL) == "" {
		return "", fmt.Errorf("remote source requested but remote.url is not configured. Use --set-remote <url> first")
	}

	if skipSync {
		// Validate cache layout.
		cacheDir, ok := config["cache_dir"].(string)
		if !ok {
			return "", fmt.Errorf("cache_dir not configured")
		}
		if err := validateCachedLayout(cacheDir); err != nil {
			return "", err
		}
		return cacheDir, nil
	}

	// Sync remote cache.
	// In the Go port, sync_remote_cache is handled by internal/remote package.
	// For now, return the cache_dir directly (the caller should invoke sync).
	cacheDir, ok := config["cache_dir"].(string)
	if !ok {
		return "", fmt.Errorf("cache_dir not configured")
	}
	return cacheDir, nil
}

// validateCachedLayout checks that the cache directory has the expected catalog shape.
func validateCachedLayout(cacheDir string) error {
	expectedPaths := []string{
		filepath.Join(cacheDir, "catalog", "agents.json"),
		filepath.Join(cacheDir, "catalog", "skills.json"),
	}
	var missing []string
	for _, path := range expectedPaths {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			missing = append(missing, path)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("remote cache is missing expected files: %s. Run without --skip-sync to refresh cache", strings.Join(missing, ", "))
	}
	return nil
}
