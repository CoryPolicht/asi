package agnostic

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/track"
)

// _scriptExclude mirrors the Python _SCRIPT_EXCLUDE patterns.
var _scriptExclude = map[string]bool{
	"__pycache__":   true,
	".pytest_cache": true,
	".git":          true,
}

// ScriptDestinations returns destination directories for script installation
// based on scope.
//
// Local: repoRoot/.claude/scripts
// Global: ~/.claude/scripts
func ScriptDestinations(scope, repoRoot string) []string {
	destinations := []string{}
	if scope == "local" || scope == "both" {
		destinations = append(destinations, filepath.Join(repoRoot, ".claude", "scripts"))
	}
	if scope == "global" || scope == "both" {
		home := os.Getenv("HOME")
		if home == "" {
			home = os.Getenv("USERPROFILE")
		}
		if home == "" {
			home = "/tmp/asi-home"
		}
		destinations = append(destinations, filepath.Join(home, ".claude", "scripts"))
	}
	return destinations
}

// InstallScripts copies catalog script directories into .claude/scripts/.
// Each scriptID corresponds to a directory under catalog/scripts/<id>/.
// All files are copied verbatim (preserving subdirectory structure).
func InstallScripts(catalogRoot, repoRoot, scope string, scriptIDs []string, dryRun bool) ([]track.Asset, error) {
	if len(scriptIDs) == 0 {
		return []track.Asset{}, nil
	}

	scriptsDir := filepath.Join(catalogRoot, "scripts")
	scriptsInfo, err := os.Stat(scriptsDir)
	if err != nil || !scriptsInfo.IsDir() {
		msg.Warn(fmt.Sprintf("catalog/scripts/ directory not found: %s", scriptsDir))
		return []track.Asset{}, nil
	}

	destinations := ScriptDestinations(scope, repoRoot)
	var installed []track.Asset

	for _, destBase := range destinations {
		for _, sid := range scriptIDs {
			srcDir := filepath.Join(scriptsDir, sid)
			srcInfo, err := os.Stat(srcDir)
			if err != nil || !srcInfo.IsDir() {
				msg.Warn(fmt.Sprintf("script directory '%s' not found in catalog: %s", sid, srcDir))
				continue
			}

			dstDir := filepath.Join(destBase, sid)
			if dryRun {
				fileCount := countFiles(srcDir)
				msg.Info(fmt.Sprintf("[dry-run] scripts [%s] -> %s (%d files)", sid, dstDir, fileCount))
				installed = append(installed, track.Asset{
					Type:   "scripts",
					ID:     sid,
					Target: "claude",
					Path:   dstDir,
				})
				continue
			}

			if err := copyTreeIgnore(srcDir, dstDir, _scriptExclude); err != nil {
				return installed, fmt.Errorf("install: copy scripts %s: %w", sid, err)
			}
			fileCount := countFiles(dstDir)
			msg.Info(fmt.Sprintf("scripts [%s] -> %s (%d files)", sid, dstDir, fileCount))
			installed = append(installed, track.Asset{
				Type:   "scripts",
				ID:     sid,
				Target: "claude",
				Path:   dstDir,
			})
		}
	}
	return installed, nil
}

// UninstallScripts removes script directories from a .claude/scripts/ base.
func UninstallScripts(scriptIDs []string, destBase string, dryRun bool) ([]track.Asset, error) {
	if len(scriptIDs) == 0 {
		return []track.Asset{}, nil
	}

	destInfo, err := os.Stat(destBase)
	if err != nil || !destInfo.IsDir() {
		return []track.Asset{}, nil
	}

	var uninstalled []track.Asset
	for _, sid := range scriptIDs {
		dstDir := filepath.Join(destBase, sid)
		dirInfo, err := os.Stat(dstDir)
		if err != nil || !dirInfo.IsDir() {
			msg.Info(fmt.Sprintf("script directory '%s' not found at %s; skipping", sid, dstDir))
			continue
		}

		if dryRun {
			fileCount := countFiles(dstDir)
			msg.Info(fmt.Sprintf("[dry-run] remove scripts [%s] from %s (%d files)", sid, dstDir, fileCount))
		} else {
			if err := os.RemoveAll(dstDir); err != nil {
				msg.Warn(fmt.Sprintf("failed to remove scripts [%s] from %s: %v", sid, dstDir, err))
				continue
			}
			msg.Info(fmt.Sprintf("removed scripts [%s] from %s", sid, dstDir))
		}
		uninstalled = append(uninstalled, track.Asset{
			Type:   "scripts",
			ID:     sid,
			Target: "claude",
			Path:   dstDir,
		})
	}
	return uninstalled, nil
}

// countFiles recursively counts regular files under dir.
func countFiles(dir string) int {
	count := 0
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if !info.IsDir() {
			count++
		}
		return nil
	})
	return count
}
