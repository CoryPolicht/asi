package agnostic

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/corypolicht/asi/internal/msg"
	"github.com/corypolicht/asi/internal/track"
)

// CommandDestinations returns destination directories for slash-command
// installation based on scope.
//
// Local: repoRoot/.claude/commands
// Global: ~/.claude/commands
func CommandDestinations(scope, repoRoot string) []string {
	destinations := []string{}
	if scope == "local" || scope == "both" {
		destinations = append(destinations, filepath.Join(repoRoot, ".claude", "commands"))
	}
	if scope == "global" || scope == "both" {
		home := os.Getenv("HOME")
		if home == "" {
			home = os.Getenv("USERPROFILE")
		}
		if home == "" {
			home = "/tmp/asi-home"
		}
		destinations = append(destinations, filepath.Join(home, ".claude", "commands"))
	}
	return destinations
}

// InstallSlashCommands copies catalog/commands/*.md files into .claude/commands/.
// Commands are copied verbatim; no transformation is applied.
func InstallSlashCommands(catalogRoot, repoRoot, scope string, commandIDs []string, dryRun bool) ([]track.Asset, error) {
	if len(commandIDs) == 0 {
		return []track.Asset{}, nil
	}

	commandsDir := filepath.Join(catalogRoot, "commands")
	commandsInfo, err := os.Stat(commandsDir)
	if err != nil || !commandsInfo.IsDir() {
		msg.Warn(fmt.Sprintf("catalog/commands/ directory not found: %s", commandsDir))
		return []track.Asset{}, nil
	}

	destinations := CommandDestinations(scope, repoRoot)
	var installed []track.Asset

	for _, destDir := range destinations {
		for _, cid := range commandIDs {
			src := filepath.Join(commandsDir, cid+".md")
			srcInfo, err := os.Stat(src)
			if err != nil || srcInfo.IsDir() {
				msg.Warn(fmt.Sprintf("slash-command '%s' not found in catalog: %s", cid, src))
				continue
			}

			dst := filepath.Join(destDir, cid+".md")
			if dryRun {
				msg.Info(fmt.Sprintf("[dry-run] slash-command %s -> %s", cid, dst))
				installed = append(installed, track.Asset{
					Type:   "slash-command",
					ID:     cid,
					Target: "claude",
					Path:   dst,
				})
				continue
			}

			data, err := os.ReadFile(src)
			if err != nil {
				return installed, fmt.Errorf("install: read command %s: %w", cid, err)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return installed, fmt.Errorf("install: create command dir %s: %w", filepath.Dir(dst), err)
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return installed, fmt.Errorf("install: write command %s: %w", dst, err)
			}
			msg.Info(fmt.Sprintf("claude [slash-command] %s -> %s", cid, dst))
			installed = append(installed, track.Asset{
				Type:   "slash-command",
				ID:     cid,
				Target: "claude",
				Path:   dst,
			})
		}
	}
	return installed, nil
}
