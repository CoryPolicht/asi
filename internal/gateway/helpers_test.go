// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// NormalizeTargets — mirrors test_gateway_cmd.py::test_normalize_targets_defaults_and_aliases
// ---------------------------------------------------------------------------

func TestNormalizeTargets(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		input    string
		want     []string
		wantErr  bool
		errMatch string // substring of the error, if any
	}{
		{
			name:    "nil input returns defaults",
			input:   "",
			want:    []string{"claude", "codex", "antigravity", "copilot"},
			wantErr: false,
		},
		{
			name:    "whitespace-only returns defaults",
			input:   "   \t  ",
			want:    []string{"claude", "codex", "antigravity", "copilot"},
			wantErr: false,
		},
		{
			name:  "single canonical target",
			input: "claude",
			want:  []string{"claude"},
		},
		{
			name:  "comma-separated canonical targets",
			input: "claude,codex,antigravity",
			want:  []string{"claude", "codex", "antigravity"},
		},
		{
			name:  "alias anthropic -> claude",
			input: "anthropic",
			want:  []string{"claude"},
		},
		{
			name:  "alias claude-code -> claude",
			input: "claude-code",
			want:  []string{"claude"},
		},
		{
			name:  "alias openai -> codex",
			input: "openai",
			want:  []string{"codex"},
		},
		{
			name:  "alias codex-cli -> codex",
			input: "codex-cli",
			want:  []string{"codex"},
		},
		{
			name:  "canonical antigravity target",
			input: "antigravity",
			want:  []string{"antigravity"},
		},
		{
			name:  "alias google -> antigravity",
			input: "google",
			want:  []string{"antigravity"},
		},
		{
			name:  "alias gemini-cli -> antigravity",
			input: "gemini-cli",
			want:  []string{"antigravity"},
		},
		{
			name:  "alias gemini -> antigravity",
			input: "gemini",
			want:  []string{"antigravity"},
		},
		{
			name:  "alias github-copilot -> copilot",
			input: "github-copilot",
			want:  []string{"copilot"},
		},
		{
			name:  "all expands to defaults",
			input: "all",
			want:  []string{"claude", "codex", "antigravity", "copilot"},
		},
		{
			name:  "deduplicates",
			input: "claude,claude",
			want:  []string{"claude"},
		},
		{
			name:  "mixed aliases and canonical deduplicates",
			input: "claude,openai,antigravity,claude",
			want:  []string{"claude", "codex", "antigravity"},
		},
		{
			name:     "invalid target fails",
			input:    "claude,nope",
			wantErr:  true,
			errMatch: "invalid gateway target",
		},
		{
			name:     "all invalid fails",
			input:    "nope,also-nope",
			wantErr:  true,
			errMatch: "invalid gateway target",
		},
		{
			name:     "invalid lists valid targets in error",
			input:    "nope",
			wantErr:  true,
			errMatch: "claude, codex, antigravity",
		},
		{
			name:  "case-insensitive",
			input: "Claude, CODEX, Antigravity",
			want:  []string{"claude", "codex", "antigravity"},
		},
		{
			name:  "whitespace around items trimmed",
			input: " claude , codex , antigravity ",
			want:  []string{"claude", "codex", "antigravity"},
		},
		{
			name:  "empty items between commas ignored",
			input: "claude,,codex,",
			want:  []string{"claude", "codex"},
		},
		{
			name:  "empty result falls back to defaults",
			input: ",,,",
			want:  []string{"claude", "codex", "antigravity", "copilot"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := NormalizeTargets(tc.input)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("NormalizeTargets(%q) expected error, got nil", tc.input)
				}
				if tc.errMatch != "" && !strings.Contains(err.Error(), tc.errMatch) {
					t.Fatalf("error %q does not contain %q", err.Error(), tc.errMatch)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeTargets(%q) unexpected error: %v", tc.input, err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("NormalizeTargets(%q) = %v (len=%d); want %v (len=%d)",
					tc.input, got, len(got), tc.want, len(tc.want))
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("NormalizeTargets(%q)[%d] = %q; want %q",
						tc.input, i, got[i], tc.want[i])
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// MemoryEnv round-trips
// ---------------------------------------------------------------------------

func TestMemoryEnv(t *testing.T) {
	t.Parallel()

	t.Run("empty env", func(t *testing.T) {
		t.Parallel()
		env := NewMemoryEnv(nil)
		if got := env.Get("x"); got != "" {
			t.Fatalf("Get(%q) = %q; want empty", "x", got)
		}
	})

	t.Run("seeded values", func(t *testing.T) {
		t.Parallel()
		initial := map[string]string{"A": "1", "B": "2"}
		env := NewMemoryEnv(initial)
		if got := env.Get("A"); got != "1" {
			t.Fatalf("Get(A) = %q; want 1", got)
		}
		if got := env.Get("B"); got != "2" {
			t.Fatalf("Get(B) = %q; want 2", got)
		}
	})

	t.Run("set and get", func(t *testing.T) {
		t.Parallel()
		env := NewMemoryEnv(nil)
		env.Set("KEY", "VAL")
		if got := env.Get("KEY"); got != "VAL" {
			t.Fatalf("Get(KEY) = %q; want VAL", got)
		}
	})

	t.Run("delete", func(t *testing.T) {
		t.Parallel()
		env := NewMemoryEnv(map[string]string{"K": "V"})
		env.Delete("K")
		if got := env.Get("K"); got != "" {
			t.Fatalf("Get(K) after delete = %q; want empty", got)
		}
	})

	t.Run("delete missing key is no-op", func(t *testing.T) {
		t.Parallel()
		env := NewMemoryEnv(nil)
		env.Delete("missing") // should not panic
	})

	t.Run("values returns copy", func(t *testing.T) {
		t.Parallel()
		env := NewMemoryEnv(map[string]string{"K": "V"})
		copy := env.Values()
		copy["K"] = "CHANGED"
		if got := env.Get("K"); got != "V" {
			t.Fatalf("original mutated via copy: Get(K) = %q; want V", got)
		}
	})

	t.Run("nil initial map", func(t *testing.T) {
		t.Parallel()
		env := NewMemoryEnv(nil)
		env.Set("X", "Y")
		if got := env.Get("X"); got != "Y" {
			t.Fatalf("Get(X) = %q; want Y", got)
		}
	})
}

// ---------------------------------------------------------------------------
// TOML helpers
// ---------------------------------------------------------------------------

func TestTomlEscape(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input    string
		expected string
	}{
		{"simple", "simple"},
		{"with\\backslash", "with\\\\backslash"},
		{"with\"quote", `with\"quote`},
		{"with\\both\"escape", `with\\both\"escape`},
		{"", ""},
		{"http://127.0.0.1:1235", "http://127.0.0.1:1235"},
	}

	for _, tc := range cases {
		t.Run(tc.input, func(t *testing.T) {
			t.Parallel()
			got := TomlEscape(tc.input)
			if got != tc.expected {
				t.Fatalf("TomlEscape(%q) = %q; want %q", tc.input, got, tc.expected)
			}
		})
	}
}

func TestTomlStringLine(t *testing.T) {
	t.Parallel()

	got := TomlStringLine("model", "gpt-5.5")
	expected := `model = "gpt-5.5"`
	if got != expected {
		t.Fatalf("TomlStringLine(%q, %q) = %q; want %q", "model", "gpt-5.5", got, expected)
	}
}

func TestTomlStringLineEscapes(t *testing.T) {
	t.Parallel()

	got := TomlStringLine("base_url", `http://127.0.0.1:1235"`)
	expected := `base_url = "http://127.0.0.1:1235\""`
	if got != expected {
		t.Fatalf("TomlStringLine with quote = %q; want %q", got, expected)
	}
}

func TestTopLevelTomlValue(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		text     string
		key      string
		expected string
	}{
		{
			name:     "quoted value",
			text:     `model = "gpt-5.5"`,
			key:      "model",
			expected: "gpt-5.5",
		},
		{
			name:     "bare value",
			text:     `model_provider = llm-proxy`,
			key:      "model_provider",
			expected: "llm-proxy",
		},
		{
			name:     "with whitespace",
			text:     `  model  =  "gpt-5.5"  `,
			key:      "model",
			expected: "gpt-5.5",
		},
		{
			name:     "not found",
			text:     `model = "gpt-5.5"`,
			key:      "other",
			expected: "",
		},
		{
			name:     "stops at table header",
			text:     "model = \"gpt-5.5\"\n[model_providers.llm-proxy]",
			key:      "model",
			expected: "gpt-5.5",
		},
		{
			name:     "no match after table header",
			text:     "[model_providers.llm-proxy]\nbase_url = \"http://127.0.0.1:1235\"",
			key:      "base_url",
			expected: "",
		},
		{
			name:     "empty text",
			text:     "",
			key:      "model",
			expected: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := TopLevelTomlValue(tc.text, tc.key)
			if got != tc.expected {
				t.Fatalf("TopLevelTomlValue(%q, %q) = %q; want %q", tc.text, tc.key, got, tc.expected)
			}
		})
	}
}

func TestInsertTopLevelLines(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		lines    []string
		topLines []string
		expected []string
	}{
		{
			name:     "insert before first table",
			lines:    []string{"[model_providers.llm-proxy]", `base_url = "http://127.0.0.1:1235"`},
			topLines: []string{`model = "gpt-5.5"`},
			expected: []string{`model = "gpt-5.5"`, "", "[model_providers.llm-proxy]", `base_url = "http://127.0.0.1:1235"`},
		},
		{
			name:     "append when no tables",
			lines:    []string{},
			topLines: []string{`model = "gpt-5.5"`},
			expected: []string{`model = "gpt-5.5"`},
		},
		{
			name:     "append with blank line separator",
			lines:    []string{`model = "gpt-5.5"`},
			topLines: []string{`model_provider = "llm-proxy"`},
			expected: []string{`model = "gpt-5.5"`, "", `model_provider = "llm-proxy"`},
		},
		{
			name:     "empty topLines returns copy",
			lines:    []string{"line1"},
			topLines: []string{},
			expected: []string{"line1"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := InsertTopLevelLines(tc.lines, tc.topLines)
			if len(got) != len(tc.expected) {
				t.Fatalf("InsertTopLevelLines(%v, %v) len=%d; want %d",
					tc.lines, tc.topLines, len(got), len(tc.expected))
			}
			for i := range got {
				if got[i] != tc.expected[i] {
					t.Fatalf("[%d] = %q; want %q", i, got[i], tc.expected[i])
				}
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ReadJSONObject / WriteJSONObject
// ---------------------------------------------------------------------------

func TestReadJSONObject(t *testing.T) {
	t.Parallel()

	t.Run("missing file returns empty", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		got := ReadJSONObject(filepath.Join(tmpDir, "nonexistent.json"))
		if len(got) != 0 {
			t.Fatalf("ReadJSONObject(missing) returned %d entries; want 0", len(got))
		}
	})

	t.Run("valid JSON", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "data.json")
		data := `{"key": "value", "num": 42}`
		if err := os.WriteFile(path, []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
		got := ReadJSONObject(path)
		if got["key"] != "value" {
			t.Fatalf("key = %v; want value", got["key"])
		}
		if got["num"] != float64(42) {
			t.Fatalf("num = %v; want 42", got["num"])
		}
	})

	t.Run("invalid JSON returns empty", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "bad.json")
		if err := os.WriteFile(path, []byte(`{invalid`), 0644); err != nil {
			t.Fatal(err)
		}
		got := ReadJSONObject(path)
		if len(got) != 0 {
			t.Fatalf("ReadJSONObject(bad JSON) returned %d entries; want 0", len(got))
		}
	})

	t.Run("JSON array returns empty (not a dict)", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "arr.json")
		if err := os.WriteFile(path, []byte(`[1, 2, 3]`), 0644); err != nil {
			t.Fatal(err)
		}
		got := ReadJSONObject(path)
		if len(got) != 0 {
			t.Fatalf("ReadJSONObject(array) returned %d entries; want 0", len(got))
		}
	})
}

func TestWriteJSONObject(t *testing.T) {
	t.Parallel()

	t.Run("writes formatted JSON", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "out.json")
		ctx := &Context{
			Paths:  NewPaths(tmpDir),
			DryRun: false,
			Stdout: io.Discard,
			Stderr: io.Discard,
		}
		data := map[string]any{"key": "value"}
		WriteJSONObject(path, data, ctx)

		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// json.dumps(data, indent=2) + "\n"
		// Actually, Go json.MarshalIndent uses \t or custom indent
		// Let's parse it back instead of comparing strings
		var parsed map[string]any
		if err := json.Unmarshal(content, &parsed); err != nil {
			t.Fatalf("written content is not valid JSON: %v", err)
		}
		if parsed["key"] != "value" {
			t.Fatalf("parsed key = %v; want value", parsed["key"])
		}
	})

	t.Run("creates parent directories", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		nested := filepath.Join(tmpDir, "a", "b", "c", "out.json")
		ctx := &Context{
			Paths:  NewPaths(tmpDir),
			DryRun: false,
			Stdout: io.Discard,
			Stderr: io.Discard,
		}
		data := map[string]any{"x": 1}
		WriteJSONObject(nested, data, ctx)

		if _, err := os.Stat(nested); os.IsNotExist(err) {
			t.Fatalf("nested file does not exist after WriteJSONObject")
		}
	})

	t.Run("dry-run does not write", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "out.json")
		ctx := &Context{
			DryRun: true,
			Stdout: io.Discard,
			Stderr: io.Discard,
		}
		data := map[string]any{"x": 1}
		WriteJSONObject(path, data, ctx)

		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("dry-run wrote file when it should not have")
		}
	})
}

// ---------------------------------------------------------------------------
// WriteTextAtomic — atomic write via tmp + rename
// ---------------------------------------------------------------------------

func TestWriteTextAtomic(t *testing.T) {
	t.Parallel()

	t.Run("writes content", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "file.txt")
		content := "hello world"
		if err := WriteTextAtomic(path, content); err != nil {
			t.Fatalf("WriteTextAtomic error: %v", err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != content {
			t.Fatalf("content = %q; want %q", string(got), content)
		}
	})

	t.Run("creates parent directories", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		nested := filepath.Join(tmpDir, "a", "b", "c", "file.txt")
		err := WriteTextAtomic(nested, "data")
		if err != nil {
			t.Fatalf("WriteTextAtomic nested error: %v", err)
		}
		if _, err := os.Stat(nested); os.IsNotExist(err) {
			t.Fatal("nested file does not exist")
		}
	})

	t.Run("atomic: tmp file cleaned up", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "target.txt")
		content := "final"
		if err := WriteTextAtomic(path, content); err != nil {
			t.Fatal(err)
		}
		// The tmp file should not linger
		tmpPath := path + ".tmp"
		if _, err := os.Stat(tmpPath); !os.IsNotExist(err) {
			t.Fatalf("tmp file %q still exists after atomic write", tmpPath)
		}
	})

	t.Run("overwrite replaces", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "file.txt")
		// Write initial content
		if err := WriteTextAtomic(path, "initial"); err != nil {
			t.Fatal(err)
		}
		// Overwrite
		if err := WriteTextAtomic(path, "overwritten"); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != "overwritten" {
			t.Fatalf("content = %q; want overwritten", string(got))
		}
	})
}

// ---------------------------------------------------------------------------
// EnsureDict
// ---------------------------------------------------------------------------

func TestEnsureDict(t *testing.T) {
	t.Parallel()

	t.Run("existing dict returned", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{"k": map[string]any{"nested": true}}
		got := EnsureDict(data, "k")
		if got["nested"] != true {
			t.Fatalf("existing dict not returned correctly")
		}
	})

	t.Run("missing key creates new dict", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{}
		got := EnsureDict(data, "k")
		got["v"] = "val"
		if data["k"].(map[string]any)["v"] != "val" {
			t.Fatalf("EnsureDict did not insert new dict into data")
		}
	})

	t.Run("non-dict value replaced", func(t *testing.T) {
		t.Parallel()
		data := map[string]any{"k": "string"}
		got := EnsureDict(data, "k")
		got["v"] = "val"
		if data["k"].(map[string]any)["v"] != "val" {
			t.Fatalf("non-dict value not replaced with new dict")
		}
	})
}

// ---------------------------------------------------------------------------
// HookCommandPresent
// ---------------------------------------------------------------------------

func TestHookCommandPresent(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		settings map[string]any
		needle   string
		want     bool
	}{
		{
			name: "found in SessionStart",
			settings: map[string]any{
				"hooks": map[string]any{
					"SessionStart": []any{
						map[string]any{
							"hooks": []any{
								map[string]any{
									"type":    "command",
									"command": "echo gateway refresh",
								},
							},
						},
					},
				},
			},
			needle: "gateway refresh",
			want:   true,
		},
		{
			name:     "no hooks key",
			settings: map[string]any{},
			needle:   "gateway refresh",
			want:     false,
		},
		{
			name: "hooks not a dict",
			settings: map[string]any{
				"hooks": "string",
			},
			needle: "gateway refresh",
			want:   false,
		},
		{
			name: "groups not list",
			settings: map[string]any{
				"hooks": map[string]any{
					"SessionStart": "string",
				},
			},
			needle: "gateway refresh",
			want:   false,
		},
		{
			name: "group not dict",
			settings: map[string]any{
				"hooks": map[string]any{
					"SessionStart": []any{"string"},
				},
			},
			needle: "gateway refresh",
			want:   false,
		},
		{
			name: "hook hooks not list",
			settings: map[string]any{
				"hooks": map[string]any{
					"SessionStart": []any{
						map[string]any{
							"hooks": "string",
						},
					},
				},
			},
			needle: "gateway refresh",
			want:   false,
		},
		{
			name: "needle not found",
			settings: map[string]any{
				"hooks": map[string]any{
					"SessionStart": []any{
						map[string]any{
							"hooks": []any{
								map[string]any{
									"type":    "command",
									"command": "echo other",
								},
							},
						},
					},
				},
			},
			needle: "gateway refresh",
			want:   false,
		},
		{
			name: "nil hooks array",
			settings: map[string]any{
				"hooks": map[string]any{
					"SessionStart": []any{
						map[string]any{
							"hooks": nil,
						},
					},
				},
			},
			needle: "gateway refresh",
			want:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := HookCommandPresent(tc.settings, tc.needle)
			if got != tc.want {
				t.Fatalf("HookCommandPresent(%v, %q) = %v; want %v",
					tc.settings, tc.needle, got, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Codex catalog entry context window precedence
// Mirrors test_gateway_cmd.py::test_codex_catalog_entry_context_window_precedence
// ---------------------------------------------------------------------------

func TestCodexCatalogEntry(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name         string
		model        map[string]any
		isLocal      bool
		providerBase string
		wantCtx      int64
		wantMaxCtx   int64
		wantSlug     string
		wantOwnedBy  string
		wantPriority int64
	}{
		{
			name: "both context_length and max_context_length known",
			model: map[string]any{
				"id":                 "local-qwen-coder",
				"display_name":       "Qwen Coder",
				"context_length":     float64(100000),
				"max_context_length": float64(262144),
			},
			isLocal:      true,
			providerBase: "http://proxy/codex/v1",
			wantCtx:      100000,
			wantMaxCtx:   262144,
			wantSlug:     "local-qwen-coder",
			wantOwnedBy:  "llm-proxy",
			wantPriority: 40,
		},
		{
			name: "only max_context_length known",
			model: map[string]any{
				"id":                 "m",
				"max_context_length": float64(262144),
			},
			isLocal:      true,
			providerBase: "http://proxy/codex/v1",
			wantCtx:      262144,
			wantMaxCtx:   262144,
			wantSlug:     "m",
			wantOwnedBy:  "llm-proxy",
			wantPriority: 40,
		},
		{
			name: "neither known falls back to legacy constant",
			model: map[string]any{
				"id": "m",
			},
			isLocal:      false,
			providerBase: "http://proxy/codex/v1",
			wantCtx:      128000,
			wantMaxCtx:   128000,
			wantSlug:     "m",
			wantOwnedBy:  "llm-proxy",
			wantPriority: 90,
		},
		{
			name: "context_length nil (null in JSON) uses max",
			model: map[string]any{
				"id":                 "m",
				"max_context_length": float64(262144),
				"context_length":     nil,
			},
			isLocal:      true,
			providerBase: "http://proxy/codex/v1",
			wantCtx:      262144,
			wantMaxCtx:   262144,
			wantSlug:     "m",
			wantOwnedBy:  "llm-proxy",
			wantPriority: 40,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := CodexCatalogEntry(tc.model, tc.isLocal, tc.providerBase)

			if got["slug"] != tc.wantSlug {
				t.Errorf("slug = %v; want %v", got["slug"], tc.wantSlug)
			}

			ctx, ok := got["context_window"].(float64)
			if !ok {
				t.Fatalf("context_window is not float64: %T", got["context_window"])
			}
			if int64(ctx) != tc.wantCtx {
				t.Errorf("context_window = %d; want %d", int64(ctx), tc.wantCtx)
			}

			maxCtx, ok := got["max_context_window"].(float64)
			if !ok {
				t.Fatalf("max_context_window is not float64: %T", got["max_context_window"])
			}
			if int64(maxCtx) != tc.wantMaxCtx {
				t.Errorf("max_context_window = %d; want %d", int64(maxCtx), tc.wantMaxCtx)
			}

			if got["owned_by"] != tc.wantOwnedBy {
				t.Errorf("owned_by = %v; want %v", got["owned_by"], tc.wantOwnedBy)
			}

			pri, ok := got["priority"].(float64)
			if !ok {
				t.Fatalf("priority is not float64: %T", got["priority"])
			}
			if int64(pri) != tc.wantPriority {
				t.Errorf("priority = %d; want %d", int64(pri), tc.wantPriority)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// Codex text helpers
// ---------------------------------------------------------------------------

func TestCodexText(t *testing.T) {
	t.Parallel()

	t.Run("existing file", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "f.txt")
		if err := os.WriteFile(path, []byte("content"), 0644); err != nil {
			t.Fatal(err)
		}
		got := CodexText(path)
		if got != "content" {
			t.Fatalf("CodexText = %q; want content", got)
		}
	})

	t.Run("missing file returns empty", func(t *testing.T) {
		t.Parallel()
		got := CodexText("/nonexistent/path")
		if got != "" {
			t.Fatalf("CodexText(missing) = %q; want empty", got)
		}
	})
}

func TestCodexCurrentTop(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.toml")
	configContent := `model = "gpt-5.5"
model_provider = "openai"
model_catalog_json = "~/.codex/cache/models.json"

[model_providers.llm-proxy]
base_url = "http://127.0.0.1:1235"
`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatal(err)
	}

	got := CodexCurrentTop(configPath)

	if got["model"] != "gpt-5.5" {
		t.Errorf("model = %v; want gpt-5.5", got["model"])
	}
	if got["model_provider"] != "openai" {
		t.Errorf("model_provider = %v; want openai", got["model_provider"])
	}
	if got["model_catalog_json"] != "~/.codex/cache/models.json" {
		t.Errorf("model_catalog_json = %v; want ~/.codex/cache/models.json", got["model_catalog_json"])
	}
}

func TestCodexProviderTable(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "config.toml")
	configContent := `model = "gpt-5.5"

[model_providers.llm-proxy]
name = "LLM Proxy"
base_url = "http://127.0.0.1:1235"
wire_api = "responses"
requires_openai_auth = true

[model_providers.other]
base_url = "http://other:1234"
`
	if err := os.WriteFile(configPath, []byte(configContent), 0644); err != nil {
		t.Fatal(err)
	}

	got := CodexProviderTable(configPath)

	if got["name"] != "LLM Proxy" {
		t.Errorf("name = %v; want LLM Proxy", got["name"])
	}
	if got["base_url"] != "http://127.0.0.1:1235" {
		t.Errorf("base_url = %v; want http://127.0.0.1:1235", got["base_url"])
	}
	if got["wire_api"] != "responses" {
		t.Errorf("wire_api = %v; want responses", got["wire_api"])
	}
	if got["requires_openai_auth"] != "true" {
		t.Errorf("requires_openai_auth = %v; want true", got["requires_openai_auth"])
	}
	// Should not include values from other tables
	if _, ok := got["other"]; ok {
		t.Error("got unexpected key 'other' from provider table")
	}
}

// ---------------------------------------------------------------------------
// RemoveCodexGatewayConfig
// ---------------------------------------------------------------------------

func TestRemoveCodexGatewayConfig(t *testing.T) {
	t.Parallel()

	configContent := `model = "gpt-5.5"
model_provider = "llm-proxy"
model_catalog_json = "~/.codex/cache/models.json"

[model_providers.llm-proxy]
name = "LLM Proxy"
base_url = "http://127.0.0.1:1235"
wire_api = "responses"
requires_openai_auth = true

[model_providers.other]
base_url = "http://other:1234"
`
	lines := strings.Split(configContent, "\n")

	// Remove model and provider lines
	cleaned := RemoveCodexGatewayConfig(lines, true)
	cleanedStr := strings.Join(cleaned, "\n")

	// model line should be removed
	if strings.Contains(cleanedStr, `model = "gpt-5.5"`) {
		t.Error("model line should have been removed")
	}
	// model_provider assignment should be removed (the retained
	// [model_providers.other] header legitimately contains the substring).
	if strings.Contains(cleanedStr, "model_provider =") {
		t.Error("model_provider line should have been removed")
	}
	// model_catalog_json should be removed
	if strings.Contains(cleanedStr, "model_catalog_json") {
		t.Error("model_catalog_json line should have been removed")
	}
	// llm-proxy table should be removed
	if strings.Contains(cleanedStr, "[model_providers.llm-proxy]") {
		t.Error("llm-proxy table should have been removed")
	}
	// other table should remain
	if !strings.Contains(cleanedStr, "[model_providers.other]") {
		t.Error("other table should have been preserved")
	}
}

func TestRemoveCodexGatewayConfigNoRemoveModel(t *testing.T) {
	t.Parallel()

	configContent := `model = "gpt-5.5"
model_provider = "llm-proxy"
`
	lines := strings.Split(configContent, "\n")
	cleaned := RemoveCodexGatewayConfig(lines, false)
	cleanedStr := strings.Join(cleaned, "\n")

	// model should remain when removeModel=false
	if !strings.Contains(cleanedStr, `model = "gpt-5.5"`) {
		t.Error("model line should have been preserved when removeModel=false")
	}
	// model_provider should still be removed
	if strings.Contains(cleanedStr, "model_provider") {
		t.Error("model_provider should always be removed")
	}
}

// ---------------------------------------------------------------------------
// RemoveManagedHookCommands
// ---------------------------------------------------------------------------

func TestRemoveManagedHookCommands(t *testing.T) {
	t.Parallel()

	settings := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": `asi-gateway gateway refresh`,
						},
						map[string]any{
							"type":    "command",
							"command": `echo user hook`,
						},
					},
				},
			},
			"OtherEvent": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": `echo other`,
						},
					},
				},
			},
		},
	}

	RemoveManagedHookCommands(settings, "gateway refresh")

	hooks := settings["hooks"].(map[string]any)
	sessionStart := hooks["SessionStart"].([]any)
	// Should have the user hook remaining
	if len(sessionStart) != 1 {
		t.Fatalf("expected 1 hook group, got %d", len(sessionStart))
	}
	group := sessionStart[0].(map[string]any)
	hooksArr := group["hooks"].([]any)
	if len(hooksArr) != 1 {
		t.Fatalf("expected 1 hook in group, got %d", len(hooksArr))
	}
	hook := hooksArr[0].(map[string]any)
	cmd := hook["command"].(string)
	if cmd != "echo user hook" {
		t.Fatalf("remaining command = %q; want echo user hook", cmd)
	}

	// OtherEvent should be untouched
	otherHooks := hooks["OtherEvent"].([]any)
	if len(otherHooks) != 1 {
		t.Fatalf("OtherEvent should have 1 hook group, got %d", len(otherHooks))
	}
}

func TestRemoveManagedHookCommandsEmptyEvent(t *testing.T) {
	t.Parallel()

	settings := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": `asi-gateway gateway refresh`,
						},
					},
				},
			},
		},
	}

	RemoveManagedHookCommands(settings, "gateway refresh")

	// Mirrors _remove_managed_hook_commands: when the last event empties, the
	// whole "hooks" key is popped from settings.
	if hooksRaw, ok := settings["hooks"]; ok {
		hooks, isMap := hooksRaw.(map[string]any)
		if !isMap {
			t.Fatalf("hooks is not a map: %T", hooksRaw)
		}
		if _, ok := hooks["SessionStart"]; ok {
			t.Error("SessionStart should have been removed when empty")
		}
	}
}

// Marker-only match: legacy script-era hooks that carry the marker but no
// "asi" or "gateway refresh" strings must still be removed.
func TestRemoveManagedHookCommandsMarkerOnly(t *testing.T) {
	t.Parallel()

	settings := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": `powershell.exe -NoProfile -ExecutionPolicy Bypass -File "C:\Users\x\Developer\llm-proxy\scripts\claude-hook\refresh-gateway-cache.ps1"`,
						},
						map[string]any{
							"type":    "command",
							"command": `echo user hook`,
						},
					},
				},
			},
		},
	}

	RemoveManagedHookCommands(settings, "refresh-gateway-cache.")

	hooks := settings["hooks"].(map[string]any)
	sessionStart := hooks["SessionStart"].([]any)
	if len(sessionStart) != 1 {
		t.Fatalf("expected 1 hook group, got %d", len(sessionStart))
	}
	group := sessionStart[0].(map[string]any)
	hooksArr := group["hooks"].([]any)
	if len(hooksArr) != 1 {
		t.Fatalf("expected 1 hook in group, got %d", len(hooksArr))
	}
	hook := hooksArr[0].(map[string]any)
	cmd := hook["command"].(string)
	if cmd != "echo user hook" {
		t.Fatalf("remaining command = %q; want echo user hook", cmd)
	}
}

// ---------------------------------------------------------------------------
// GatewayRefreshCommand — frozen vs non-frozen
// ---------------------------------------------------------------------------

func TestGatewayRefreshCommand(t *testing.T) {
	// NOT parallel: subtests stub the package-level osExecutable var, which
	// would race with any concurrent caller of GatewayRefreshCommand.

	// Success path: osExecutable returns a real path.
	t.Run("resolved absolute path", func(t *testing.T) {
		orig := osExecutable
		osExecutable = func() (string, error) { return "/fake/asi", nil }
		defer func() { osExecutable = orig }()

		cmd := GatewayRefreshCommand("claude")
		expected := `"/fake/asi" gateway refresh --targets claude`
		if cmd != expected {
			t.Errorf("GatewayRefreshCommand = %q; want %q", cmd, expected)
		}
	})

	// Fallback path: osExecutable returns an error.
	t.Run("bare fallback on error", func(t *testing.T) {
		orig := osExecutable
		osExecutable = func() (string, error) { return "", fmt.Errorf("no exe") }
		defer func() { osExecutable = orig }()

		cmd := GatewayRefreshCommand("claude")
		expected := "asi gateway refresh --targets claude"
		if cmd != expected {
			t.Errorf("GatewayRefreshCommand = %q; want %q", cmd, expected)
		}
	})
}

// ---------------------------------------------------------------------------
// FmtValue / KeyKind
// ---------------------------------------------------------------------------

func TestFmtValue(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input    any
		expected string
	}{
		{nil, "<unset>"},
		{"", "<unset>"},
		{"value", "value"},
		{0, "0"},
		{true, "true"},
	}

	for _, tc := range cases {
		t.Run(fmt.Sprintf("%v", tc.input), func(t *testing.T) {
			t.Parallel()
			got := FmtValue(tc.input)
			if got != tc.expected {
				t.Fatalf("FmtValue(%v) = %q; want %q", tc.input, got, tc.expected)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// ReadConfigLines
// ---------------------------------------------------------------------------

func TestReadConfigLines(t *testing.T) {
	t.Parallel()

	t.Run("existing file", func(t *testing.T) {
		t.Parallel()
		tmpDir := t.TempDir()
		path := filepath.Join(tmpDir, "f.toml")
		content := "line1\nline2\nline3\n"
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		got := ReadConfigLines(path)
		if len(got) != 3 {
			t.Fatalf("len = %d; want 3", len(got))
		}
		if got[0] != "line1" {
			t.Fatalf("got[0] = %q; want line1", got[0])
		}
	})

	t.Run("missing file returns nil", func(t *testing.T) {
		t.Parallel()
		got := ReadConfigLines("/nonexistent/path")
		if len(got) != 0 {
			t.Fatalf("got %d lines for missing file; want 0", len(got))
		}
	})

	// ---------------------------------------------------------------------------
	// ProbeHTTP via httptest
	// ---------------------------------------------------------------------------

	t.Run("ProbeHTTP on httptest server", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"data":[]}`))
		}))
		defer srv.Close()

		got := ProbeHTTP(srv.URL, 5)
		if !got {
			t.Errorf("ProbeHTTP(%q) = false; want true", srv.URL)
		}
	})

	t.Run("ProbeHTTP on dead port", func(t *testing.T) {
		t.Parallel()
		// Use a port that's almost certainly not listening
		got := ProbeHTTP("http://127.0.0.1:1", 0.5)
		if got {
			t.Error("ProbeHTTP(dead port) = true; want false")
		}
	})

	// ---------------------------------------------------------------------------
	// FetchText via httptest
	// ---------------------------------------------------------------------------

	t.Run("FetchText on httptest server", func(t *testing.T) {
		t.Parallel()
		expected := `{"hello":"world"}`
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(expected))
		}))
		defer srv.Close()

		got := FetchText(srv.URL, 5)
		if got != expected {
			t.Errorf("FetchText(%q) = %q; want %q", srv.URL, got, expected)
		}
	})

	t.Run("FetchText on dead port returns nil", func(t *testing.T) {
		t.Parallel()
		got := FetchText("http://127.0.0.1:1", 0.5)
		if got != "" {
			t.Errorf("FetchText(dead) = %q; want empty", got)
		}
	})

	// ---------------------------------------------------------------------------
	// FetchJSON via httptest
	// ---------------------------------------------------------------------------

	t.Run("FetchJSON on httptest server", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"key":"val"}`))
		}))
		defer srv.Close()

		got := FetchJSON(srv.URL, 5, nil)
		if got == nil {
			t.Fatal("FetchJSON returned nil")
		}
		m, ok := got.(map[string]any)
		if !ok {
			t.Fatalf("FetchJSON returned %T; want map[string]any", got)
		}
		if m["key"] != "val" {
			t.Errorf("key = %v; want val", m["key"])
		}
	})

	t.Run("FetchJSON with headers", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth := r.Header.Get("Authorization")
			if gotAuth != "Bearer test-token" {
				t.Errorf("Authorization = %q; want Bearer test-token", gotAuth)
			}
			_, _ = w.Write([]byte(`{}`))
		}))
		defer srv.Close()

		headers := map[string]string{"Authorization": "Bearer test-token"}
		FetchJSON(srv.URL, 5, headers)
	})

	// ---------------------------------------------------------------------------
	// ProbePort
	// ---------------------------------------------------------------------------

	t.Run("ProbePort on httptest server", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.NotFoundHandler())
		defer srv.Close()

		// Extract port from URL: http://127.0.0.1:PORT
		url := srv.URL
		// ProbePort expects a full URL and parses it
		got := ProbePort(url, 5)
		if !got {
			t.Errorf("ProbePort(%q) = false; want true", url)
		}
	})

	t.Run("ProbePort on dead port", func(t *testing.T) {
		t.Parallel()
		got := ProbePort("http://127.0.0.1:1", 0.5)
		if got {
			t.Error("ProbePort(dead) = true; want false")
		}
	})

	// ---------------------------------------------------------------------------
	// isOpenAIModelID
	// ---------------------------------------------------------------------------

	t.Run("isOpenAIModelID", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			input string
			want  bool
		}{
			{"gpt-5.5", true},
			{"gpt-4", true},
			{"chatgpt-4o", true},
			{"codex-cli", true},
			{"o1", true},
			{"o3", true},
			{"o4", true},
			{"o5", true},
			{"o5-mini", true},
			{"local-qwen", false},
			{"llama-3", false},
			{"gemma-4", false},
			{"deepseek-coder", false},
			{"", false},
			{"random", false},
		}

		for _, tc := range cases {
			t.Run(tc.input, func(t *testing.T) {
				t.Parallel()
				got := isOpenAIModelID(tc.input)
				if got != tc.want {
					t.Errorf("isOpenAIModelID(%q) = %v; want %v", tc.input, got, tc.want)
				}
			})
		}
	})
}

// Removal must not depend on the asi binary being *named* asi. The installed
// command embeds os.Executable(), so a binary built or installed under any
// other name previously survived `gateway off` while it reported the hook
// removed.
func TestRemoveManagedHookCommandsBinaryNameIndependent(t *testing.T) {
	t.Parallel()

	settings := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{
					"hooks": []any{
						map[string]any{
							"type":    "command",
							"command": `"/opt/tools/bin/gw" gateway refresh --targets claude`,
						},
						map[string]any{
							"type":    "command",
							"command": `echo user hook`,
						},
					},
				},
			},
		},
	}

	RemoveManagedHookCommands(settings, "refresh-gateway-cache.")

	hooks, ok := settings["hooks"].(map[string]any)
	if !ok {
		t.Fatalf("hooks missing or wrong type: %T", settings["hooks"])
	}
	sessionStart := hooks["SessionStart"].([]any)
	group := sessionStart[0].(map[string]any)
	hooksArr := group["hooks"].([]any)
	if len(hooksArr) != 1 {
		t.Fatalf("expected 1 surviving hook, got %d — managed hook was not removed", len(hooksArr))
	}
	if cmd := hooksArr[0].(map[string]any)["command"].(string); cmd != "echo user hook" {
		t.Errorf("surviving command = %q; want the user hook", cmd)
	}
}

// The full install → remove round trip, with the binary under a non-asi name,
// must leave no managed hook behind and must be observable through the same
// predicate StatusClaude uses.
func TestClaudeHookRoundTripWithRenamedBinary(t *testing.T) {
	originalExecutable := osExecutable
	osExecutable = func() (string, error) { return "/opt/tools/bin/gw", nil }
	defer func() { osExecutable = originalExecutable }()

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	ctx := &Context{
		Paths:   NewPaths(home),
		Env:     NewMemoryEnv(nil),
		NoProbe: true,
		Stdout:  &strings.Builder{},
		Stderr:  &strings.Builder{},
	}

	InstallClaudeHook(ctx)
	if !HookCommandPresent(ReadJSONObject(ctx.Paths.ClaudeSettings()), "gateway refresh") {
		t.Fatal("hook not installed")
	}

	RemoveClaudeHook(ctx)
	if HookCommandPresent(ReadJSONObject(ctx.Paths.ClaudeSettings()), "gateway refresh") {
		t.Error("hook survives RemoveClaudeHook when the binary is not named asi")
	}
}
