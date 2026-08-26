package tui

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/corypolicht/asi/internal/catalog"
	"github.com/corypolicht/asi/internal/schedule"
	"github.com/corypolicht/asi/internal/track"
)

// Option represents a choice in select prompts.
type Option struct {
	Value       string
	Description string
}

// TruncatePath trims a path to fit in the table display.
func TruncatePath(path string, maxLen int) string {
	if len(path) <= maxLen {
		return path
	}
	return "..." + path[len(path)-(maxLen-3):]
}

// RenderInstallSummary renders the deferred install summary panel + table using tabwriter.
func RenderInstallSummary(
	installedAssets []track.Asset,
	scope string,
	source string,
	targets []string,
	dryRun bool,
	durationSeconds float64,
	warnings []string,
) bool {
	bold := "\033[1m"
	cyan := "\033[36m"
	yellow := "\033[33m"
	reset := "\033[0m"

	headerTitle := "Install Complete"
	if dryRun {
		headerTitle = "Dry Run"
	}

	fmt.Println()
	fmt.Printf("%s┌────────────────────────────────────────────────────────┐%s\n", cyan, reset)
	fmt.Printf("%s│ %-54s │%s\n", cyan+bold, headerTitle, reset+cyan)
	fmt.Printf("%s├────────────────────────────────────────────────────────┤%s\n", cyan, reset)

	targetsDisplay := "(none)"
	if len(targets) > 0 {
		targetsDisplay = strings.Join(targets, ", ")
	}

	fmt.Printf("%s│ %s%-12s%s %-41s %s│%s\n", cyan, bold, "Scope", reset, scope, cyan, reset)
	fmt.Printf("%s│ %s%-12s%s %-41s %s│%s\n", cyan, bold, "Source", reset, source, cyan, reset)
	fmt.Printf("%s│ %s%-12s%s %-41s %s│%s\n", cyan, bold, "Targets", reset, targetsDisplay, cyan, reset)
	fmt.Printf("%s│ %s%-12s%s %-41.2fs %s│%s\n", cyan, bold, "Duration", reset, durationSeconds, cyan, reset)
	fmt.Printf("%s└────────────────────────────────────────────────────────┘%s\n", cyan, reset)
	fmt.Println()

	if len(installedAssets) > 0 {
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, bold+"Type\tID\tTarget\tPath"+reset)
		for _, asset := range installedAssets {
			assetID := asset.ID
			if asset.Type == "command" || asset.Type == "slash-command" {
				assetID = "/" + asset.ID
			}
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", asset.Type, assetID, asset.Target, TruncatePath(asset.Path, 45))
		}
		_ = w.Flush()
	} else {
		fmt.Println("(no assets installed)")
	}

	// Calculate counts
	nAgents := 0
	nSkills := 0
	for _, asset := range installedAssets {
		if strings.ToLower(asset.Type) == "agent" {
			nAgents++
		} else if strings.ToLower(asset.Type) == "skill" {
			nSkills++
		}
	}

	fmt.Println()
	fmt.Printf("%d agents, %d skills, %d warnings\n", nAgents, nSkills, len(warnings))

	if len(warnings) > 0 {
		fmt.Println()
		fmt.Printf("%s┌── Warnings ────────────────────────────────────────────┐%s\n", yellow, reset)
		for _, w := range warnings {
			fmt.Printf("%s│ %s%s %-52s %s│%s\n", yellow, reset+yellow, "⚠", w, yellow, reset)
		}
		fmt.Printf("%s└────────────────────────────────────────────────────────┘%s\n", yellow, reset)
	}

	return true
}

// RenderStatusReport renders a status report using tabwriter.
func RenderStatusReport(report track.StatusReport) bool {
	bold := "\033[1m"
	cyan := "\033[36m"
	green := "\033[32m"
	red := "\033[31m"
	yellow := "\033[33m"
	reset := "\033[0m"

	scopes := report.Scopes
	scopeNames := make([]string, 0, len(scopes))
	for name := range scopes {
		scopeNames = append(scopeNames, name)
	}
	sort.Strings(scopeNames)

	totalFiles := 0

	for _, scopeName := range scopeNames {
		entry := scopes[scopeName]
		fmt.Printf("%sScope: %s%s\n", bold+cyan, scopeName, reset)

		if !entry.ManifestFound {
			fmt.Printf("  not installed (%s)\n\n", entry.ManifestPath)
			continue
		}

		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(w, bold+"Target\tFiles\tStatus"+reset)

		targetNames := make([]string, 0, len(entry.Targets))
		for tName := range entry.Targets {
			targetNames = append(targetNames, tName)
		}
		sort.Strings(targetNames)

		for _, tName := range targetNames {
			_, _ = fmt.Fprintf(w, "%s\t%d\t%sok%s\n", tName, entry.Targets[tName], green, reset)
		}

		for _, missingPath := range entry.Missing {
			_, _ = fmt.Fprintf(w, "-\t-\t%s✗ %s%s\n", red, missingPath, reset)
		}

		for _, orphanPath := range entry.Orphan {
			_, _ = fmt.Fprintf(w, "-\t-\t%sorphan %s%s\n", yellow, orphanPath, reset)
		}

		if len(entry.Targets) == 0 && len(entry.Missing) == 0 && len(entry.Orphan) == 0 {
			_, _ = fmt.Fprintf(w, "-\t0\tempty\n")
		}

		_ = w.Flush()

		installedAt := entry.InstalledAt
		if installedAt == "" {
			installedAt = "-"
		}
		source := entry.Source
		if source == "" {
			source = "-"
		}

		totalFiles += entry.FileCount

		fmt.Printf("  installed_at=%s  source=%s  files=%d\n", installedAt, source, entry.FileCount)
		if len(entry.Orphan) > 0 {
			fmt.Printf("  %s%d orphan file(s) not in manifest; run with --prune to remove them%s\n", yellow, len(entry.Orphan), reset)
		}
		fmt.Println()
	}

	fmt.Printf("%sTotal files across scopes:%s %d\n", bold, reset, totalFiles)
	return true
}

// RenderCatalogListing renders the catalog categories, agents, and skills.
func RenderCatalogListing(listing catalog.Listing) bool {
	fmt.Print(catalog.RenderListingPlain(listing))
	return true
}

// RenderScheduleTable formats a list of schedules from the catalog.
func RenderScheduleTable(schedules []schedule.CatalogSchedule) bool {
	if len(schedules) == 0 {
		return false
	}

	fmt.Printf("\nSchedules (%d)\n", len(schedules))
	for _, s := range schedules {
		kind, _ := s.Schedule["kind"].(string)
		display := ""
		switch kind {
		case "interval":
			val := s.Schedule["interval_minutes"]
			display = fmt.Sprintf("every %vm", val)
		case "weekly":
			at := s.Schedule["at"]
			var days []string
			if ds, ok := s.Schedule["days"].([]any); ok {
				for _, d := range ds {
					if dstr, ok := d.(string); ok {
						days = append(days, dstr)
					}
				}
			}
			display = fmt.Sprintf("weekly %v %s", at, strings.Join(days, ","))
		default:
			at := s.Schedule["at"]
			display = fmt.Sprintf("daily %v", at)
		}
		fmt.Printf("  %-32s agent=%-18s %s\n", s.ID, s.Agent, strings.TrimSpace(display))
	}
	return true
}

// RenderInstalledSchedules renders schedule tasks registered under active scopes.
func RenderInstalledSchedules(schedules []track.Asset, scope string) bool {
	if len(schedules) == 0 {
		return false
	}

	fmt.Printf("\nInstalled Schedules (%d) [%s]\n", len(schedules), scope)
	for _, entry := range schedules {
		claim := entry.Claim
		if claim == nil {
			claim = make(map[string]any)
		}
		taskName, _ := claim["task_name"].(string)
		if taskName == "" {
			taskName, _ = entry.Claim["task_name"].(string)
		}
		status := checkTaskStatus(taskName)
		fmt.Printf("  %-32s %s\n", entry.ID, status)
	}
	return true
}

// checkTaskStatus invokes Get-ScheduledTask on Windows.
func checkTaskStatus(taskName string) string {
	if runtime.GOOS != "windows" {
		return "n/a"
	}
	if taskName == "" {
		return "missing"
	}
	mockVal := os.Getenv("ASI_MOCK_SCHEDULER_CHECK")
	if mockVal == "1" {
		return "registered"
	}
	if mockVal == "0" {
		return "missing"
	}
	// Run Get-ScheduledTask
	cmd := exec.Command("powershell", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command",
		fmt.Sprintf("Get-ScheduledTask -TaskName '%s' -ErrorAction SilentlyContinue", taskName))
	out, err := cmd.Output()
	if err == nil && len(strings.TrimSpace(string(out))) > 0 {
		return "registered"
	}
	return "missing"
}

// PromptSelectOne prints a single-select menu and prompts user to pick an option by number/key
func PromptSelectOne(label string, options []Option, defaultValue string) string {
	fmt.Printf("\nChoose %s:\n", label)
	for i, opt := range options {
		desc := ""
		if opt.Description != "" {
			desc = " — " + opt.Description
		}
		star := " "
		if opt.Value == defaultValue {
			star = "*"
		}
		fmt.Printf("  [%d] %s%s%s\n", i+1, star, opt.Value, desc)
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Printf("Enter selection (default '%s'): ", defaultValue)
		input, err := reader.ReadString('\n')
		if err != nil {
			return defaultValue
		}
		input = strings.ReplaceAll(input, "\ufeff", "")
		input = strings.TrimSpace(input)
		if input == "" {
			return defaultValue
		}

		// Try parsing index
		var idx int
		if _, err := fmt.Sscanf(input, "%d", &idx); err == nil {
			if idx >= 1 && idx <= len(options) {
				return options[idx-1].Value
			}
		}

		// Try matching by value
		inputLower := strings.ToLower(input)
		for _, opt := range options {
			if strings.ToLower(opt.Value) == inputLower {
				return opt.Value
			}
		}

		fmt.Println("Invalid selection. Please choose a number or name.")
	}
}

// PromptSelectMany prints a multi-select menu and prompts user to pick one or more options
func PromptSelectMany(label string, options []Option, defaultValues []string) []string {
	fmt.Printf("\nChoose %s (space-separated numbers or names):\n", label)
	for i, opt := range options {
		desc := ""
		if opt.Description != "" {
			desc = " — " + opt.Description
		}
		isDefault := false
		for _, d := range defaultValues {
			if d == opt.Value {
				isDefault = true
				break
			}
		}
		star := " "
		if isDefault {
			star = "*"
		}
		fmt.Printf("  [%d] %s%s%s\n", i+1, star, opt.Value, desc)
	}

	reader := bufio.NewReader(os.Stdin)
	for {
		fmt.Printf("Enter selections (default '%s'): ", strings.Join(defaultValues, ","))
		input, err := reader.ReadString('\n')
		if err != nil {
			return defaultValues
		}
		input = strings.ReplaceAll(input, "\ufeff", "")
		input = strings.TrimSpace(input)
		if input == "" {
			return defaultValues
		}

		tokens := strings.Fields(strings.ReplaceAll(input, ",", " "))
		var selected []string
		valid := true

		for _, tok := range tokens {
			var idx int
			if _, err := fmt.Sscanf(tok, "%d", &idx); err == nil {
				if idx >= 1 && idx <= len(options) {
					selected = append(selected, options[idx-1].Value)
				} else {
					fmt.Printf("Invalid option number: %d\n", idx)
					valid = false
					break
				}
			} else {
				// Match by value
				tokLower := strings.ToLower(tok)
				found := false
				for _, opt := range options {
					if strings.ToLower(opt.Value) == tokLower {
						selected = append(selected, opt.Value)
						found = true
						break
					}
				}
				if !found {
					fmt.Printf("Unknown option name: %s\n", tok)
					valid = false
					break
				}
			}
		}

		if !valid {
			continue
		}

		// Deduplicate keeping order
		seen := make(map[string]bool)
		var unique []string
		for _, s := range selected {
			if !seen[s] {
				seen[s] = true
				unique = append(unique, s)
			}
		}
		if len(unique) == 0 {
			return defaultValues
		}
		return unique
	}
}
