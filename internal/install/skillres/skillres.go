// Package skillres holds the skill sidecar-resource rules shared by the
// tool-neutral (agnostic) and tool-specific (overlay) install paths.
//
// Both installers copy everything a skill ships alongside its SKILL.md —
// scripts/, tests/, assets/, references/ — into the installed skill
// directory. Keeping the ignore list and the copy walk here keeps the two
// paths from drifting: the overlay path previously skipped directories
// outright, silently dropping every subdirectory sidecar in the catalog.
package skillres

import (
	"os"
	"path/filepath"
)

// IgnoredDirs are build and cache directories that never belong in an
// installed skill.
var IgnoredDirs = map[string]bool{
	".mypy_cache":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
	"__pycache__":   true,
	"_tmp":          true,
	"node_modules":  true,
}

// CopyTree recursively copies src to dst, skipping any entry named in ignore.
func CopyTree(src, dst string, ignore map[string]bool) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	for _, entry := range entries {
		if ignore[entry.Name()] {
			continue
		}
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := CopyTree(srcPath, dstPath, ignore); err != nil {
				return err
			}
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}
