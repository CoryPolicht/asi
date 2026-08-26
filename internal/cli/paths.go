package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/remote"
)

// resolvePaths resolves catalogRoot, targetsRoot, and repoRoot (the install
// destination, always CWD). Catalog/targets resolution order:
//
//  1. config catalog.dir      — explicit local override in ~/.asi/config.json
//  2. source == "remote"      — remote.SyncRemoteCacheDefault() into the
//     configured cache dir, then <cache>/catalog
//  3. sibling of os.Executable() — the catalog shipped beside the binary
//  4. CWD upward walk         — dev-loop fallback (go run compiles to a temp
//     dir, so os.Executable() can't find the repo catalog)
//  5. hard error listing every location that was probed
func resolvePaths() (catalogRoot, targetsRoot, repoRoot string, err error) {
	repoRoot, ferr := os.Getwd()
	if ferr != nil {
		repoRoot = "."
	}

	cfg, _ := config.Load(config.Path())
	var probed []string

	// 1. Explicit config override.
	if dir := config.ExpandedCatalogDir(cfg); dir != "" {
		cat := filepath.Join(dir, "catalog")
		targ := filepath.Join(dir, "targets")
		if _, statErr := os.Stat(filepath.Join(cat, "agents.json")); statErr == nil {
			return cat, targ, repoRoot, nil
		}
		probed = append(probed, fmt.Sprintf("config catalog.dir=%s (no catalog/agents.json found)", dir))
	}

	// 2. Remote source.
	catalogSource := strings.ToLower(strings.TrimSpace(source))
	if catalogSource == "" {
		catalogSource = cfg.Catalog.Source
	}
	if catalogSource == config.CatalogSourceRemote {
		cachePath, syncErr := remote.SyncRemoteCacheDefault(cfg, nonInteractive)
		if syncErr != nil {
			probed = append(probed, fmt.Sprintf("remote source (%v)", syncErr))
		} else {
			return filepath.Join(cachePath, "catalog"), filepath.Join(cachePath, "targets"), repoRoot, nil
		}
	}

	// 3. Sibling of the running executable — the shipped default.
	if exePath, exeErr := os.Executable(); exeErr == nil {
		if resolved, resolveErr := filepath.EvalSymlinks(exePath); resolveErr == nil {
			exePath = resolved
		}
		exeDir := filepath.Dir(exePath)
		cat := filepath.Join(exeDir, "catalog")
		targ := filepath.Join(exeDir, "targets")
		if _, statErr := os.Stat(filepath.Join(cat, "agents.json")); statErr == nil {
			return cat, targ, repoRoot, nil
		}
		probed = append(probed, fmt.Sprintf("executable sibling=%s", cat))
	}

	// 4. CWD upward walk — dev-loop fallback for `go run`.
	dir := repoRoot
	for {
		cat := filepath.Join(dir, "catalog")
		targ := filepath.Join(dir, "targets")
		if _, statErr := os.Stat(filepath.Join(cat, "agents.json")); statErr == nil {
			return cat, targ, repoRoot, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	probed = append(probed, fmt.Sprintf("CWD upward walk from=%s", repoRoot))

	return "", "", repoRoot, fmt.Errorf(
		"could not locate the asi catalog. Probed:\n  - %s\n"+
			"Fix by setting an explicit path (asi config set-catalog-dir <path>), "+
			"enabling remote sync (asi config set-remote <url> && asi config set-catalog-source remote), "+
			"or running the binary with its shipped catalog/ directory alongside it",
		strings.Join(probed, "\n  - "),
	)
}
