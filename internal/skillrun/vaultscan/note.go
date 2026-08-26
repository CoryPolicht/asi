package vaultscan

import (
	"os"
	"strings"

	"github.com/corypolicht/asi/internal/skillrun/product-owner/state"
)

// Note is one parsed markdown file.
type Note struct {
	FM           map[string]any // nil when frontmatter absent or unterminated
	Body         string         // trimmed body after closing delimiter; full trimmed text when absent/unterminated
	Unterminated bool           // opening --- found, no closing delimiter
}

// ParseNoteText parses a markdown document's frontmatter and body with the compat layer
// that drops comment lines from the frontmatter block before delegating to state.ParseFrontmatter.
// It classifies unterminated frontmatter and distinguishes it from absent frontmatter.
func ParseNoteText(text string) Note {
	stripped := strings.TrimSpace(strings.TrimLeft(text, "\xef\xbb\xbf"))
	if !strings.HasPrefix(stripped, "---") {
		return Note{FM: nil, Body: stripped, Unterminated: false}
	}
	rest := stripped[3:]
	endIdx := strings.Index(rest, "\n---")
	if endIdx == -1 {
		return Note{FM: nil, Body: stripped, Unterminated: true}
	}
	// Build frontmatter block and drop comment lines per Δ2.
	fmBlockRaw := "---" + rest[:endIdx] + "\n---"
	lines := strings.Split(fmBlockRaw, "\n")
	filteredLines := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			continue
		}
		filteredLines = append(filteredLines, l)
	}
	fmBlock := strings.Join(filteredLines, "\n")
	fm := state.ParseFrontmatter(fmBlock)
	body := strings.TrimSpace(rest[endIdx+4:])
	return Note{FM: fm, Body: body, Unterminated: false}
}

// ParseNoteFile reads a file and parses it with ParseNoteText.
// Error is returned only on read failure.
func ParseNoteFile(path string) (Note, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Note{}, err
	}
	return ParseNoteText(string(b)), nil
}
