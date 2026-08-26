// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"fmt"
	"strings"
)

// Harness is one gateway-configurable tool — Claude Code, Codex, Antigravity,
// GitHub Copilot, or anything added later.
//
// It is the single extension point for the gateway subsystem: a new tool is
// added by registering an implementation, not by editing target tables, a
// handler switchboard, and the shared Context. Each method returns a process
// exit code (0 success, 1 failure, 2 usage) exactly as the dispatcher expects.
type Harness interface {
	// ID is the canonical target name, as typed in --targets.
	ID() string
	// Aliases are alternate spellings that resolve to this harness.
	Aliases() []string

	Enable(ctx *Context, model string) int
	Disable(ctx *Context) int
	Status(ctx *Context) int
	Refresh(ctx *Context) int
}

// funcHarness adapts the package's existing per-tool entry points to Harness
// without forcing each one to carry a receiver type it does not otherwise need.
type funcHarness struct {
	id      string
	aliases []string
	enable  func(ctx *Context, model string) int
	disable func(ctx *Context) int
	status  func(ctx *Context) int
	refresh func(ctx *Context) int
}

func (h funcHarness) ID() string        { return h.id }
func (h funcHarness) Aliases() []string { return h.aliases }

func (h funcHarness) Enable(ctx *Context, model string) int { return h.enable(ctx, model) }
func (h funcHarness) Disable(ctx *Context) int              { return h.disable(ctx) }
func (h funcHarness) Status(ctx *Context) int               { return h.status(ctx) }
func (h funcHarness) Refresh(ctx *Context) int              { return h.refresh(ctx) }

// Registry holds the known harnesses. Registration order is the canonical
// order: it drives the default target list and the order targets are acted on,
// so there is no second table to keep in sync.
type Registry struct {
	order []string
	byID  map[string]Harness
	alias map[string]string
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		byID:  make(map[string]Harness),
		alias: make(map[string]string),
	}
}

// Register adds a harness. It fails on a duplicate ID, or on an alias that
// collides with an existing ID or alias — a misconfigured registry is a
// programming error, not something to resolve silently at dispatch time.
func (r *Registry) Register(h Harness) error {
	id := strings.ToLower(strings.TrimSpace(h.ID()))
	if id == "" {
		return fmt.Errorf("gateway: harness has an empty ID")
	}
	if _, exists := r.byID[id]; exists {
		return fmt.Errorf("gateway: harness %q already registered", id)
	}
	if owner, exists := r.alias[id]; exists {
		return fmt.Errorf("gateway: harness ID %q collides with an alias of %q", id, owner)
	}
	for _, raw := range h.Aliases() {
		alias := strings.ToLower(strings.TrimSpace(raw))
		if alias == "" {
			continue
		}
		if _, exists := r.byID[alias]; exists {
			return fmt.Errorf("gateway: alias %q of %q collides with harness ID %q", alias, id, alias)
		}
		if owner, exists := r.alias[alias]; exists {
			return fmt.Errorf("gateway: alias %q is claimed by both %q and %q", alias, owner, id)
		}
	}

	r.byID[id] = h
	r.order = append(r.order, id)
	for _, raw := range h.Aliases() {
		if alias := strings.ToLower(strings.TrimSpace(raw)); alias != "" {
			r.alias[alias] = id
		}
	}
	return nil
}

// MustRegister is Register for package-level construction, where a duplicate
// is a build-time mistake rather than a runtime condition.
func (r *Registry) MustRegister(h Harness) {
	if err := r.Register(h); err != nil {
		panic(err)
	}
}

// Lookup resolves an ID or alias to its harness.
func (r *Registry) Lookup(name string) (Harness, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if id, ok := r.alias[key]; ok {
		key = id
	}
	h, ok := r.byID[key]
	return h, ok
}

// IDs returns the canonical target names in registration order.
func (r *Registry) IDs() []string {
	return append([]string(nil), r.order...)
}

// Normalize converts a raw comma-separated target string into a deduplicated,
// canonical slice. Aliases resolve to canonical names, "all" expands to every
// registered harness, and an empty selection means all of them.
func (r *Registry) Normalize(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return r.IDs(), nil
	}

	normalized := make([]string, 0, len(r.order))
	seen := make(map[string]bool)
	var invalid []string

	add := func(id string) {
		if !seen[id] {
			normalized = append(normalized, id)
			seen[id] = true
		}
	}

	for _, item := range strings.Split(raw, ",") {
		target := strings.TrimSpace(strings.ToLower(item))
		if target == "" {
			continue
		}
		if target == "all" {
			for _, id := range r.order {
				add(id)
			}
			continue
		}
		h, ok := r.Lookup(target)
		if !ok {
			invalid = append(invalid, strings.TrimSpace(item))
			continue
		}
		add(h.ID())
	}

	if len(invalid) > 0 {
		return nil, fmt.Errorf("invalid gateway target(s): %s. Valid: %s",
			strings.Join(invalid, ", "), strings.Join(r.IDs(), ", "))
	}
	if len(normalized) == 0 {
		return r.IDs(), nil
	}
	return normalized, nil
}

// builtinHarnesses indexes the compiled-in spec-driven harnesses by ID.
var builtinHarnesses = func() map[string]Harness {
	specs, err := LoadBuiltinSpecs()
	if err != nil {
		// A malformed embedded spec is a build defect, not a runtime condition.
		panic(fmt.Sprintf("gateway: %v", err))
	}
	out := make(map[string]Harness, len(specs))
	for _, spec := range specs {
		out[spec.ID] = NewSpecHarness(spec)
	}
	return out
}()

// mustBuiltinHarness returns the compiled-in spec harness with the given ID.
func mustBuiltinHarness(id string) Harness {
	h, ok := builtinHarnesses[id]
	if !ok {
		panic("gateway: no builtin spec for harness " + id)
	}
	return h
}

// DefaultRegistry returns the built-in harnesses in canonical --targets order.
//
// Claude and Antigravity are spec-driven (specs/*.json); Codex and Copilot are
// code-backed because their configuration is computed rather than declared —
// see the package doc for where that line falls. Order is explicit here rather
// than derived from filenames so the two kinds can interleave.
func DefaultRegistry() *Registry {
	r := NewRegistry()
	r.MustRegister(claudeHarness)
	r.MustRegister(codexHarness)
	r.MustRegister(antigravityHarness)
	r.MustRegister(copilotHarness)
	return r
}

// RegistryWithUserSpecs returns the default registry extended with harnesses
// declared in dir (typically ~/.asi/gateway). A user spec whose ID or alias
// collides with a built-in is reported and skipped — adding a tool must never
// silently redirect an existing one.
func RegistryWithUserSpecs(dir string) (*Registry, []error) {
	r := DefaultRegistry()
	specs, problems := LoadSpecsFromDir(dir)
	for _, spec := range specs {
		if err := r.Register(NewSpecHarness(spec)); err != nil {
			problems = append(problems, err)
		}
	}
	return r, problems
}

// NormalizeTargets normalizes a target string against the default registry.
func NormalizeTargets(raw string) ([]string, error) {
	return DefaultRegistry().Normalize(raw)
}
