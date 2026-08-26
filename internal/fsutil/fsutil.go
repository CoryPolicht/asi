// Package fsutil provides path resolution and file-operation utilities
// ported from installer/install_dev_tools/utils.py.
package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// ---------------------------------------------------------------------------
// File operations
// ---------------------------------------------------------------------------

// EnsureDir creates the directory at path if it does not exist.
// When dryRun is true, it prints the intended action and does not modify disk.
func EnsureDir(path string, dryRun bool) error {
	if dryRun {
		fmt.Printf("[dry-run] mkdir %s\n", path)
		return nil
	}
	return os.MkdirAll(path, 0o755)
}

// CopyFile copies a single file from src to dst.
// If src does not exist, it prints a warning and returns without error.
func CopyFile(src, dst string, dryRun bool) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		fmt.Printf("[install] WARN source not found: %s\n", src)
		return nil
	}
	if dryRun {
		fmt.Printf("[dry-run] copy %s -> %s\n", src, dst)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		return err
	}
	return nil
}

// WriteFile writes content to path, creating parent directories as needed.
func WriteFile(path, content string, dryRun bool) error {
	if dryRun {
		fmt.Printf("[dry-run] write %s\n", path)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

// CopyTree recursively copies all files from src into dst.
// If src does not exist, it prints a warning and returns without error.
func CopyTree(src, dst string, dryRun bool) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		fmt.Printf("[install] WARN source not found: %s\n", src)
		return nil
	}
	if dryRun {
		return copyTreeDryRun(src, dst)
	}
	return copyTreeReal(src, dst)
}

func copyTreeDryRun(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		fmt.Printf("[dry-run] copy %s -> %s\n", path, filepath.Join(dst, rel))
		return nil
	})
}

func copyTreeReal(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0o644)
	})
}

// ---------------------------------------------------------------------------
// Path resolution
// ---------------------------------------------------------------------------

// FindDevToolsRoot walks up from startDir looking for a directory that
// contains both catalog/agents.json and catalog/skills.json.
// Returns the found root and true, or "" and false.
func FindDevToolsRoot(startDir string) (string, bool) {
	current, err := filepath.Abs(startDir)
	if err != nil {
		return "", false
	}
	for {
		if existsDevToolsRoot(current) {
			return current, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			break // reached filesystem root
		}
		current = parent
	}
	return "", false
}

func existsDevToolsRoot(dir string) bool {
	return fileExists(filepath.Join(dir, "catalog", "agents.json")) &&
		fileExists(filepath.Join(dir, "catalog", "skills.json"))
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return !os.IsNotExist(err)
}

// ResolveDevToolsRoot resolves the bears-eat-beets directory from a runtime path.
func ResolveDevToolsRoot(scriptPath string) string {
	anchor, err := filepath.Abs(scriptPath)
	if err != nil {
		return ""
	}
	startDir := anchor
	info, err := os.Stat(anchor)
	if err == nil && !info.IsDir() {
		startDir = filepath.Dir(anchor)
	}
	if root, ok := FindDevToolsRoot(startDir); ok {
		return root
	}
	// Compatibility fallback.
	return filepath.Dir(startDir)
}

// ResolveRepoRoot resolves the repository root from an installer/runtime path.
func ResolveRepoRoot(scriptPath string) string {
	devToolsRoot := ResolveDevToolsRoot(scriptPath)
	// Historical monorepo layout: {repo}/dev-tools/bears-eat-beets
	if filepath.Base(filepath.Dir(devToolsRoot)) == "dev-tools" {
		return filepath.Dir(filepath.Dir(devToolsRoot))
	}
	// Current standalone repo layout.
	return devToolsRoot
}

// ResolveCatalogRoot returns devToolsRoot/catalog.
func ResolveCatalogRoot(devToolsRoot string) string {
	return filepath.Join(devToolsRoot, "catalog")
}

// ResolveTargetsRoot returns devToolsRoot/targets.
func ResolveTargetsRoot(devToolsRoot string) string {
	return filepath.Join(devToolsRoot, "targets")
}

// CopilotUserPromptsPath returns the OS-specific VS Code user prompts
// directory for Copilot.
func CopilotUserPromptsPath() (string, error) {
	var base string
	switch runtime.GOOS {
	case "windows":
		appData := os.Getenv("APPDATA")
		if appData == "" {
			return "", fmt.Errorf("APPDATA environment variable not set")
		}
		base = appData
	case "darwin":
		home := os.Getenv("HOME")
		if home == "" {
			home = os.Getenv("USERPROFILE")
		}
		if home == "" {
			home = "/Users/anonymous"
		}
		base = filepath.Join(home, "Library", "Application Support")
	default:
		home := os.Getenv("HOME")
		if home == "" {
			return "", fmt.Errorf("HOME environment variable not set")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "Code", "User", "prompts"), nil
}
