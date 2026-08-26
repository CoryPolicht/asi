// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"fmt"
	"os"
)

// specHarness executes a declarative Spec. It is the generic engine behind
// every harness whose configuration is data: adding such a tool means adding a
// spec, not writing Go.
type specHarness struct{ spec *Spec }

// NewSpecHarness wraps a validated spec as a Harness.
func NewSpecHarness(spec *Spec) Harness { return specHarness{spec: spec} }

func (h specHarness) ID() string        { return h.spec.ID }
func (h specHarness) Aliases() []string { return h.spec.Aliases }

// Spec exposes the underlying definition for callers that need to inspect it.
func (h specHarness) Spec() *Spec { return h.spec }

func (h specHarness) Enable(ctx *Context, _ string) int {
	s := h.spec

	if s.Probe != nil && !ctx.NoProbe {
		if !ProbeHTTP(ctx.GatewayBase()+s.Probe.Path, 5) {
			_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: gateway did not respond at %s\n", ctx.GatewayBase())
			return 1
		}
	}

	var settings map[string]any
	var envBlock map[string]any
	changed := false
	if s.Settings != nil {
		settings = ReadJSONObject(expandPath(ctx, s.Settings.Path))
		envBlock = EnsureDict(settings, s.Settings.EnvKey)
	}

	if s.Env != nil {
		// Scrub first, so a variable that is both scrubbed and set ends up set.
		for _, name := range s.Env.Scrub {
			if envBlock != nil {
				if _, ok := envBlock[name]; ok {
					delete(envBlock, name)
					changed = true
					_, _ = fmt.Fprintf(ctx.Stdout, "  scrubbed %s from %s settings\n", name, s.name())
				}
			}
			if ctx.Env.Get(name) != "" {
				if ctx.DryRun {
					DryRun(ctx, fmt.Sprintf("delete user env %s", name))
				} else {
					ctx.Env.Delete(name)
				}
				_, _ = fmt.Fprintf(ctx.Stdout, "  scrubbed %s from user env\n", name)
			}
		}

		desired := make([]EnvVar, 0, len(s.Env.Set)+1)
		for _, v := range s.Env.Set {
			desired = append(desired, EnvVar{Name: v.Name, Value: expandValue(ctx, v.Value)})
		}

		if s.Env.HeadersVar != "" {
			if ctx.GatewayProfileHeaders != "" {
				desired = append(desired, EnvVar{Name: s.Env.HeadersVar, Value: ctx.GatewayProfileHeaders})
				_, _ = fmt.Fprintf(ctx.Stdout, "  applying configured %s (machine-profile headers)\n", s.Env.HeadersVar)
			} else {
				// No headers configured — drop any stale managed value so clearing
				// the config and re-running `on` converges instead of leaving a
				// leftover that would be sent to the upstream provider.
				if envBlock != nil {
					if _, ok := envBlock[s.Env.HeadersVar]; ok {
						delete(envBlock, s.Env.HeadersVar)
						changed = true
						_, _ = fmt.Fprintf(ctx.Stdout, "  scrubbed %s from %s settings (no headers configured)\n", s.Env.HeadersVar, s.name())
					}
				}
				if ctx.Env.Get(s.Env.HeadersVar) != "" {
					if ctx.DryRun {
						DryRun(ctx, fmt.Sprintf("delete user env %s", s.Env.HeadersVar))
					} else {
						ctx.Env.Delete(s.Env.HeadersVar)
					}
					_, _ = fmt.Fprintf(ctx.Stdout, "  scrubbed %s from user env (no headers configured)\n", s.Env.HeadersVar)
				}
			}
		}

		for _, v := range desired {
			if envBlock != nil && envBlock[v.Name] != v.Value {
				envBlock[v.Name] = v.Value
				changed = true
			}
			if ctx.Env.Get(v.Name) != v.Value {
				if ctx.DryRun {
					DryRun(ctx, fmt.Sprintf("set user env %s=%s", v.Name, v.Value))
				} else {
					ctx.Env.Set(v.Name, v.Value)
				}
			}
		}
	}

	if s.Settings != nil && changed {
		WriteJSONObject(expandPath(ctx, s.Settings.Path), settings, ctx)
	}

	if s.Hook != nil {
		h.installHook(ctx)
	}
	if s.Cache != nil && !ctx.NoProbe {
		h.Refresh(ctx)
	}

	if s.EnabledMessage != "" {
		_, _ = fmt.Fprintln(ctx.Stdout, "  "+s.EnabledMessage)
	}
	return 0
}

func (h specHarness) Disable(ctx *Context) int {
	s := h.spec
	managed := s.Env.managedNames()

	if s.Settings != nil {
		path := expandPath(ctx, s.Settings.Path)
		settings := ReadJSONObject(path)
		changed := false
		if envDict, ok := settings[s.Settings.EnvKey].(map[string]any); ok {
			for _, name := range managed {
				if _, exists := envDict[name]; exists {
					delete(envDict, name)
					changed = true
				}
			}
			if len(envDict) == 0 {
				delete(settings, s.Settings.EnvKey)
				changed = true
			}
		}
		if changed {
			WriteJSONObject(path, settings, ctx)
		}
	}

	for _, name := range managed {
		if ctx.Env.Get(name) != "" {
			if ctx.DryRun {
				DryRun(ctx, fmt.Sprintf("delete user env %s", name))
			} else {
				ctx.Env.Delete(name)
			}
		}
	}

	if s.Hook != nil {
		h.removeHook(ctx)
	}

	if s.Cache != nil {
		path := expandPath(ctx, s.Cache.Path)
		if _, err := os.Stat(path); err == nil {
			if ctx.DryRun {
				DryRun(ctx, fmt.Sprintf("delete %s", path))
			} else {
				_ = os.Remove(path)
			}
		}
	}

	if s.DisabledMessage != "" {
		_, _ = fmt.Fprintln(ctx.Stdout, "  "+s.DisabledMessage)
	}
	return 0
}

func (h specHarness) Status(ctx *Context) int {
	s := h.spec

	var settingsEnv map[string]any
	var settings map[string]any
	if s.Settings != nil {
		path := expandPath(ctx, s.Settings.Path)
		settings = ReadJSONObject(path)
		if m, ok := settings[s.Settings.EnvKey].(map[string]any); ok {
			settingsEnv = m
		} else {
			settingsEnv = map[string]any{}
		}
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s: %s\n", s.Settings.Label, FmtPath(path))
	}

	if s.StatusHeading != "" {
		_, _ = fmt.Fprintln(ctx.Stdout, "  "+s.StatusHeading)
	}

	// Headers carry a machine-profile secret: report presence, never the value.
	headersVar := ""
	if s.Env != nil {
		headersVar = s.Env.HeadersVar
	}
	for _, name := range s.Env.managedNames() {
		secret := headersVar != "" && name == headersVar
		if settingsEnv != nil {
			_, _ = fmt.Fprintf(ctx.Stdout, "  %s (settings): %s\n", name, statusValue(settingsEnv[name], secret))
			_, _ = fmt.Fprintf(ctx.Stdout, "  %s (user env): %s\n", name, statusValue(ctx.Env.Get(name), secret))
		} else {
			_, _ = fmt.Fprintf(ctx.Stdout, "  %s: %s\n", name, statusValue(ctx.Env.Get(name), secret))
		}
	}
	if headersVar != "" {
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s (asi config): %s\n", headersVar, maskPresence(ctx.GatewayProfileHeaders))
	}

	for _, f := range s.StatusFiles {
		present := "no"
		if _, err := os.Stat(expandPath(ctx, f.Path)); err == nil {
			present = "yes"
		}
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s: %s\n", f.Label, present)
	}

	if s.Hook != nil {
		state := "not installed"
		if HookCommandPresent(ReadJSONObject(expandPath(ctx, s.Hook.Path)), "gateway refresh") {
			state = "installed"
		}
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s hook: %s\n", s.Hook.Event, state)
	}

	if s.Cache != nil {
		path := expandPath(ctx, s.Cache.Path)
		value := "<missing>"
		if _, err := os.Stat(path); err == nil {
			value = FmtPath(path)
		}
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s: %s\n", s.Cache.Label, value)
	}

	if s.StatusNote != "" {
		_, _ = fmt.Fprintln(ctx.Stdout, "  "+s.StatusNote)
	}
	return 0
}

func (h specHarness) Refresh(ctx *Context) int {
	s := h.spec
	if s.Cache == nil {
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s has no ASI-managed model cache to refresh.\n", s.name())
		return 0
	}
	if ctx.NoProbe {
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s cache refresh skipped because probing is disabled.\n", s.name())
		return 0
	}

	endpoint := ctx.GatewayBase() + s.Cache.Source
	var headers map[string]string
	if s.Cache.SendProfileHeaders {
		headers = ctx.ProfileHeaders()
	}
	body := FetchTextWithHeaders(endpoint, 5, headers)
	if body == "" {
		_, _ = fmt.Fprintf(ctx.Stdout, "  %s cache refresh skipped; gateway unavailable at %s.\n", s.name(), endpoint)
		return 0
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(body), &parsed); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  %s cache refresh skipped; gateway returned invalid JSON.\n", s.name())
		return 0
	}
	if _, ok := parsed["models"]; !ok {
		_, _ = fmt.Fprintf(ctx.Stderr, "  %s cache refresh skipped; response had no 'models' field.\n", s.name())
		return 0
	}

	if s.Cache.Transform != "" {
		if transform := lookupCacheTransform(s.Cache.Transform); transform != nil {
			if reserialized, ok := transform(ctx, parsed); ok {
				body = reserialized
			}
		}
	}

	path := expandPath(ctx, s.Cache.Path)
	if ctx.DryRun {
		DryRun(ctx, fmt.Sprintf("write %s", path))
		return 0
	}
	if err := WriteTextAtomic(path, body); err != nil {
		_, _ = fmt.Fprintf(ctx.Stderr, "  ERROR: failed to write cache: %v\n", err)
		return 0
	}

	count := 0
	if arr, ok := parsed["models"].([]any); ok {
		count = len(arr)
	}
	_, _ = fmt.Fprintf(ctx.Stdout, "  refreshed %s gateway cache with %d model(s)\n", s.name(), count)
	return 0
}

// installHook writes the SessionStart refresh hook, replacing any managed or
// legacy hook already present.
func (h specHarness) installHook(ctx *Context) {
	s := h.spec
	path := expandPath(ctx, s.Hook.Path)
	data := ReadJSONObject(path)
	for _, marker := range s.Hook.LegacyMarkers {
		RemoveManagedHookCommands(data, marker)
	}
	RemoveManagedHookCommands(data, "gateway refresh")

	command := GatewayRefreshCommand(s.ID)
	if !HookCommandPresent(data, command) {
		hooks := EnsureDict(data, "hooks")
		var events []any
		if existing, ok := hooks[s.Hook.Event].([]any); ok {
			events = existing
		} else {
			events = make([]any, 0)
		}
		entry := map[string]any{
			"type":    "command",
			"command": command,
			"timeout": float64(s.Hook.Timeout),
		}
		if s.Hook.StatusMessage != "" {
			entry["statusMessage"] = s.Hook.StatusMessage
		}
		group := map[string]any{"hooks": []any{entry}}
		if s.Hook.Matcher != "" {
			group["matcher"] = s.Hook.Matcher
		}
		hooks[s.Hook.Event] = append(events, group)
	}

	WriteJSONObject(path, data, ctx)
	_, _ = fmt.Fprintf(ctx.Stdout, "  %s %s refresh hook installed.\n", s.name(), s.Hook.Event)
}

// removeHook drops the managed hook and any legacy predecessors.
func (h specHarness) removeHook(ctx *Context) {
	s := h.spec
	path := expandPath(ctx, s.Hook.Path)
	data := ReadJSONObject(path)
	for _, marker := range s.Hook.LegacyMarkers {
		RemoveManagedHookCommands(data, marker)
	}
	RemoveManagedHookCommands(data, "gateway refresh")

	WriteJSONObject(path, data, ctx)
	_, _ = fmt.Fprintf(ctx.Stdout, "  %s %s refresh hook removed.\n", s.name(), s.Hook.Event)
}

// statusValue formats a status value, masking secrets to presence only.
func statusValue(v any, secret bool) string {
	if secret {
		return maskPresence(v)
	}
	return FmtValue(v)
}
