package exec

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// plannerInstructionsPath is the relative path (from catalog root) to the
// planner system prompt.
const plannerInstructionsPath = "schedules/planner-instructions.md"

// loadPlannerInstructions reads the planner system prompt from the catalog.
// Falls back to an embedded default if the file is missing.
func loadPlannerInstructions(catalogRoot string) string {
	path := filepath.Join(catalogRoot, plannerInstructionsPath)
	data, err := os.ReadFile(path)
	if err == nil {
		return string(data)
	}
	// Embedded fallback — keeps the code working when catalog is absent
	// (e.g. during tests or when the binary runs from a different tree).
	return "You are a scheduling planner. Given a user's natural-language request " +
		"for a recurring task, produce a JSON object describing (a) WHEN it should " +
		"run and (b) the exact prompt the recurring agent should receive each time " +
		"it fires.\n\nUser request:\n"
}

// PlannerRunner abstracts the claude -p invocation for the planner so tests
// can inject a fake that returns canned JSON.
type PlannerRunner interface {
	// Run invokes claude -p with the planner prompt and returns the raw output.
	Run(request string) (string, error)
}

// defaultPlannerRunner is the real implementation that calls claude -p.
type defaultPlannerRunner struct {
	ClaudeBin   string
	ExtraArgs   []string
	CatalogRoot string
}

func (r defaultPlannerRunner) Run(request string) (string, error) {
	cmd := []string{r.ClaudeBin}
	cmd = append(cmd, r.ExtraArgs...)
	cmd = append(cmd, "-p")
	prompt := loadPlannerInstructions(r.CatalogRoot) + request

	ctx, cancel := context.WithTimeout(context.Background(), 900*time.Second)
	defer cancel()

	execCmd := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	execCmd.Stdin = strings.NewReader(prompt)
	var stdoutBuf bytes.Buffer
	execCmd.Stdout = &stdoutBuf
	execCmd.Stderr = io.Discard

	err := execCmd.Run()
	if err != nil {
		return "", fmt.Errorf("planner claude invoke failed: %w", err)
	}
	return stdoutBuf.String(), nil
}

// Plan invokes the planner agent and returns the parsed definition dict.
//
// Mirrors asi_runtime.planner.plan:
//
//  1. Build claude command with --model flag.
//  2. Invoke claude -p with catalog-sourced system prompt + request.
//  3. Extract JSON from output.
//  4. Return parsed map.
//
// catalogRoot is the path to the catalog directory (e.g. .../bears-eat-beets/catalog).
// It is used to load the planner system prompt from catalog/schedules/planner-instructions.md.
// runner may be nil to use the default (real) runner.
// model may be empty to use the caller's default Claude model.
func Plan(request string, catalogRoot string, runner PlannerRunner) (map[string]any, error) {
	if runner == nil {
		runner = defaultPlannerRunner{
			ClaudeBin:   "claude",
			ExtraArgs:   []string{},
			CatalogRoot: catalogRoot,
		}
	}

	output, err := runner.Run(request)
	if err != nil {
		return nil, err
	}

	parsed, err := extractJSON(output)
	if err != nil {
		return nil, fmt.Errorf("planner: failed to extract JSON from output: %w", err)
	}
	return parsed, nil
}

// extractJSON pulls the first JSON object out of model output (tolerates fences/prose).
func extractJSON(text string) (map[string]any, error) {
	// (?s) so `.` spans newlines — planner JSON is always multi-line.
	fenced := regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")
	matches := fenced.FindStringSubmatch(text)
	var candidate string
	if len(matches) >= 2 {
		candidate = matches[1]
	} else {
		startIdx := strings.Index(text, "{")
		endIdx := strings.LastIndex(text, "}")
		if startIdx == -1 || endIdx == -1 || endIdx <= startIdx {
			return nil, fmt.Errorf("planner returned no JSON object")
		}
		candidate = text[startIdx : endIdx+1]
	}

	var result map[string]any
	if err := json.Unmarshal([]byte(candidate), &result); err != nil {
		return nil, fmt.Errorf("planner: failed to parse JSON: %w", err)
	}
	return result, nil
}
