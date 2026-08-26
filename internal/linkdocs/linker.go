// Package linkdocs symlinks repository documentation files into an Obsidian
// vault so they are searchable from a single location.
package linkdocs

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/gitignore"
)

// Options configures the linking behaviour.
type Options struct {
	DevRoot          string   // Root folder containing repos (e.g. C:\Users\coryp\Developer\)
	VaultPath        string   // Path to the Obsidian vault
	OutputDir        string   // Subfolder inside vault (e.g. "repo-docs")
	Extensions       []string // File extensions to match (e.g. [".md", ".txt"])
	IncludeCodesight bool     // Whether to include .codesight/ directories
	SkipRepos        []string // Repo folder names to skip
	DryRun           bool     // If true, don't create symlinks
	Clean            bool     // If true, remove stale symlinks after linking
}

// Result summarises the linking run.
type Result struct {
	LinkedCount  int
	SkippedCount int
	CleanedCount int
	ErrorCount   int
	Errors       []string
}

// ---------------------------------------------------------------------------
// Public API
// ---------------------------------------------------------------------------

// Run discovers git repos under opts.DevRoot, walks them for documentation
// files, and creates symlinks into the Obsidian vault at opts.VaultPath.
func Run(opts Options) Result {
	repos := discoverRepos(opts)
	skipSet := newSkipSet(opts.SkipRepos)

	vaultBase := filepath.Join(opts.VaultPath, opts.OutputDir)
	extSet := newExtSet(opts.Extensions)

	var res Result

	for _, repo := range repos {
		if _, skip := skipSet[filepath.Base(repo)]; skip {
			res.SkippedCount++
			continue
		}
		fmt.Printf("Processing %s...\n", filepath.Base(repo))
		r := linkRepo(repo, vaultBase, extSet, opts)
		res.LinkedCount += r.LinkedCount
		res.SkippedCount += r.SkippedCount
		res.ErrorCount += r.ErrorCount
		res.Errors = append(res.Errors, r.Errors...)
	}

	if opts.Clean {
		cleaned := removeStaleSymlinks(vaultBase, opts.DryRun)
		res.CleanedCount = cleaned
	}

	return res
}

// ---------------------------------------------------------------------------
// Repo discovery
// ---------------------------------------------------------------------------

// discoverRepos walks DevRoot one level deep, collects directories containing
// a .git entry, and filters out nested repos (a repo inside another repo).
// When DevRoot is itself a repo it is returned on its own — that is what
// `link-docs --repo <name>` relies on, since it points DevRoot at one repo.
func discoverRepos(opts Options) []string {
	absRoot, err := filepath.Abs(opts.DevRoot)
	if err != nil {
		return nil
	}

	if isRepo(absRoot) {
		return []string{absRoot}
	}

	entries, err := os.ReadDir(absRoot)
	if err != nil {
		return nil
	}

	var candidates []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if dir := filepath.Join(absRoot, e.Name()); isRepo(dir) {
			candidates = append(candidates, dir)
		}
	}

	// Remove nested repos: if path A is a prefix of path B, keep only A.
	return filterNested(candidates)
}

// isRepo reports whether dir holds a .git entry — either a directory or the
// gitdir file a worktree/submodule uses.
func isRepo(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func filterNested(paths []string) []string {
	// Sort shortest-first so parents appear before children.
	sorted := make([]string, len(paths))
	copy(sorted, paths)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if len(sorted[i]) > len(sorted[j]) {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}

	var out []string
	for _, p := range sorted {
		nested := false
		for j := 0; j < len(out); j++ {
			parent := out[j]
			if strings.HasPrefix(p, parent+string(filepath.Separator)) || p == parent {
				nested = true
				break
			}
		}
		if !nested {
			out = append(out, p)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Repo linking
// ---------------------------------------------------------------------------

// linkRepoResult mirrors Result for a single repo.
type linkRepoResult struct {
	LinkedCount  int
	SkippedCount int
	ErrorCount   int
	Errors       []string
}

var alwaysSkipDirs = map[string]struct{}{
	".git":         {},
	"node_modules": {},
	"vendor":       {},
	"bin":          {},
	"obj":          {},
	"target":       {},
	"dist":         {},
	"build":        {},
	".next":        {},
}

func linkRepo(repoPath string, vaultBase string, extSet map[string]struct{}, opts Options) linkRepoResult {
	var res linkRepoResult

	// Load .gitignore and compile patterns
	gitignorePath := filepath.Join(repoPath, ".gitignore")
	patterns := parseGitignore(gitignorePath)
	var matcher gitignore.Matcher
	if len(patterns) > 0 {
		matcher = gitignore.NewMatcher(patterns)
	} else {
		// Empty matcher — nothing is ignored by .gitignore.
		matcher = &emptyMatcher{}
	}

	repoName := filepath.Base(repoPath)

	_ = filepath.Walk(repoPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, fmt.Sprintf("%s: %v", path, err))
			return nil // continue walking
		}

		rel, _ := filepath.Rel(repoPath, path)
		if rel == "." {
			return nil
		}

		// Check if any ancestor directory should be skipped.
		if shouldSkipPath(rel, opts.IncludeCodesight) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			res.SkippedCount++
			return nil
		}

		// Gitignore check (use relative path from repo root)
		if matcher.Match(splitPath(rel), info.IsDir()) {
			if info.IsDir() {
				return filepath.SkipDir
			}
			res.SkippedCount++
			return nil
		}

		if info.IsDir() {
			return nil
		}

		// Extension check
		if !hasExtension(filepath.Ext(path), extSet) {
			return nil
		}

		// Compute symlink path
		source, err := filepath.Abs(path)
		if err != nil {
			res.ErrorCount++
			res.Errors = append(res.Errors, fmt.Sprintf("failed to resolve %s: %v", path, err))
			return nil
		}
		linkPath := filepath.Join(vaultBase, repoName, rel)

		// Create link
		if createSymlink(source, linkPath, opts.DryRun) {
			res.LinkedCount++
		} else {
			res.SkippedCount++
		}
		return nil
	})

	fmt.Printf("  Linked %d, skipped %d, errors %d\n", res.LinkedCount, res.SkippedCount, res.ErrorCount)
	return res
}

// emptyMatcher is a no-op matcher for repos without a .gitignore.
type emptyMatcher struct{}

func (emptyMatcher) Match([]string, bool) bool { return false }

// shouldSkipPath checks whether any component of the relative path is in the
// always-skip set or is ".codesight" when IncludeCodesight is false.
func shouldSkipPath(rel string, includeCodesight bool) bool {
	parts := strings.Split(rel, string(filepath.Separator))
	for _, part := range parts {
		_, skip := alwaysSkipDirs[strings.ToLower(part)]
		if skip {
			return true
		}
		if !includeCodesight && strings.ToLower(part) == ".codesight" {
			return true
		}
	}
	return false
}

// splitPath splits a relative path on the OS separator into components.
func splitPath(rel string) []string {
	return strings.Split(rel, string(filepath.Separator))
}

// parseGitignore reads a .gitignore file and returns parsed Pattern entries.
func parseGitignore(path string) []gitignore.Pattern {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var patterns []gitignore.Pattern
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		patterns = append(patterns, gitignore.ParsePattern(line, nil))
	}
	return patterns
}

// createSymlink creates a symlink at linkPath pointing to source.
// Returns true on success, false when a warning was emitted (or skipped in dry-run).
func createSymlink(source, linkPath string, dryRun bool) bool {
	linkDir := filepath.Dir(linkPath)
	if !dryRun {
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			fmt.Printf("  ERROR creating dir %s: %v\n", linkDir, err)
			return false
		}
	}

	// Check what already exists at linkPath
	fi, err := os.Lstat(linkPath)
	if err == nil {
		// Something exists — inspect it
		if fi.Mode()&os.ModeSymlink != 0 {
			existing, e := os.Readlink(linkPath)
			if e == nil {
				// Same target? Skip silently.
				if existing == source {
					return true
				}
			}
			// Different target or broken — remove and recreate
			if !dryRun {
				if rmErr := os.Remove(linkPath); rmErr != nil {
					fmt.Printf("  WARN failed to remove existing symlink %s: %v\n", linkPath, rmErr)
					return false
				}
			} else {
				fmt.Printf("  [dry-run] remove existing symlink %s\n", linkPath)
			}
		} else {
			// Regular file exists — skip with warning
			fmt.Printf("  WARN regular file at %s, skipping\n", linkPath)
			return false
		}
	}

	if dryRun {
		fmt.Printf("  [dry-run] symlink %s -> %s\n", linkPath, source)
		return true
	}

	if err := os.Symlink(source, linkPath); err != nil {
		fmt.Printf("  ERROR creating symlink %s: %v\n", linkPath, err)
		return false
	}
	return true
}

// ---------------------------------------------------------------------------
// Clean mode
// ---------------------------------------------------------------------------

// removeStaleSymlinks walks dir and removes any symlink whose target no longer
// exists. Returns the number of removed (or dry-run counted) links.
func removeStaleSymlinks(dir string, dryRun bool) int {
	count := 0
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return 0
	}
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, e := os.Readlink(path)
			if e != nil {
				return nil
			}
			if _, e := os.Stat(target); os.IsNotExist(e) {
				if dryRun {
					fmt.Printf("  [dry-run] clean stale symlink %s -> %s\n", path, target)
				} else {
					if rmErr := os.Remove(path); rmErr != nil {
						fmt.Printf("  WARN failed to remove stale symlink %s: %v\n", path, rmErr)
					}
				}
				count++
			}
		}
		return nil
	})
	return count
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

func newSkipSet(names []string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, n := range names {
		set[n] = struct{}{}
	}
	return set
}

func newExtSet(extensions []string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, e := range extensions {
		set[strings.ToLower(e)] = struct{}{}
	}
	return set
}

func hasExtension(ext string, set map[string]struct{}) bool {
	_, ok := set[strings.ToLower(ext)]
	return ok
}
