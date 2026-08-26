package tui

import "testing"

func TestTruncatePath(t *testing.T) {
	tests := []struct {
		path     string
		maxLen   int
		expected string
	}{
		{"/short/path", 20, "/short/path"},
		{"/a/very/long/path/to/some/file/that/needs/truncation/index.md", 30, "...t/needs/truncation/index.md"},
	}

	for _, tt := range tests {
		actual := TruncatePath(tt.path, tt.maxLen)
		if actual != tt.expected {
			t.Errorf("TruncatePath(%q, %d) = %q; expected %q", tt.path, tt.maxLen, actual, tt.expected)
		}
	}
}
