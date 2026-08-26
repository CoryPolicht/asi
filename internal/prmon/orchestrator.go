package prmon

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type OrchestratorOptions struct {
	ConfigPath   string
	SettingsPath string
	RepoFilter   string
	PRFilter     string
	DryRun       bool
	Debug        bool
}

// lockStaleness is the age beyond which a lock file is considered
// abandoned (e.g. left behind by a crashed run) and eligible for takeover.
const lockStaleness = 2 * time.Hour

// errLockHeld is returned by acquireLock when a live process genuinely
// holds the lock. It is distinct from other acquireLock errors so callers
// can tell "someone else is running" apart from a filesystem failure.
var errLockHeld = errors.New("prmon: lock held by another run")

// Action executors are exposed as package-level function variables so
// tests can substitute stubs without invoking real scripts, Claude
// binaries, or network calls.
var (
	executeReviewFn          = ExecuteReview
	executeAddressFeedbackFn = ExecuteAddressFeedback
	executeMergeFn           = ExecuteMerge
)

func getPRMonitorRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return filepath.Join(dir, "dev-tools", "pr-monitor"), nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return cwd, nil
}

func resolvePath(base, p string) string {
	if p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Clean(filepath.Join(base, p))
}

// parsePRFilter parses a "--pr" filter value of the form "repo#123" or
// "owner/repo#123" into a repo name and PR number. A malformed value
// (missing "#", or a non-numeric PR number) returns a non-nil error so the
// caller fails loudly instead of silently matching no PRs.
func parsePRFilter(prFilter string) (repo string, number int, err error) {
	if prFilter == "" {
		return "", 0, nil
	}
	parts := strings.Split(prFilter, "#")
	if len(parts) != 2 || parts[1] == "" {
		return "", 0, fmt.Errorf("invalid --pr filter %q: expected format repo#123 or owner/repo#123", prFilter)
	}
	repoPart := parts[0]
	if strings.Contains(repoPart, "/") {
		subparts := strings.Split(repoPart, "/")
		repo = subparts[1]
	} else {
		repo = repoPart
	}
	if _, scanErr := fmt.Sscanf(parts[1], "%d", &number); scanErr != nil {
		return "", 0, fmt.Errorf("invalid --pr filter %q: PR number %q is not numeric: %w", prFilter, parts[1], scanErr)
	}
	return repo, number, nil
}

func mapToPRInfo(pr map[string]any) PRInfo {
	info := PRInfo{
		Number:    toInt(pr["number"]),
		Draft:     false,
		Mergeable: nil,
	}

	if draft, ok := pr["draft"].(bool); ok {
		info.Draft = draft
	}

	if head, ok := pr["head"].(map[string]any); ok {
		if sha, ok := head["sha"].(string); ok {
			info.HeadSHA = sha
		}
	}

	if user, ok := pr["user"].(map[string]any); ok {
		if login, ok := user["login"].(string); ok {
			info.Author = login
		}
	} else if user, ok := pr["user"].(map[string]interface{}); ok {
		if login, ok := user["login"].(string); ok {
			info.Author = login
		}
	}

	info.Mergeable = pr["mergeable"]
	if conf, ok := pr["has_merge_conflicts"].(bool); ok {
		info.HasMergeConflicts = conf
	}

	return info
}

func writeHealth(
	healthPath string,
	runID string,
	preflightOK bool,
	preflightResults []CheckResult,
	runStarted bool,
	runFinished bool,
	errVal error,
) {
	var errStr *string
	if errVal != nil {
		s := errVal.Error()
		errStr = &s
	}

	type checkRecord struct {
		Name   string `json:"name"`
		OK     bool   `json:"ok"`
		Detail string `json:"detail"`
	}

	checks := make([]checkRecord, len(preflightResults))
	for i, r := range preflightResults {
		checks[i] = checkRecord(r)
	}

	record := map[string]any{
		"schema_version":   1,
		"updated_at":       time.Now().UTC().Format(time.RFC3339),
		"pid":              os.Getpid(),
		"run_id":           runID,
		"preflight_ok":     preflightOK,
		"run_started":      runStarted,
		"run_finished":     runFinished,
		"error":            errStr,
		"preflight_checks": checks,
	}

	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		log.Printf("Failed to marshal health record: %v", err)
		return
	}

	_ = os.MkdirAll(filepath.Dir(healthPath), 0755)
	_ = os.WriteFile(healthPath, data, 0644)
}

// tryCreateLock attempts to atomically create the lock file, failing with
// an os.IsExist error if a lock file is already present. This avoids the
// stat-then-write TOCTOU window of a separate existence check followed by
// a write.
func tryCreateLock(lockPath string) (bool, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0644)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprintf(f, "%d", os.Getpid()); err != nil {
		return false, err
	}
	return true, nil
}

// acquireLock atomically creates lockPath. If a lock file already exists,
// it is inspected: a lock older than lockStaleness is treated as abandoned
// (e.g. left behind by a crash) and taken over after exactly one removal +
// retry; a lock that is still fresh is treated as genuinely held, and
// acquireLock returns (false, errLockHeld-wrapped error) rather than a
// silent (false, nil) so callers can distinguish "already running" from
// success and record it as a real skip.
func acquireLock(lockPath string) (bool, error) {
	if err := os.MkdirAll(filepath.Dir(lockPath), 0755); err != nil {
		return false, err
	}

	ok, err := tryCreateLock(lockPath)
	if err == nil {
		return ok, nil
	}
	if !os.IsExist(err) {
		return false, err
	}

	info, statErr := os.Stat(lockPath)
	if statErr != nil {
		if os.IsNotExist(statErr) {
			// Lock disappeared between our create attempt and the stat;
			// retry the create exactly once.
			return tryCreateLock(lockPath)
		}
		return false, statErr
	}

	if time.Since(info.ModTime()) <= lockStaleness {
		pidBytes, _ := os.ReadFile(lockPath)
		return false, fmt.Errorf("%w: pid=%s path=%s", errLockHeld, strings.TrimSpace(string(pidBytes)), lockPath)
	}

	// Lock is stale: remove it and retry the create exactly once.
	if rmErr := os.Remove(lockPath); rmErr != nil && !os.IsNotExist(rmErr) {
		return false, rmErr
	}
	ok, err = tryCreateLock(lockPath)
	if err != nil {
		if os.IsExist(err) {
			// Another process re-acquired the lock in the race window
			// between our stale takeover and retry; give up with the
			// same distinct held error.
			return false, fmt.Errorf("%w: lock re-acquired during stale takeover, path=%s", errLockHeld, lockPath)
		}
		return false, err
	}
	return ok, nil
}

func releaseLock(lockPath string) {
	_ = os.Remove(lockPath)
}

func Run(opts OrchestratorOptions) error {
	prMonitorRoot, err := getPRMonitorRoot()
	if err != nil {
		return err
	}

	configPath := opts.ConfigPath
	if configPath == "" {
		configPath = os.Getenv("PR_MONITOR_CONFIG")
		if configPath == "" {
			configPath = filepath.Join(prMonitorRoot, "config", "repos.json")
		}
	}

	settingsPath := opts.SettingsPath
	if settingsPath == "" {
		settingsPath = os.Getenv("PR_MONITOR_SETTINGS")
		if settingsPath == "" {
			settingsPath = filepath.Join(prMonitorRoot, "config", "settings.json")
		}
	}

	configBytes, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read config repos.json: %w", err)
	}

	var config ReposConfig
	if err := json.Unmarshal(configBytes, &config); err != nil {
		return fmt.Errorf("parse config repos.json: %w", err)
	}

	settingsBytes, err := os.ReadFile(settingsPath)
	if err != nil {
		return fmt.Errorf("read settings.json: %w", err)
	}

	var settings map[string]any
	if err := json.Unmarshal(settingsBytes, &settings); err != nil {
		return fmt.Errorf("parse settings.json: %w", err)
	}

	// Setup logger directory and file
	logDir := resolvePath(prMonitorRoot, "logs")
	logLevel := "INFO"
	if logCfg, ok := settings["logging"].(map[string]any); ok {
		if dir, ok := logCfg["dir"].(string); ok {
			logDir = resolvePath(prMonitorRoot, dir)
		}
		if lvl, ok := logCfg["level"].(string); ok {
			logLevel = lvl
		}
	}
	if opts.Debug {
		logLevel = "DEBUG"
	}

	_ = os.MkdirAll(logDir, 0755)
	logFile, err := os.OpenFile(filepath.Join(logDir, "pr_monitor.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err == nil {
		mw := io.MultiWriter(os.Stderr, logFile)
		log.SetOutput(mw)
		log.SetFlags(log.LstdFlags | log.Lmicroseconds)
		defer func() {
			log.SetOutput(os.Stderr)
			_ = logFile.Close()
		}()
	}
	log.Printf("[prmon] Starting run (logLevel=%s)\n", logLevel)

	token := os.Getenv("GITEA_TOKEN")
	if token == "" {
		log.Println("[prmon] ERROR: GITEA_TOKEN is not set")
		return fmt.Errorf("missing_gitea_token")
	}

	var reviewerUser string
	if envUser := os.Getenv("REVIEWER_GITEA_USER"); envUser != "" {
		reviewerUser = envUser
	} else if defs, ok := config.Defaults["reviewer_user"].(string); ok {
		reviewerUser = defs
	}

	runID := time.Now().UTC().Format("20060102T150405")
	runSettings, _ := settings["run"].(map[string]any)
	if runSettings == nil {
		runSettings = make(map[string]any)
	}
	healthFile, _ := runSettings["health_file"].(string)
	if healthFile == "" {
		healthFile = "logs/health.json"
	}
	healthPath := resolvePath(prMonitorRoot, healthFile)

	claudeCfg, _ := settings["claude"].(map[string]any)
	if claudeCfg == nil {
		return fmt.Errorf("missing claude section in settings")
	}

	claudeBin, _ := claudeCfg["bin"].(string)
	if envBin := os.Getenv("CLAUDE_BIN"); envBin != "" {
		claudeBin = envBin
		claudeCfg["bin"] = envBin
	}

	agentBodyPath, _ := claudeCfg["agent_body_path"].(string)
	agentBodyFallback, _ := claudeCfg["agent_body_fallback"].(string)
	evaluatorBodyPath, _ := claudeCfg["evaluator_body_path"].(string)
	evaluatorBodyFallback, _ := claudeCfg["evaluator_body_fallback"].(string)

	giteaHost := ""
	if hostVal, ok := config.Defaults["host"].(string); ok {
		giteaHost = hostVal
	}

	// Prepare preflight configuration
	preflightCfg := Config{
		ClaudeBin:             claudeBin,
		GiteaHost:             giteaHost,
		GiteaUser:             reviewerUser,
		GiteaToken:            token,
		AgentBodyPath:         resolvePath(prMonitorRoot, agentBodyPath),
		AgentBodyFallback:     resolvePath(prMonitorRoot, agentBodyFallback),
		EvaluatorBodyPath:     resolvePath(prMonitorRoot, evaluatorBodyPath),
		EvaluatorBodyFallback: resolvePath(prMonitorRoot, evaluatorBodyFallback),
	}

	preflightResults := RunAll(preflightCfg)
	preflightOK := Evaluate(preflightResults)
	writeHealth(healthPath, runID, preflightOK, preflightResults, false, false, nil)

	if !preflightOK && !opts.DryRun {
		log.Println("[prmon] ERROR: preflight checks failed, aborting")
		return fmt.Errorf("preflight_failed_aborting")
	}

	lockFile, _ := runSettings["lock_file"].(string)
	if lockFile == "" {
		lockFile = "logs/pr_monitor.lock"
	}
	lockPath := resolvePath(prMonitorRoot, lockFile)

	if !opts.DryRun {
		ok, lockErr := acquireLock(lockPath)
		if lockErr != nil {
			if errors.Is(lockErr, errLockHeld) {
				log.Printf("[prmon] Warning: lock held at %s, exiting: %v\n", lockPath, lockErr)
			}
			return lockErr
		}
		if !ok {
			return fmt.Errorf("prmon: failed to acquire lock at %s: unknown state", lockPath)
		}
		defer releaseLock(lockPath)
	}

	// Load Claude templates
	agentBody, err := LoadAgentBody(preflightCfg.AgentBodyPath, preflightCfg.AgentBodyFallback)
	if err != nil {
		return err
	}
	evaluatorBody, err := LoadAgentBody(preflightCfg.EvaluatorBodyPath, preflightCfg.EvaluatorBodyFallback)
	if err != nil {
		return err
	}

	// Setup PR filter
	var prFilterNum int
	if opts.PRFilter != "" {
		prFilterRepo, num, parseErr := parsePRFilter(opts.PRFilter)
		if parseErr != nil {
			return parseErr
		}
		prFilterNum = num
		opts.RepoFilter = prFilterRepo
	}

	var runErr error
	writeHealth(healthPath, runID, preflightOK, preflightResults, true, false, nil)

	defer func() {
		writeHealth(healthPath, runID, preflightOK, preflightResults, true, true, runErr)
	}()

	maxPRs := 10
	if m, ok := runSettings["max_prs_per_repo"].(float64); ok {
		maxPRs = int(m)
	} else if m, ok := runSettings["max_prs_per_repo"].(int); ok {
		maxPRs = m
	}

	defaults := config.Defaults

	for _, repoCfg := range config.Repos {
		name, _ := repoCfg["name"].(string)
		if opts.RepoFilter != "" && name != opts.RepoFilter {
			continue
		}

		// Merge default configurations
		mergedCfg := make(map[string]any)
		for k, v := range defaults {
			mergedCfg[k] = v
		}
		for k, v := range repoCfg {
			mergedCfg[k] = v
		}

		owner, _ := mergedCfg["owner"].(string)
		localPath, _ := mergedCfg["local_path"].(string)
		defaultBranch, _ := mergedCfg["default_branch"].(string)
		if defaultBranch == "" {
			defaultBranch = "main"
		}

		giteaAttempts := 1
		giteaDelay := 0.0
		if giteaCfg, ok := settings["gitea"].(map[string]any); ok {
			if a, ok := giteaCfg["max_attempts"].(float64); ok {
				giteaAttempts = int(a)
			}
			if d, ok := giteaCfg["retry_delay_seconds"].(float64); ok {
				giteaDelay = d
			}
		}

		giteaClient := NewGiteaReviewer(giteaHost, reviewerUser, token, giteaAttempts, giteaDelay)
		prs, err := giteaClient.ListOpenPRs(owner, name, maxPRs)
		if err != nil {
			log.Printf("[prmon] Failed to list open PRs for %s/%s: %v\n", owner, name, err)
			continue
		}

		log.Printf("[prmon] Scanning %s/%s, open PRs count: %d\n", owner, name, len(prs))

		for _, rawPR := range prs {
			prNumber := toInt(rawPR["number"])
			if opts.PRFilter != "" && prNumber != prFilterNum {
				continue
			}

			prInfo := mapToPRInfo(rawPR)

			autoMerge := true
			if val, ok := mergedCfg["auto_merge"].(bool); ok {
				autoMerge = val
			}
			autoAddress := true
			if val, ok := mergedCfg["auto_address_feedback"].(bool); ok {
				autoAddress = val
			}

			classification := Classify(
				giteaClient,
				owner,
				name,
				prInfo,
				reviewerUser,
				autoMerge,
				autoAddress,
			)

			log.Printf("[prmon] PR #%d classified: action=%s, reason=%s\n", prNumber, classification.Action, classification.Reason)

			// actionErr is declared fresh for each PR iteration so a
			// failure on one PR (e.g. ActionReview) can never leak into
			// the error check for a later PR whose action (e.g.
			// ActionSkip) never assigns an error of its own.
			outcome := ""
			var actionErr error
			switch classification.Action {
			case ActionReview:
				outcome, actionErr = executeReviewFn(owner, name, rawPR, giteaClient, settings, agentBody, opts.DryRun)
			case ActionAddressFeedback:
				outcome, actionErr = executeAddressFeedbackFn(owner, name, rawPR, mergedCfg, giteaClient, settings, agentBody, opts.DryRun)
			case ActionMerge:
				mergeStrat, _ := mergedCfg["merge_strategy"].(string)
				if mergeStrat == "" {
					mergeStrat = "squash"
				}
				outcome, actionErr = executeMergeFn(owner, name, rawPR, giteaClient, settings, agentBody, mergeStrat, opts.DryRun)
			case ActionSkip:
				outcome = fmt.Sprintf("skipped (%s)", classification.Reason)
			default:
				outcome = fmt.Sprintf("unknown_action:%s", classification.Action)
			}

			if actionErr != nil {
				log.Printf("[prmon] Action %s failed for PR #%d: %v\n", classification.Action, prNumber, actionErr)
				continue
			}

			log.Printf("[prmon] PR #%d outcome: %s\n", prNumber, outcome)
		}

		// Scout orphan branches if not filtering to a specific PR
		if opts.PRFilter == "" {
			scoutOutcome, err := ExecuteScoutOrphanBranches(owner, name, mergedCfg, prs, giteaClient, settings, evaluatorBody, opts.DryRun)
			if err != nil {
				log.Printf("[prmon] Scout failed for %s/%s: %v\n", owner, name, err)
			} else {
				log.Printf("[prmon] Scout outcome for %s/%s: %s\n", owner, name, scoutOutcome)
			}
		}

		// Prune local branches if not filtering to a specific PR and not dry-run
		if !opts.DryRun && opts.PRFilter == "" {
			deleted, err := PruneLocalBranches(localPath, defaultBranch)
			if err != nil {
				log.Printf("[prmon] Pruning branches failed for %s/%s: %v\n", owner, name, err)
			} else if len(deleted) > 0 {
				log.Printf("[prmon] Pruned %d local branches for %s/%s: %s\n", len(deleted), owner, name, strings.Join(deleted, ", "))
			}
		}
	}

	return nil
}

type ReposConfig struct {
	Defaults map[string]any   `json:"defaults"`
	Repos    []map[string]any `json:"repos"`
}
