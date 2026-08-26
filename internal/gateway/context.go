// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Target-level constants.
const (
	ProviderName         = "llm-proxy"
	DefaultGatewayURL    = "http://127.0.0.1:1235"
	CodexDefaultModel    = "gpt-5.5"
	CodexCatalogTOMLPath = "~/.codex/cache/llm-proxy-models.json"
	CodexSessionMatcher  = "startup|resume|clear|compact"
	ClaudeBaseURLVar     = "ANTHROPIC_BASE_URL"
	ClaudeDiscoveryVar   = "CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY"
	ClaudeAuthTokenVar   = "ANTHROPIC_AUTH_TOKEN"
	// ClaudeCustomHeadersVar carries extra request headers (newline-separated
	// "Name: Value" pairs) that Claude Code attaches to every API call — used
	// here for the llm-proxy machine-profile key. Managed strictly by the
	// gateway toggle: set on `on` (when configured), scrubbed on `off`, because
	// with the gateway off Claude Code would send the header (a proxy-local
	// x-api-key) straight to api.anthropic.com and break OAuth requests.
	ClaudeCustomHeadersVar = "ANTHROPIC_CUSTOM_HEADERS"
)

// Antigravity CLI endpoint environment variable names.
var AntigravityEndpointVars = []string{
	"ANTIGRAVITY_BASE_URL",
	"CLOUD_CODE_URL",
}

// TargetAction represents a gateway action.
type TargetAction string

const (
	ActionOn      TargetAction = "on"
	ActionOff     TargetAction = "off"
	ActionStatus  TargetAction = "status"
	ActionRefresh TargetAction = "refresh"
)

// Context holds the runtime configuration for a gateway operation.
type Context struct {
	Paths      *Paths
	Env        UserEnv
	GatewayURL string
	DryRun     bool
	NoProbe    bool
	Stdout     io.Writer
	Stderr     io.Writer
	// GatewayProfileHeaders is the configured gateway.claude_custom_headers value
	// (newline-separated "Name: Value" pairs) — applied to Claude settings on
	// enable and sent with model-cache fetches so profile-gated backends stay
	// visible. Empty means none configured.
	GatewayProfileHeaders string
}

// GatewayBase returns the gateway URL stripped of trailing slashes.
func (c *Context) GatewayBase() string {
	s := c.GatewayURL
	for len(s) > 0 && s[len(s)-1] == '/' {
		s = s[:len(s)-1]
	}
	return s
}

// ProfileHeaders returns the configured machine-profile headers parsed into a
// request header map, or nil when none are configured.
//
// These headers authenticate this machine to llm-proxy and gate which backends
// the proxy is willing to describe: without them /admin/model-cache returns
// only the unrestricted subset. Every harness that reads model discovery from
// the proxy must send them, not just Claude — the value is a property of the
// gateway connection, not of any one harness. (The backing config key is still
// gateway.claude_custom_headers for compatibility; it moves when the harness
// registry lands.)
func (c *Context) ProfileHeaders() map[string]string {
	return ParseCustomHeaders(c.GatewayProfileHeaders)
}

// AdminModelCacheURL returns the admin model-cache endpoint URL.
func (c *Context) AdminModelCacheURL() string {
	return c.GatewayBase() + "/admin/model-cache"
}

// RunOpts are the inputs to Run.
type RunOpts struct {
	Args       []string
	EnvStore   UserEnv
	Home       string
	GatewayURL string
	Model      string
	DryRun     bool
	NoProbe    bool
	Stdout     io.Writer
	Stderr     io.Writer
	// Action is the operation to apply to every selected target.
	Action  TargetAction
	Targets []string
	// GatewayProfileHeaders mirrors Context.GatewayProfileHeaders (from
	// gateway.claude_custom_headers in ~/.asi/config.json).
	GatewayProfileHeaders string
	// Registry supplies the harnesses to dispatch against. Nil means
	// DefaultRegistry() — tests inject their own to exercise the dispatcher
	// without touching the real four.
	Registry *Registry
}

// Run resolves targets against the registry and dispatches the action to each
// harness in turn. It returns the last non-zero exit code, so one failing
// target does not mask the others' work.
func Run(opts RunOpts) int {
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = os.Stderr
	}

	registry := opts.Registry
	if registry == nil {
		registry = DefaultRegistry()
	}

	targets, err := registry.Normalize(strings.Join(opts.Targets, ","))
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "ERROR: %v\n", err)
		return 2
	}

	action := opts.Action
	if action == "" {
		action = ActionOn
	}
	switch action {
	case ActionOn, ActionOff, ActionStatus, ActionRefresh:
	default:
		_, _ = fmt.Fprintf(stderr, "ERROR: invalid action %q. Valid: on, off, status, refresh\n", action)
		return 2
	}

	home := opts.Home
	if home == "" {
		home = os.Getenv("HOME")
		if home == "" {
			home = os.Getenv("USERPROFILE")
		}
		if home == "" {
			home = "~"
		}
	}

	ctx := &Context{
		Paths:                 NewPaths(home),
		Env:                   opts.EnvStore,
		GatewayURL:            opts.GatewayURL,
		DryRun:                opts.DryRun,
		NoProbe:               opts.NoProbe,
		Stdout:                stdout,
		Stderr:                stderr,
		GatewayProfileHeaders: opts.GatewayProfileHeaders,
	}

	if ctx.Env == nil {
		ctx.Env = defaultUserEnv()
	}
	if ctx.GatewayURL == "" {
		ctx.GatewayURL = DefaultGatewayURL
	}
	if ctx.NoProbe || opts.DryRun {
		ctx.NoProbe = true
	}

	rc := 0
	for _, id := range targets {
		harness, ok := registry.Lookup(id)
		if !ok {
			// Unreachable: Normalize only emits registered IDs.
			_, _ = fmt.Fprintf(stderr, "ERROR: no harness registered for target %q\n", id)
			rc = 2
			continue
		}
		_, _ = fmt.Fprintf(stdout, "[gateway] %s: %s\n", id, action)
		if targetRC := dispatch(harness, ctx, action, opts.Model); targetRC != 0 {
			rc = targetRC
		}
	}
	return rc
}

// dispatch routes one action to one harness.
func dispatch(h Harness, ctx *Context, action TargetAction, model string) int {
	switch action {
	case ActionOn:
		return h.Enable(ctx, model)
	case ActionOff:
		return h.Disable(ctx)
	case ActionStatus:
		return h.Status(ctx)
	case ActionRefresh:
		return h.Refresh(ctx)
	}
	_, _ = fmt.Fprintf(ctx.Stderr, "ERROR: invalid action %q\n", action)
	return 2
}
