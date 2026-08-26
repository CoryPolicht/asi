package prmon

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	giteaprreview "github.com/corypolicht/asi/internal/skillrun/gitea-pr-review-collaboration"
)

// Helper to convert any to int safely (handles float64 from JSON parsing)
func toInt(v any) int {
	switch val := v.(type) {
	case float64:
		return int(val)
	case int:
		return val
	default:
		return 0
	}
}

func stripVerdictLine(output string) string {
	lines := strings.Split(output, "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > 0 {
		lastLine := strings.TrimSpace(lines[len(lines)-1])
		if strings.HasPrefix(strings.ToLower(lastLine), "verdict:") {
			lines = lines[:len(lines)-1]
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

// ExecuteReview implements review.py. The PR bundle and the posted comment now run in-process via
// the native gitea-pr-review-collaboration skill + giteaclient, so no Python/subprocess is invoked.
func ExecuteReview(owner, repo string, pr map[string]any, gitea *GiteaReviewer, settings map[string]any, agentBody string, dryRun bool) (string, error) {
	number := toInt(pr["number"])
	if dryRun {
		return "review (dry-run, skipped)", nil
	}

	bundle, err := giteaprreview.BundlePR(gitea.Client, owner, repo, number)
	if err != nil {
		return "", err
	}

	claudeCfg, _ := settings["claude"].(map[string]any)
	if claudeCfg == nil {
		return "", fmt.Errorf("missing claude config in settings")
	}

	claudeBin, _ := claudeCfg["bin"].(string)
	var extraArgs []string
	if args, ok := claudeCfg["extra_args"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	} else if args, ok := claudeCfg["extra_args_base"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	}

	timeoutSec := 300
	if t, ok := claudeCfg["timeout_seconds"].(float64); ok {
		timeoutSec = int(t)
	} else if t, ok := claudeCfg["timeout_seconds"].(int); ok {
		timeoutSec = t
	}

	maxAttempts := 1
	if m, ok := claudeCfg["max_attempts"].(float64); ok {
		maxAttempts = int(m)
	} else if m, ok := claudeCfg["max_attempts"].(int); ok {
		maxAttempts = m
	}

	retryDelaySec := 0.0
	if r, ok := claudeCfg["retry_delay_seconds"].(float64); ok {
		retryDelaySec = r
	} else if r, ok := claudeCfg["retry_delay_seconds"].(int); ok {
		retryDelaySec = float64(r)
	}

	runner := NewClaudeRunner(claudeBin, extraArgs, timeoutSec, maxAttempts, retryDelaySec, nil)
	output, err := runner.Run(agentBody, "review", bundle, "")
	if err != nil {
		return "", err
	}

	verdict, _ := ParseVerdict(output)
	body := stripVerdictLine(output)
	if strings.TrimSpace(body) == "" {
		return "", fmt.Errorf("agent returned empty review body")
	}

	if _, err = gitea.PostIssueComment(owner, repo, number, body); err != nil {
		return "", err
	}

	return fmt.Sprintf("reviewed (verdict=%s)", verdict), nil
}

func git(cwd string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = cwd
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		return "", fmt.Errorf("git %s failed: %w (stderr: %s)", strings.Join(args, " "), err, stderr.String())
	}
	return stdout.String(), nil
}

// ExecuteAddressFeedback implements address_feedback.py
func ExecuteAddressFeedback(owner, repo string, pr map[string]any, repoCfg map[string]any, gitea *GiteaReviewer, settings map[string]any, agentBody string, dryRun bool) (string, error) {
	number := toInt(pr["number"])
	head, _ := pr["head"].(map[string]any)
	if head == nil {
		return "", fmt.Errorf("PR missing head section")
	}
	branch, _ := head["ref"].(string)
	localPath, _ := repoCfg["local_path"].(string)
	defaultBranch, ok := repoCfg["default_branch"].(string)
	if !ok || defaultBranch == "" {
		defaultBranch = "main"
	}

	if _, err := os.Stat(localPath); os.IsNotExist(err) {
		return "", fmt.Errorf("local clone missing: %s", localPath)
	}

	if dryRun {
		return "address_feedback (dry-run, skipped)", nil
	}

	// Check if workspace is clean
	status, err := git(localPath, "status", "--porcelain")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(status) != "" {
		return "skipped (dirty workspace)", nil
	}

	// Register the restore-to-defaultBranch defer here so it fires on every
	// return path (including early returns from checkout/pull failures).
	defer func() {
		_, _ = git(localPath, "checkout", defaultBranch)
	}()

	// fetch is best-effort; only checkout/pull are hard failures.
	_, _ = git(localPath, "fetch", "origin", "--prune")

	if _, err := git(localPath, "checkout", branch); err != nil {
		return "", fmt.Errorf("git checkout %s: %w", branch, err)
	}
	if _, err := git(localPath, "pull", "--ff-only", "origin", branch); err != nil {
		return "", fmt.Errorf("git pull --ff-only origin %s: %w", branch, err)
	}

	bundle, err := giteaprreview.BundlePR(gitea.Client, owner, repo, number)
	if err != nil {
		return "", err
	}

	claudeCfg, _ := settings["claude"].(map[string]any)
	if claudeCfg == nil {
		return "", fmt.Errorf("missing claude config in settings")
	}

	claudeBin, _ := claudeCfg["bin"].(string)
	var extraArgs []string
	if args, ok := claudeCfg["extra_args"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	} else if args, ok := claudeCfg["extra_args_base"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	}

	timeoutSec := 300
	if t, ok := claudeCfg["timeout_seconds"].(float64); ok {
		timeoutSec = int(t)
	} else if t, ok := claudeCfg["timeout_seconds"].(int); ok {
		timeoutSec = t
	}

	maxAttempts := 1
	if m, ok := claudeCfg["max_attempts"].(float64); ok {
		maxAttempts = int(m)
	} else if m, ok := claudeCfg["max_attempts"].(int); ok {
		maxAttempts = m
	}

	retryDelaySec := 0.0
	if r, ok := claudeCfg["retry_delay_seconds"].(float64); ok {
		retryDelaySec = r
	} else if r, ok := claudeCfg["retry_delay_seconds"].(int); ok {
		retryDelaySec = float64(r)
	}

	runner := newClaudeRunner(claudeBin, extraArgs, timeoutSec, maxAttempts, retryDelaySec, nil)
	output, err := runner.Run(agentBody, "address-feedback", bundle, localPath)
	if err != nil {
		return "", err
	}

	verdict, kvs := ParseVerdict(output)
	log.Printf("[prmon] address_verdict: verdict=%s kvs=%v\n", verdict, kvs)
	if verdict != "changes_applied" && verdict != "changes_partial" {
		return fmt.Sprintf("aborted (verdict=%s)", verdict), nil
	}

	_, err = git(localPath, "push", "origin", branch)
	if err != nil {
		// Capture the unpushed commit for the error message.
		shaOut, shaErr := git(localPath, "rev-parse", "HEAD")
		sha := ""
		if shaErr == nil {
			sha = strings.TrimSpace(shaOut)
			if len(sha) > 8 {
				sha = sha[:8]
			}
		}
		return "", fmt.Errorf("push to origin %s failed (unpushed commit: %s): %w", branch, sha, err)
	}

	headSHA, err := git(localPath, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	headSHA = strings.TrimSpace(headSHA)
	if len(headSHA) > 8 {
		headSHA = headSHA[:8]
	}

	commentBody := stripVerdictLine(output) + fmt.Sprintf("\n\n*Changes applied at `%s` by pr-monitor.*\n", headSHA)
	if _, err = gitea.PostIssueComment(owner, repo, number, commentBody); err != nil {
		return "", err
	}

	return fmt.Sprintf("changes_applied sha=%s", headSHA), nil
}

// ExecuteMerge implements merge_and_cleanup.py
func ExecuteMerge(owner, repo string, pr map[string]any, gitea *GiteaReviewer, settings map[string]any, agentBody string, mergeStrategy string, dryRun bool) (string, error) {
	number := toInt(pr["number"])
	head, _ := pr["head"].(map[string]any)
	if head == nil {
		return "", fmt.Errorf("PR missing head section")
	}
	headSHA, _ := head["sha"].(string)

	fresh, err := gitea.GetPR(owner, repo, number)
	if err != nil {
		return "", err
	}
	status, err := gitea.GetBranchCommitStatuses(owner, repo, headSHA)
	if err != nil {
		return "", err
	}

	statusesList, _ := status["statuses"].([]any)
	var ciStatuses []map[string]any
	for _, item := range statusesList {
		if s, ok := item.(map[string]any); ok {
			ciStatuses = append(ciStatuses, map[string]any{
				"context": s["context"],
				"state":   s["status"],
			})
		}
	}

	baseRef := ""
	if base, ok := fresh["base"].(map[string]any); ok {
		baseRef, _ = base["ref"].(string)
	}

	stateMap := map[string]any{
		"mergeable":           fresh["mergeable"],
		"mergeable_state":     fresh["mergeable_state"],
		"has_merge_conflicts": fresh["has_merge_conflicts"],
		"ci_state":            status["state"],
		"ci_statuses":         ciStatuses,
		"head_sha":            headSHA,
		"base_branch":         baseRef,
	}
	stateJSONBytes, _ := json.MarshalIndent(stateMap, "", "  ")
	stateJSON := string(stateJSONBytes)

	if dryRun {
		return "merge (dry-run, skipped)", nil
	}

	claudeCfg, _ := settings["claude"].(map[string]any)
	if claudeCfg == nil {
		return "", fmt.Errorf("missing claude config in settings")
	}

	claudeBin, _ := claudeCfg["bin"].(string)
	var extraArgs []string
	if args, ok := claudeCfg["extra_args"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	} else if args, ok := claudeCfg["extra_args_base"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	}

	timeoutSec := 300
	if t, ok := claudeCfg["timeout_seconds"].(float64); ok {
		timeoutSec = int(t)
	} else if t, ok := claudeCfg["timeout_seconds"].(int); ok {
		timeoutSec = t
	}

	maxAttempts := 1
	if m, ok := claudeCfg["max_attempts"].(float64); ok {
		maxAttempts = int(m)
	} else if m, ok := claudeCfg["max_attempts"].(int); ok {
		maxAttempts = m
	}

	retryDelaySec := 0.0
	if r, ok := claudeCfg["retry_delay_seconds"].(float64); ok {
		retryDelaySec = r
	} else if r, ok := claudeCfg["retry_delay_seconds"].(int); ok {
		retryDelaySec = float64(r)
	}

	runner := NewClaudeRunner(claudeBin, extraArgs, timeoutSec, maxAttempts, retryDelaySec, nil)
	output, err := runner.Run(agentBody, "merge-readiness", stateJSON, "")
	if err != nil {
		return "", err
	}

	verdict, _ := ParseVerdict(output)
	if verdict != "ready_to_merge" {
		return fmt.Sprintf("hold (verdict=%s)", verdict), nil
	}

	if fresh["mergeable"] == false {
		return "hold (gitea reports not mergeable)", nil
	}

	_, err = gitea.MergePR(owner, repo, number, mergeStrategy)
	if err != nil {
		return "", err
	}

	return "merged", nil
}

// PruneLocalBranches implements prune_local_branches in merge_and_cleanup.py
func PruneLocalBranches(localPath string, defaultBranch string) ([]string, error) {
	if _, err := os.Stat(filepath.Join(localPath, ".git")); os.IsNotExist(err) {
		return nil, nil
	}

	_, _ = git(localPath, "fetch", "origin", "--prune")
	listing, err := git(localPath, "branch", "--merged", defaultBranch)
	if err != nil {
		return nil, err
	}

	var deleted []string
	lines := strings.Split(listing, "\n")
	for _, raw := range lines {
		name := strings.TrimSpace(raw)
		if strings.HasPrefix(name, "*") {
			continue // Don't delete active branch
		}
		name = strings.TrimSpace(strings.TrimPrefix(name, "*"))
		if name == "" || name == defaultBranch {
			continue
		}

		_, err = git(localPath, "branch", "-d", name)
		if err == nil {
			deleted = append(deleted, name)
		}
	}
	return deleted, nil
}

// ExecuteScoutOrphanBranches implements scout_orphan_branches.py
func ExecuteScoutOrphanBranches(
	owner, repo string,
	repoCfg map[string]any,
	openPRs []map[string]any,
	gitea *GiteaReviewer,
	settings map[string]any,
	evaluatorBody string,
	dryRun bool,
) (string, error) {
	defaultBranch, _ := repoCfg["default_branch"].(string)
	runCfg, _ := settings["run"].(map[string]any)
	if runCfg == nil {
		return "", fmt.Errorf("missing run config in settings")
	}

	branchesWithPRs := make(map[string]bool)
	for _, pr := range openPRs {
		if head, ok := pr["head"].(map[string]any); ok {
			if ref, ok := head["ref"].(string); ok {
				branchesWithPRs[ref] = true
			}
		}
	}

	allBranches, err := gitea.ListBranches(owner, repo)
	if err != nil {
		return "", err
	}

	var orphans []map[string]any
	for _, branch := range allBranches {
		name, _ := branch["name"].(string)
		if name == defaultBranch || branchesWithPRs[name] {
			continue
		}
		orphans = append(orphans, branch)
	}

	if len(orphans) == 0 {
		return "no orphans", nil
	}

	detailed, err := gatherBranchDetails(gitea, owner, repo, defaultBranch, orphans, runCfg)
	if err != nil {
		return "", err
	}
	if len(detailed) == 0 {
		return "no orphans after filtering", nil
	}

	if dryRun {
		return fmt.Sprintf("would_evaluate (%d orphan branches)", len(detailed)), nil
	}

	projectContext := loadProjectContext(repoCfg, toInt(runCfg["project_file_max_chars"]))
	payload := buildScoutPayload(owner, repo, defaultBranch, projectContext, detailed)

	claudeCfg, _ := settings["claude"].(map[string]any)
	if claudeCfg == nil {
		return "", fmt.Errorf("missing claude config in settings")
	}

	claudeBin, _ := claudeCfg["bin"].(string)
	var extraArgs []string
	if args, ok := claudeCfg["extra_args"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	} else if args, ok := claudeCfg["extra_args_base"].([]any); ok {
		for _, arg := range args {
			if s, ok := arg.(string); ok {
				extraArgs = append(extraArgs, s)
			}
		}
	}

	timeoutSec := 300
	if t, ok := claudeCfg["timeout_seconds"].(float64); ok {
		timeoutSec = int(t)
	} else if t, ok := claudeCfg["timeout_seconds"].(int); ok {
		timeoutSec = t
	}

	maxAttempts := 1
	if m, ok := claudeCfg["max_attempts"].(float64); ok {
		maxAttempts = int(m)
	} else if m, ok := claudeCfg["max_attempts"].(int); ok {
		maxAttempts = m
	}

	retryDelaySec := 0.0
	if r, ok := claudeCfg["retry_delay_seconds"].(float64); ok {
		retryDelaySec = r
	} else if r, ok := claudeCfg["retry_delay_seconds"].(int); ok {
		retryDelaySec = float64(r)
	}

	runner := NewClaudeRunner(claudeBin, extraArgs, timeoutSec, maxAttempts, retryDelaySec, nil)
	output, err := runner.Run(evaluatorBody, "evaluate-orphans", payload, "")
	if err != nil {
		return "", err
	}

	verdictLine, _ := ParseVerdict(output)
	evaluations := parseEvaluationsJSON(output)

	for _, ev := range evaluations {
		log.Printf("[scout] branch=%v verdict=%v confidence=%v rationale=%v\n", ev["branch"], ev["verdict"], ev["confidence"], ev["rationale"])
	}

	return fmt.Sprintf("evaluated %d orphan branches (header=%s)", len(evaluations), verdictLine), nil
}

func gatherBranchDetails(gitea *GiteaReviewer, owner, repo, defaultBranch string, orphans []map[string]any, runCfg map[string]any) ([]map[string]any, error) {
	maxPerRepo := toInt(runCfg["orphan_branch_max_per_repo"])
	diffLines := toInt(runCfg["orphan_branch_diff_sample_lines"])
	minAhead := toInt(runCfg["orphan_branch_min_commits_ahead"])
	maxAgeDays := toInt(runCfg["orphan_branch_max_age_days"])
	now := time.Now().UTC()

	var detailed []map[string]any
	for _, branch := range orphans {
		name, _ := branch["name"].(string)
		cmpData, err := gitea.Compare(owner, repo, defaultBranch, name)
		if err != nil {
			log.Printf("[prmon] compare %s/%s %s...%s: %v", owner, repo, defaultBranch, name, err)
			continue
		}

		commitsAhead := toInt(cmpData["total_commits"])
		if commitsAhead == 0 {
			if commitsList, ok := cmpData["commits"].([]any); ok {
				commitsAhead = len(commitsList)
			}
		}
		if commitsAhead < minAhead {
			continue
		}

		commit, _ := branch["commit"].(map[string]any)
		lastCommitISO, _ := commit["timestamp"].(string)
		if lastCommitISO == "" {
			if author, ok := commit["author"].(map[string]any); ok {
				lastCommitISO, _ = author["date"].(string)
			}
		}

		var lastDt time.Time
		if lastCommitISO != "" {
			lastDt, _ = time.Parse(time.RFC3339, lastCommitISO)
		}
		if !lastDt.IsZero() && int(now.Sub(lastDt).Hours()/24) > maxAgeDays {
			continue
		}

		filesRaw, _ := cmpData["files"].([]any)
		var files []map[string]any
		for _, f := range filesRaw {
			if fm, ok := f.(map[string]any); ok {
				files = append(files, map[string]any{
					"path":      fm["filename"],
					"status":    fm["status"],
					"additions": fm["additions"],
					"deletions": fm["deletions"],
				})
			}
		}

		var diffParts []string
		remaining := diffLines
		for _, f := range filesRaw {
			fm, ok := f.(map[string]any)
			if !ok {
				continue
			}
			patch, _ := fm["patch"].(string)
			if strings.TrimSpace(patch) == "" {
				continue
			}
			header := fmt.Sprintf("--- a/%s\n+++ b/%s", fm["filename"], fm["filename"])
			block := header + "\n" + patch
			blockLines := strings.Split(block, "\n")
			if len(blockLines) > remaining {
				diffParts = append(diffParts, strings.Join(blockLines[:remaining], "\n"))
				diffParts = append(diffParts, fmt.Sprintf("... [diff truncated at %d total lines] ...", diffLines))
				break
			}
			diffParts = append(diffParts, block)
			remaining -= len(blockLines)
			if remaining <= 0 {
				break
			}
		}
		diffSample := strings.Join(diffParts, "\n")
		if len(diffParts) == 0 {
			diffSample = "(no per-file patch data returned by Gitea)"
		}

		subject := ""
		if message, ok := commit["message"].(string); ok {
			subject = strings.Split(message, "\n")[0]
		}
		authorName := ""
		if author, ok := commit["author"].(map[string]any); ok {
			authorName, _ = author["name"].(string)
		}

		lastCommitInfo := map[string]any{
			"sha":     commit["id"],
			"author":  authorName,
			"date":    lastCommitISO,
			"subject": subject,
		}

		detailed = append(detailed, map[string]any{
			"name":          name,
			"commits_ahead": commitsAhead,
			"last_commit":   lastCommitInfo,
			"files":         files,
			"diff_sample":   diffSample,
		})

		if len(detailed) >= maxPerRepo {
			break
		}
	}
	return detailed, nil
}

func loadProjectContext(repoCfg map[string]any, maxChars int) string {
	projectPath, _ := repoCfg["obsidian_project_path"].(string)
	obsidianRoot, _ := repoCfg["obsidian_root"].(string)
	if projectPath == "" || obsidianRoot == "" {
		return ""
	}

	root := filepath.Join(obsidianRoot, projectPath)
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return ""
	}

	projectNameMD := filepath.Base(root) + ".md"
	var candidatePaths []string
	candidates := []string{projectNameMD, "_pkf.md", "Index.md", "README.md"}
	for _, c := range candidates {
		p := filepath.Join(root, c)
		if _, err := os.Stat(p); err == nil {
			candidatePaths = append(candidatePaths, p)
		}
	}

	var pieces []string
	for _, p := range candidatePaths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		text := string(data)
		if len(text) > maxChars {
			text = text[:maxChars] + fmt.Sprintf("\n... [truncated at %d chars]\n", maxChars)
		}
		rel, _ := filepath.Rel(obsidianRoot, p)
		pieces = append(pieces, fmt.Sprintf("### %s\n\n%s\n", rel, text))
	}

	return strings.Join(pieces, "\n")
}

func buildScoutPayload(owner, repo, defaultBranch string, projectContext string, detailed []map[string]any) string {
	var lines []string
	lines = append(lines, "## Repository")
	lines = append(lines, fmt.Sprintf("- name: %s/%s", owner, repo))
	lines = append(lines, fmt.Sprintf("- default_branch: %s", defaultBranch))
	lines = append(lines, "")
	lines = append(lines, "## Project context")
	lines = append(lines, "")
	if projectContext != "" {
		lines = append(lines, projectContext)
	} else {
		lines = append(lines, "no project mapping configured")
	}
	lines = append(lines, "")
	lines = append(lines, "## Branches")
	lines = append(lines, "")
	for _, b := range detailed {
		lines = append(lines, fmt.Sprintf("### %s", b["name"]))
		lc, _ := b["last_commit"].(map[string]any)
		sha := ""
		if s, ok := lc["sha"].(string); ok && len(s) > 8 {
			sha = s[:8]
		} else if s, ok := lc["sha"].(string); ok {
			sha = s
		}
		lines = append(lines, fmt.Sprintf("- last_commit: %s by %v at %v", sha, lc["author"], lc["date"]))
		lines = append(lines, fmt.Sprintf("- last_commit_subject: %v", lc["subject"]))
		lines = append(lines, fmt.Sprintf("- commits_ahead: %v", b["commits_ahead"]))
		lines = append(lines, "- files_changed:")
		files, _ := b["files"].([]map[string]any)
		for _, f := range files {
			lines = append(lines, fmt.Sprintf("  - %v\t%v\t+%v/-%v", f["status"], f["path"], f["additions"], f["deletions"]))
		}
		lines = append(lines, "")
		lines = append(lines, "```diff")
		lines = append(lines, fmt.Sprintf("%v", b["diff_sample"]))
		lines = append(lines, "```")
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func parseEvaluationsJSON(output string) []map[string]any {
	re := regexp.MustCompile("(?s)```(?:json)?\\s*\\n(.*?)\\n```")
	matches := re.FindStringSubmatch(output)
	if len(matches) < 2 {
		return nil
	}
	var parsed map[string]any
	err := json.Unmarshal([]byte(matches[1]), &parsed)
	if err != nil {
		return nil
	}
	evals, _ := parsed["evaluations"].([]any)
	var list []map[string]any
	for _, ev := range evals {
		if m, ok := ev.(map[string]any); ok {
			list = append(list, m)
		}
	}
	return list
}
