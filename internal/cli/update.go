package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"
	"github.com/corypolicht/asi/internal/config"
	"github.com/corypolicht/asi/internal/remote"
	"github.com/corypolicht/asi/internal/selfupdate"
)

var (
	updateCheckOnly bool
	updateSync      bool
)

func init() {
	updateCmd.Flags().BoolVar(&updateCheckOnly, "check", false, "Check for available updates without installing")
	updateCmd.Flags().BoolVar(&updateSync, "sync", false, "Re-sync target overlays after successfully updating binary and catalog")
}

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update the asi binary and catalog from the latest Gitea release",
	Run: func(cmd *cobra.Command, args []string) {
		runUpdate(cmd, args)
	},
}

func runUpdate(cmd *cobra.Command, args []string) {
	cfg, err := config.Load(config.Path())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: failed to load config: %v\n", err)
		os.Exit(1)
	}

	if cfg.Remote.URL == "" {
		fmt.Fprintln(os.Stderr, "Error: remote.url is not configured. Run 'asi config set-remote <url>' first.")
		os.Exit(1)
	}

	baseURL, owner, repo, err := selfupdate.ParseGiteaOwnerRepo(cfg.Remote.URL)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	token, err := remote.ResolveAuthToken(nonInteractive)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	rel, err := selfupdate.LatestRelease(baseURL, owner, repo, token)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	latest := strings.TrimPrefix(rel.TagName, "v")

	if !force && !updateCheckOnly && latest == Version {
		fmt.Printf("Already up to date (v%s).\n", Version)
		return
	}

	if updateCheckOnly {
		fmt.Printf("Current: v%s\nLatest:  v%s\n", Version, latest)
		return
	}

	asset, err := selfupdate.AssetForPlatform(rel, runtime.GOOS)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Download the release archive.
	tmpFile, err := os.CreateTemp("", "asi-update-*.tar.gz")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: create temp file: %v\n", err)
		os.Exit(1)
	}
	tmpName := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tmpName) }()

	if err := selfupdate.DownloadAsset(asset.BrowserDownloadURL, token, tmpName); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Optional checksum verification if a checksum manifest asset is present.
	if checksumAsset, found := selfupdate.FindChecksumAsset(rel); found {
		csTmp, err := os.CreateTemp("", "asi-checksum-*.txt")
		if err == nil {
			csPath := csTmp.Name()
			_ = csTmp.Close()
			defer func() { _ = os.Remove(csPath) }()

			if downloadErr := selfupdate.DownloadAsset(checksumAsset.BrowserDownloadURL, token, csPath); downloadErr == nil {
				if csBytes, readErr := os.ReadFile(csPath); readErr == nil {
					if expectedHash, parseErr := selfupdate.ParseChecksumFile(string(csBytes), asset.Name); parseErr == nil {
						if verifyErr := selfupdate.VerifySHA256Checksum(tmpName, expectedHash); verifyErr != nil {
							fmt.Fprintf(os.Stderr, "Error: checksum verification failed: %v\n", verifyErr)
							os.Exit(1)
						}
					}
				}
			}
		}
	}

	// Resolve the running executable path.
	exePath, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
	// Resolve symlinks if possible.
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}
	exeDir := filepath.Dir(exePath)

	// Extract to a staging directory. This MUST be a sibling of exeDir (not
	// the system temp dir): SwapInPlace below uses os.Rename to move the
	// staged binary/catalog into place, and os.Rename cannot cross a
	// filesystem boundary (EXDEV / "invalid cross-device link"). A system
	// temp dir (e.g. tmpfs-backed /tmp) is very often a different filesystem
	// than the install directory, so staging must happen next to the target.
	stageDir, err := os.MkdirTemp(exeDir, "asi-update-stage-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: create stage dir: %v\n", err)
		os.Exit(1)
	}
	defer func() { _ = os.RemoveAll(stageDir) }()

	if err := selfupdate.ExtractTarGz(tmpName, stageDir); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Determine binary name for this platform.
	binName := "asi"
	if runtime.GOOS == "windows" {
		binName = "asi.exe"
	}

	// Verify staged binary and catalog exist.
	stagedBinary := filepath.Join(stageDir, binName)
	stagedCatalog := filepath.Join(stageDir, "catalog", "agents.json")
	if _, err := os.Stat(stagedBinary); err != nil {
		fmt.Fprintf(os.Stderr, "Error: staged archive missing binary %q\n", binName)
		os.Exit(1)
	}
	if _, err := os.Stat(stagedCatalog); err != nil {
		fmt.Fprintln(os.Stderr, "Error: staged archive missing catalog/agents.json")
		os.Exit(1)
	}

	targetBinary := filepath.Join(exeDir, binName)
	targetCatalog := filepath.Join(exeDir, "catalog")
	newBinary := stagedBinary
	newCatalog := filepath.Join(stageDir, "catalog")

	if err := selfupdate.SwapInPlace(newBinary, newCatalog, targetBinary, targetCatalog); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("Updated asi from v%s to v%s (%s).\n", Version, latest, targetBinary)

	if updateSync {
		fmt.Println("Re-syncing target overlays...")
		runSync(cmd, args)
	}
}
