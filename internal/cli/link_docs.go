// Package cli (link_docs) implements the "asi link-docs" subcommand.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/linkdocs"
)

var (
	linkDocsRepo  string
	linkDocsClean bool
)

var linkDocsCmd = &cobra.Command{
	Use:   "link-docs",
	Short: "Symlink repo documentation into the Obsidian vault",
	Long: `Scans all repos under the dev root, finds documentation files,
and creates symlinks in the Obsidian vault's repo-docs folder. This makes
repo docs searchable in Obsidian while keeping them as source-of-truth
in their repos.

Uses settings from ~/.asi/config.json (link_docs section). Override with:
  asi config set-dev-root <path>
  asi config set-vault-path <path>
  asi config set-output-dir <dir>
  asi config set-include-codesight true|false
  asi config set-skip-repos repo1,repo2`,
	Run: func(cmd *cobra.Command, args []string) {
		runLinkDocs(cmd, args)
	},
}

func init() {
	linkDocsCmd.Flags().StringVar(&linkDocsRepo, "repo", "", "Only process a specific repo by name")
	linkDocsCmd.Flags().BoolVar(&linkDocsClean, "clean", false, "Remove stale symlinks after linking")
}

func runLinkDocs(cmd *cobra.Command, args []string) {
	cfg, err := config.Load(config.Path())
	if err != nil {
		cfg = config.Default()
	}

	// Resolve DevRoot
	devRoot := cfg.LinkDocs.DevRoot
	if linkDocsRepo != "" {
		if devRoot == "" {
			devRoot = defaultDevRoot()
		}
		devRoot = filepath.Join(devRoot, linkDocsRepo)
	} else if devRoot == "" {
		devRoot = defaultDevRoot()
	}

	// Resolve VaultPath
	vaultPath := cfg.LinkDocs.VaultPath
	if vaultPath == "" {
		vaultPath = defaultVaultPath()
	}

	// Resolve OutputDir
	outputDir := cfg.LinkDocs.OutputDir
	if outputDir == "" {
		outputDir = "repo-docs"
	}

	// Extensions default when empty.
	extensions := cfg.LinkDocs.Extensions
	if len(extensions) == 0 {
		extensions = []string{".md", ".txt"}
	}

	opts := linkdocs.Options{
		DevRoot:          devRoot,
		VaultPath:        vaultPath,
		OutputDir:        outputDir,
		Extensions:       extensions,
		IncludeCodesight: cfg.LinkDocs.IncludeCodesight,
		SkipRepos:        cfg.LinkDocs.SkipRepos,
		DryRun:           dryRun,
		Clean:            linkDocsClean,
	}

	res := linkdocs.Run(opts)

	fmt.Printf("\nResult: %d linked, %d skipped, %d cleaned, %d errors\n",
		res.LinkedCount, res.SkippedCount, res.CleanedCount, res.ErrorCount)

	for _, e := range res.Errors {
		fmt.Fprintf(os.Stderr, "  ERROR: %s\n", e)
	}

	if res.ErrorCount > 0 {
		if runtime.GOOS == "windows" {
			fmt.Fprintln(os.Stderr, "\nHint: On Windows, symlink creation requires Developer Mode.")
			fmt.Fprintln(os.Stderr, "  Enable Developer Mode in Settings > Privacy > For Developers")
		}
		os.Exit(1)
	}
}

func defaultDevRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "C:\\Users\\coryp\\Developer"
	}
	return filepath.Join(home, "Developer")
}

func defaultVaultPath() string {
	return filepath.Join(defaultDevRoot(), "obsidian-sync")
}
