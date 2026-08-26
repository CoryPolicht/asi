// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// builtinSpecs are compiled into the binary rather than read from catalog/.
//
// `asi gateway refresh` runs from a SessionStart hook on every Claude Code and
// Codex launch. Resolving the catalog directory there would make a moved or
// missing catalog surface as an error on every session start, so the built-in
// harnesses must not depend on anything outside the binary. User-supplied
// specs are additive and live in ~/.asi/gateway/ (see LoadUserSpecs).
//
//go:embed specs/*.json
var builtinSpecs embed.FS

// Spec is a declarative harness definition: everything `asi gateway` needs to
// enable, disable, report on, and refresh a tool whose configuration is data
// rather than behavior.
//
// Blocks are optional and compose — a harness that only sets environment
// variables declares only Env. Behavior that computes values (rewriting a
// model cache, building a provider entry, editing TOML in place) cannot be
// expressed here; those harnesses stay in Go and register directly.
type Spec struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Aliases     []string `json:"aliases,omitempty"`

	Probe       *ProbeSpec       `json:"probe,omitempty"`
	Env         *EnvSpec         `json:"env,omitempty"`
	Settings    *SettingsSpec    `json:"settings,omitempty"`
	Hook        *HookSpec        `json:"hook,omitempty"`
	Cache       *CacheSpec       `json:"cache,omitempty"`
	StatusFiles []StatusFileSpec `json:"status_files,omitempty"`

	// StatusHeading precedes the environment block in status output; StatusNote
	// follows it. Both are optional cosmetic lines.
	StatusHeading string `json:"status_heading,omitempty"`
	StatusNote    string `json:"status_note,omitempty"`

	EnabledMessage  string `json:"enabled_message,omitempty"`
	DisabledMessage string `json:"disabled_message,omitempty"`
}

// ProbeSpec checks the gateway is reachable before enabling.
type ProbeSpec struct {
	// Path is appended to the gateway base URL.
	Path string `json:"path"`
}

// EnvVar is one managed environment variable. Values may contain the
// {gateway_base} placeholder.
type EnvVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// EnvSpec describes the managed environment. Set is an ordered list rather
// than a map so enable order and status output are deterministic.
type EnvSpec struct {
	Set   []EnvVar `json:"set,omitempty"`
	Scrub []string `json:"scrub,omitempty"`
	// HeadersVar receives the configured machine-profile headers while the
	// gateway is on, and is scrubbed when it is off or when none are set.
	HeadersVar string `json:"headers_var,omitempty"`
}

// managedNames returns every variable this spec owns, in status order.
func (e *EnvSpec) managedNames() []string {
	if e == nil {
		return nil
	}
	names := make([]string, 0, len(e.Set)+len(e.Scrub)+1)
	for _, v := range e.Set {
		names = append(names, v.Name)
	}
	names = append(names, e.Scrub...)
	if e.HeadersVar != "" {
		names = append(names, e.HeadersVar)
	}
	return names
}

// SettingsSpec is a JSON settings file whose env block mirrors the managed
// environment variables.
type SettingsSpec struct {
	Path string `json:"path"`
	// Label names the file in status output (e.g. "settings.json").
	Label string `json:"label"`
	// EnvKey is the top-level key holding the env object.
	EnvKey string `json:"env_key"`
}

// HookSpec is a session-start hook that refreshes the model cache.
type HookSpec struct {
	Path          string `json:"path"`
	Event         string `json:"event"`
	Matcher       string `json:"matcher,omitempty"`
	Timeout       int    `json:"timeout"`
	StatusMessage string `json:"status_message,omitempty"`
	// LegacyMarkers identify pre-subcommand hooks that must also be cleaned up.
	LegacyMarkers []string `json:"legacy_markers,omitempty"`
}

// CacheSpec is a model cache fetched from the gateway and written locally.
type CacheSpec struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	// Label names the cache in status output.
	Label string `json:"label"`
	// SendProfileHeaders authenticates the fetch so profile-gated backends are
	// described. Any harness reading model discovery needs this.
	SendProfileHeaders bool `json:"send_profile_headers"`
	// Transform names a registered CacheTransform applied before the write.
	Transform string `json:"transform,omitempty"`
}

// StatusFileSpec reports whether a file exists, without reading it.
type StatusFileSpec struct {
	Label string `json:"label"`
	Path  string `json:"path"`
}

// Validate reports why a spec cannot be used, so a malformed user spec fails
// with a diagnosis rather than a nil dereference mid-enable.
func (s *Spec) Validate() error {
	if strings.TrimSpace(s.ID) == "" {
		return fmt.Errorf("spec has no id")
	}
	if s.Settings != nil && s.Env == nil {
		return fmt.Errorf("%s: settings block requires an env block to mirror", s.ID)
	}
	if s.Settings != nil && strings.TrimSpace(s.Settings.EnvKey) == "" {
		return fmt.Errorf("%s: settings.env_key is required", s.ID)
	}
	if s.Hook != nil {
		if strings.TrimSpace(s.Hook.Path) == "" || strings.TrimSpace(s.Hook.Event) == "" {
			return fmt.Errorf("%s: hook requires both path and event", s.ID)
		}
	}
	if s.Cache != nil {
		if strings.TrimSpace(s.Cache.Path) == "" || strings.TrimSpace(s.Cache.Source) == "" {
			return fmt.Errorf("%s: cache requires both path and source", s.ID)
		}
		if s.Cache.Transform != "" && lookupCacheTransform(s.Cache.Transform) == nil {
			return fmt.Errorf("%s: cache.transform %q is not a registered transform", s.ID, s.Cache.Transform)
		}
	}
	if s.Env == nil && s.Settings == nil && s.Hook == nil && s.Cache == nil {
		return fmt.Errorf("%s: spec declares no capability blocks", s.ID)
	}
	return nil
}

// name returns the spec's display name, falling back to its ID.
func (s *Spec) name() string {
	if s.DisplayName != "" {
		return s.DisplayName
	}
	return s.ID
}

// ParseSpec decodes and validates one spec document.
func ParseSpec(data []byte) (*Spec, error) {
	var spec Spec
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&spec); err != nil {
		return nil, fmt.Errorf("parse spec: %w", err)
	}
	if err := spec.Validate(); err != nil {
		return nil, err
	}
	return &spec, nil
}

// LoadBuiltinSpecs returns the compiled-in harness specs, ordered by filename
// so the default target order is stable across builds.
func LoadBuiltinSpecs() ([]*Spec, error) {
	entries, err := builtinSpecs.ReadDir("specs")
	if err != nil {
		return nil, fmt.Errorf("read builtin specs: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	specs := make([]*Spec, 0, len(names))
	for _, name := range names {
		data, err := builtinSpecs.ReadFile("specs/" + name)
		if err != nil {
			return nil, fmt.Errorf("read builtin spec %s: %w", name, err)
		}
		spec, err := ParseSpec(data)
		if err != nil {
			return nil, fmt.Errorf("builtin spec %s: %w", name, err)
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

// LoadSpecsFromDir reads every *.json harness spec in dir. A missing directory
// is not an error — it just means no user-supplied harnesses.
//
// Errors are per-file and collected rather than returned on the first failure:
// one malformed spec must not make every other user harness disappear.
func LoadSpecsFromDir(dir string) ([]*Spec, []error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{fmt.Errorf("read %s: %w", dir, err)}
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	specs := make([]*Spec, 0, len(names))
	var problems []error
	for _, name := range names {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, fmt.Errorf("read %s: %w", path, err))
			continue
		}
		spec, err := ParseSpec(data)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", path, err))
			continue
		}
		specs = append(specs, spec)
	}
	return specs, problems
}

// expandPath resolves a ~-rooted spec path against the context's home.
func expandPath(ctx *Context, p string) string {
	if p == "~" {
		return ctx.Paths.Home
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(ctx.Paths.Home, filepath.FromSlash(p[2:]))
	}
	return filepath.FromSlash(p)
}

// expandValue substitutes spec placeholders in an environment value.
func expandValue(ctx *Context, v string) string {
	return strings.ReplaceAll(v, "{gateway_base}", ctx.GatewayBase())
}
