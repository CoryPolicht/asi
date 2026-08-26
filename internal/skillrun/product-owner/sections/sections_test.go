package sections

import "testing"

// ParseBlocks previously indexed FindAllStringSubmatchIndex at am[1]:am[2], which is the
// end of the whole match through the start of group 1 — an inverted range that panicked
// with "slice bounds out of range" on any real po:begin marker carrying attributes.
// These cases lock the capture-group offsets in place.
func TestParseBlocksReadsMarkerAttributes(t *testing.T) {
	tests := []struct {
		name         string
		text         string
		wantSection  string
		wantProject  string
		wantUmbrella string
		wantHash     string
		wantContent  string
	}{
		{
			name: "full attribute set",
			text: "intro\n" +
				`<!-- po:begin section=epic-table umbrella=ADP project=Demo hash=sha256:abc123 generated=2026-08-14 -->` +
				"\nbody line\n" +
				`<!-- po:end section=epic-table -->` + "\ntail\n",
			wantSection:  "epic-table",
			wantProject:  "Demo",
			wantUmbrella: "ADP",
			wantHash:     "abc123",
			wantContent:  "\nbody line\n",
		},
		{
			name: "minimal attribute set",
			text: `<!-- po:begin section=status-block -->` + "\nx\n" + `<!-- po:end section=status-block -->`,
			wantSection: "status-block",
			wantContent: "\nx\n",
		},
		{
			name: "hyphenated project name",
			text: `<!-- po:begin section=tracker-state project=Agent-Skill-Installer -->` + "\n" +
				`<!-- po:end section=tracker-state -->`,
			wantSection: "tracker-state",
			wantProject: "Agent-Skill-Installer",
			wantContent: "\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			blocks := ParseBlocks(tc.text, "demo.md")
			if len(blocks) != 1 {
				t.Fatalf("expected 1 block, got %d: %+v", len(blocks), blocks)
			}
			b := blocks[0]
			if b.Error != "" {
				t.Fatalf("unexpected parse error: %s", b.Error)
			}
			if b.Attrs.Section != tc.wantSection {
				t.Errorf("Section = %q, want %q", b.Attrs.Section, tc.wantSection)
			}
			if b.Attrs.Project != tc.wantProject {
				t.Errorf("Project = %q, want %q", b.Attrs.Project, tc.wantProject)
			}
			if b.Attrs.Umbrella != tc.wantUmbrella {
				t.Errorf("Umbrella = %q, want %q", b.Attrs.Umbrella, tc.wantUmbrella)
			}
			if b.Attrs.StoredHash != tc.wantHash {
				t.Errorf("StoredHash = %q, want %q", b.Attrs.StoredHash, tc.wantHash)
			}
			if b.Content != tc.wantContent {
				t.Errorf("Content = %q, want %q", b.Content, tc.wantContent)
			}
		})
	}
}

func TestParseBlocksReportsMalformedMarkers(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{
			name: "unknown section type",
			text: `<!-- po:begin section=not-a-section -->` + "\n" + `<!-- po:end section=not-a-section -->`,
		},
		{
			name: "missing end marker",
			text: `<!-- po:begin section=epic-table -->` + "\nbody\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			blocks := ParseBlocks(tc.text, "demo.md")
			if len(blocks) == 0 {
				t.Fatal("expected a parse error result")
			}
			if blocks[0].Error == "" {
				t.Errorf("expected an error, got block %+v", blocks[0])
			}
		})
	}
}

// MaskMarkdownCode documents byte-for-byte offset parity, and ParseBlocks depends on it:
// it locates markers in the masked copy but slices content out of the unmasked text. The
// masker used to drop the newlines strings.Split consumed, shifting every offset.
func TestMaskMarkdownCodePreservesOffsets(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{name: "plain multiline", text: "one\ntwo\nthree\n"},
		{name: "trailing newline absent", text: "one\ntwo"},
		{name: "fenced block", text: "before\n```\ncode line\n```\nafter\n"},
		{name: "tilde fence", text: "a\n~~~\nx\n~~~\nb\n"},
		{name: "inline code", text: "text with `inline code` in it\nsecond line\n"},
		{name: "crlf line endings", text: "one\r\ntwo\r\n"},
		{name: "empty", text: ""},
		{name: "only newlines", text: "\n\n\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			masked := MaskMarkdownCode(tc.text)
			if len(masked) != len(tc.text) {
				t.Errorf("length = %d, want %d\n text: %q\nmasked: %q",
					len(masked), len(tc.text), tc.text, masked)
			}
			for i := range tc.text {
				if tc.text[i] == '\n' && masked[i] != '\n' {
					t.Errorf("newline at offset %d became %q", i, masked[i])
				}
			}
		})
	}
}

func TestParseBlocksIgnoresMarkersInsideCodeFences(t *testing.T) {
	text := "```\n" +
		`<!-- po:begin section=epic-table -->` + "\n" +
		`<!-- po:end section=epic-table -->` + "\n" +
		"```\n"

	if blocks := ParseBlocks(text, "demo.md"); len(blocks) != 0 {
		t.Errorf("markers inside a fenced block are documentation, not real blocks: %+v", blocks)
	}
}
