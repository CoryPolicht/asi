package cli

import "testing"

func TestContainsTarget(t *testing.T) {
	if !containsTarget([]string{"claude", "OpenAI"}, "openai") {
		t.Fatal("expected target lookup to be case-insensitive")
	}
	if containsTarget([]string{"claude"}, "agnostic") {
		t.Fatal("did not expect missing target to match")
	}
}

func TestInstallTargetAliasesIncludeGeminiCLI(t *testing.T) {
	if got := installTargetAliases["gemini-cli"]; got != "gemini" {
		t.Fatalf("gemini-cli alias = %q, want gemini", got)
	}
}
