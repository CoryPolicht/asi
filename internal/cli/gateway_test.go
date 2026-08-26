package cli

import (
	"fmt"
	"testing"
)

func TestParseGatewayTargetsUsesPersistentTargetSelection(t *testing.T) {
	got := parseGatewayTargets(nil, "copilot")
	if fmt.Sprint(got) != "[copilot]" {
		t.Fatalf("targets = %v, want [copilot]", got)
	}
}

func TestParseGatewayTargetsCombinesConfiguredAndPositionalTargets(t *testing.T) {
	got := parseGatewayTargets([]string{"antigravity,copilot"}, "claude, codex")
	if fmt.Sprint(got) != "[claude codex antigravity copilot]" {
		t.Fatalf("targets = %v", got)
	}
}
