// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package config

import (
	"path/filepath"
	"testing"
)

func TestGatewayClaudeCustomHeadersRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	if _, err := SetGatewayClaudeCustomHeaders("x-api-key: secret-123", path); err != nil {
		t.Fatalf("SetGatewayClaudeCustomHeaders: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Gateway.ClaudeCustomHeaders != "x-api-key: secret-123" {
		t.Errorf("ClaudeCustomHeaders = %q, want the saved value", cfg.Gateway.ClaudeCustomHeaders)
	}

	// Saving unrelated settings must not drop the gateway block.
	if _, err := SetRemoteBranch("dev", path); err != nil {
		t.Fatalf("SetRemoteBranch: %v", err)
	}
	cfg, err = Load(path)
	if err != nil {
		t.Fatalf("Load after unrelated save: %v", err)
	}
	if cfg.Gateway.ClaudeCustomHeaders != "x-api-key: secret-123" {
		t.Errorf("ClaudeCustomHeaders lost across unrelated save: %q", cfg.Gateway.ClaudeCustomHeaders)
	}

	// Clearing persists as empty.
	if _, err := SetGatewayClaudeCustomHeaders("", path); err != nil {
		t.Fatalf("clear: %v", err)
	}
	cfg, _ = Load(path)
	if cfg.Gateway.ClaudeCustomHeaders != "" {
		t.Errorf("ClaudeCustomHeaders = %q after clear, want empty", cfg.Gateway.ClaudeCustomHeaders)
	}
}
