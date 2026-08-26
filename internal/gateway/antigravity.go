// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

// antigravityHarness is fully spec-driven: see specs/antigravity.json. It is
// the worked example that an environment-only harness needs no Go at all —
// this file declares no behavior, only the exported entry points the rest of
// the package and its tests call.
var antigravityHarness = mustBuiltinHarness("antigravity")

// EnableAntigravity points the Antigravity CLI at llm-proxy without touching
// client-owned OAuth or API-key state.
func EnableAntigravity(ctx *Context) int { return antigravityHarness.Enable(ctx, "") }

// DisableAntigravity removes only ASI-managed endpoint overrides.
func DisableAntigravity(ctx *Context) int { return antigravityHarness.Disable(ctx) }

// StatusAntigravity reports the managed endpoint state without inspecting
// credentials.
func StatusAntigravity(ctx *Context) int { return antigravityHarness.Status(ctx) }
