package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"
)

var (
	qiIP            string
	qiBranch        string
	qiCwd           string
	qiDryRun        bool
	qiSkipPreflight bool
	qiSkipReview    bool
	qiObsidianRoot  string
	qiBundleOutput  string
	qiTimeout       int
	qiDebug         bool
)

var qwenImplementCmd = &cobra.Command{
	Use:   "qwen-implement",
	Short: "Drive the Qwen implementation orchestrator",
	Long:  "Executes the local Qwen implementation steps defined by an IP markdown file.",
	Run: func(cmd *cobra.Command, args []string) {
		if qiIP == "" {
			fmt.Fprintln(os.Stderr, "Error: required flag(s) \"--ip\" not set")
			_ = cmd.Usage()
			os.Exit(1)
		}

		// Resolve paths
		_, _, repoRoot, err := resolvePaths()
		if err != nil {
			fmt.Fprintf(os.Stderr, "ERROR: %v\n", err)
			os.Exit(1)
		}
		qiDir := filepath.Join(repoRoot, "dev-tools", "qwen-implement")
		qiPy := filepath.Join(qiDir, "run.py")

		if _, err := os.Stat(qiPy); os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "ERROR: qwen-implement orchestrator not found at %s. Run 'asi qwen-implement' from the bears-eat-beets repository root.\n", qiPy)
			os.Exit(1)
		}

		var pythonBin string
		if p := os.Getenv("PYTHON_BIN"); p != "" {
			pythonBin = p
		} else if runtimeGoos := os.Getenv("OS"); runtimeGoos == "Windows_NT" {
			pythonBin = "python"
		} else {
			pythonBin = "python3"
		}

		runArgs := []string{qiPy, "--ip", qiIP}
		if qiBranch != "" {
			runArgs = append(runArgs, "--branch", qiBranch)
		}
		if qiCwd != "" {
			runArgs = append(runArgs, "--cwd", qiCwd)
		}
		if qiDryRun {
			runArgs = append(runArgs, "--dry-run")
		}
		if qiSkipPreflight {
			runArgs = append(runArgs, "--skip-preflight")
		}
		if qiSkipReview {
			runArgs = append(runArgs, "--skip-review")
		}
		if qiObsidianRoot != "" {
			runArgs = append(runArgs, "--obsidian-root", qiObsidianRoot)
		}
		if qiBundleOutput != "" {
			runArgs = append(runArgs, "--bundle-output", qiBundleOutput)
		}
		if qiTimeout > 0 {
			runArgs = append(runArgs, "--timeout", strconv.Itoa(qiTimeout))
		}
		if qiDebug {
			runArgs = append(runArgs, "--debug")
		}

		// Deterministic Gitea identity: run.py and its headless claude
		// dispatches inherit the local-qwen channel; the shell-profile
		// selector resolves it to agent-local-qwen without model action.
		_ = os.Setenv("GITEA_AGENT_CHANNEL", "local-qwen")

		subCmd := exec.Command(pythonBin, runArgs...)
		subCmd.Dir = qiDir
		subCmd.Stdout = os.Stdout
		subCmd.Stderr = os.Stderr

		err = subCmd.Run()
		if err != nil {
			if exitError, ok := err.(*exec.ExitError); ok {
				os.Exit(exitError.ExitCode())
			}
			fmt.Fprintf(os.Stderr, "Failed to run qwen-implement: %v\n", err)
			os.Exit(1)
		}
	},
}

func init() {
	qwenImplementCmd.Flags().StringVar(&qiIP, "ip", "", "Path to the IP markdown file (required)")
	qwenImplementCmd.Flags().StringVar(&qiBranch, "branch", "", "Override branch derived from the IP")
	qwenImplementCmd.Flags().StringVar(&qiCwd, "cwd", "", "Working directory for repomix + qwen dispatch")
	qwenImplementCmd.Flags().BoolVar(&qiDryRun, "dry-run", false, "Run through bundle; skip dispatch")
	qwenImplementCmd.Flags().BoolVar(&qiSkipPreflight, "skip-preflight", false, "Skip the LM Studio probe")
	qwenImplementCmd.Flags().BoolVar(&qiSkipReview, "skip-review", false, "Skip the Opus review step")
	qwenImplementCmd.Flags().StringVar(&qiObsidianRoot, "obsidian-root", "", "Obsidian vault root")
	qwenImplementCmd.Flags().StringVar(&qiBundleOutput, "bundle-output", "", "Bundle XML path")
	qwenImplementCmd.Flags().IntVar(&qiTimeout, "timeout", 0, "Per-dispatch timeout (seconds)")
	qwenImplementCmd.Flags().BoolVar(&qiDebug, "debug", false, "Enable debug output")
}
