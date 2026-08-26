package exec

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveAgentBody returns (body_text, model) for agentID.
//
// Prefers the rendered target body (targets/claude/agents/<id>.md) and falls
// back to the catalog master body (catalog/agents/<id>.md).
//
// The model is extracted from a leading YAML frontmatter block (model: <value>).
// If no model is declared, defaultModel is returned.
//
// Mirrors asi_runtime.agent_body.resolve.
func ResolveAgentBody(agentID, bodyDir, targetDir, defaultModel string) (string, string, error) {
	candidates := []string{
		filepath.Join(targetDir, agentID+".md"),
		filepath.Join(bodyDir, agentID+".md"),
	}

	var bodyPath string
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			bodyPath = c
			break
		}
	}

	if bodyPath == "" {
		searched := strings.Join(candidates, ", ")
		return "", "", fmt.Errorf("agent body not found for %q (looked in: %s)", agentID, searched)
	}

	body, err := os.ReadFile(bodyPath)
	if err != nil {
		return "", "", fmt.Errorf("agent body read %s: %w", bodyPath, err)
	}

	model := stripFrontmatterModel(string(body))
	if model == "" {
		model = defaultModel
	}

	return string(body), model, nil
}

// stripFrontmatterModel returns the model value from a leading YAML frontmatter
// block, or an empty string if none is found.
func stripFrontmatterModel(text string) string {
	if !strings.HasPrefix(text, "---") {
		return ""
	}
	end := strings.Index(text[3:], "\n---")
	if end == -1 {
		return ""
	}
	block := text[3 : 3+end]
	for _, raw := range strings.Split(block, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "model:") {
			value := strings.TrimSpace(strings.TrimPrefix(line, "model:"))
			// Strip surrounding quotes.
			value = strings.Trim(value, "\"'")
			if value != "" {
				return value
			}
		}
	}
	return ""
}
