// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The specs are the source of truth for the managed variable names. These
// constants exist for callers and tests; this guards them against drift.
func TestSpecsMatchExportedVariableNames(t *testing.T) {
	claude := mustBuiltinHarness("claude").(specHarness).Spec()
	wantClaude := []string{ClaudeBaseURLVar, ClaudeDiscoveryVar, ClaudeAuthTokenVar, ClaudeCustomHeadersVar}
	if got := claude.Env.managedNames(); strings.Join(got, ",") != strings.Join(wantClaude, ",") {
		t.Errorf("claude spec manages %v, constants say %v", got, wantClaude)
	}

	antigravity := mustBuiltinHarness("antigravity").(specHarness).Spec()
	if got := antigravity.Env.managedNames(); strings.Join(got, ",") != strings.Join(AntigravityEndpointVars, ",") {
		t.Errorf("antigravity spec manages %v, constants say %v", got, AntigravityEndpointVars)
	}
}

// Every embedded spec must load and validate — a malformed one is a build
// defect that would otherwise panic at first use.
func TestBuiltinSpecsLoadAndValidate(t *testing.T) {
	specs, err := LoadBuiltinSpecs()
	if err != nil {
		t.Fatalf("LoadBuiltinSpecs: %v", err)
	}
	if len(specs) == 0 {
		t.Fatal("no builtin specs embedded")
	}
	for _, spec := range specs {
		if err := spec.Validate(); err != nil {
			t.Errorf("spec %s invalid: %v", spec.ID, err)
		}
	}
}

func TestParseSpecRejectsMalformedDocuments(t *testing.T) {
	cases := []struct{ name, doc, wantErr string }{
		{"no id", `{"env":{"set":[{"name":"A","value":"b"}]}}`, "no id"},
		{"no blocks", `{"id":"x"}`, "no capability blocks"},
		{"settings without env", `{"id":"x","settings":{"path":"~/s.json","env_key":"env"}}`, "requires an env block"},
		{"hook without event", `{"id":"x","env":{"set":[{"name":"A","value":"b"}]},"hook":{"path":"~/h.json"}}`, "path and event"},
		{"unknown transform", `{"id":"x","env":{"set":[{"name":"A","value":"b"}]},"cache":{"path":"~/c.json","source":"/m","transform":"nope"}}`, "not a registered transform"},
		{"unknown field", `{"id":"x","wat":1}`, "unknown field"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseSpec([]byte(tc.doc))
			if err == nil {
				t.Fatalf("accepted malformed spec %s", tc.doc)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %q, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// The point of the spec engine: a harness that fits the declarative archetypes
// can be added with a JSON file and no Go at all. This exercises the full
// enable → status → disable lifecycle of a tool the package has never heard of.
func TestUserSpecAddsWorkingHarnessWithoutGo(t *testing.T) {
	var authSeen string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authSeen = r.Header.Get("x-api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"id":"m1"},{"id":"m2"}]}`))
	}))
	defer server.Close()

	specDir := t.TempDir()
	doc := `{
	  "id": "acme",
	  "display_name": "Acme",
	  "aliases": ["acme-cli"],
	  "probe": { "path": "/admin/health" },
	  "env": {
	    "set": [{ "name": "ACME_BASE_URL", "value": "{gateway_base}" }],
	    "scrub": ["ACME_LEGACY_TOKEN"],
	    "headers_var": "ACME_HEADERS"
	  },
	  "settings": { "path": "~/.acme/settings.json", "label": "settings.json", "env_key": "env" },
	  "hook": { "path": "~/.acme/settings.json", "event": "SessionStart", "timeout": 10 },
	  "cache": { "path": "~/.acme/cache/models.json", "source": "/admin/model-cache",
	             "label": "model cache", "send_profile_headers": true },
	  "enabled_message": "Acme gateway mode enabled.",
	  "disabled_message": "Acme gateway mode disabled."
	}`
	if err := os.WriteFile(filepath.Join(specDir, "acme.json"), []byte(doc), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	registry, problems := RegistryWithUserSpecs(specDir)
	if len(problems) != 0 {
		t.Fatalf("loading user spec reported problems: %v", problems)
	}
	if _, ok := registry.Lookup("acme-cli"); !ok {
		t.Fatal("user harness not reachable by alias")
	}

	home := t.TempDir()
	env := NewMemoryEnv(map[string]string{"ACME_LEGACY_TOKEN": "stale"})
	stdout := &strings.Builder{}

	rc := Run(RunOpts{
		Action:                ActionOn,
		Targets:               []string{"acme-cli"},
		Registry:              registry,
		Home:                  home,
		EnvStore:              env,
		GatewayURL:            server.URL,
		GatewayProfileHeaders: testProfileHeaders,
		Stdout:                stdout,
		Stderr:                &strings.Builder{},
	})
	if rc != 0 {
		t.Fatalf("enable rc = %d, want 0\n%s", rc, stdout.String())
	}

	// Env: managed var set, legacy token scrubbed, profile headers applied.
	if got := env.Get("ACME_BASE_URL"); got != server.URL {
		t.Errorf("ACME_BASE_URL = %q, want %q", got, server.URL)
	}
	if got := env.Get("ACME_LEGACY_TOKEN"); got != "" {
		t.Errorf("ACME_LEGACY_TOKEN = %q, want scrubbed", got)
	}
	if got := env.Get("ACME_HEADERS"); got != testProfileHeaders {
		t.Errorf("ACME_HEADERS = %q, want the configured headers", got)
	}

	// Settings file mirrors the env block and carries the hook.
	settingsPath := filepath.Join(home, ".acme", "settings.json")
	raw, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("settings not written: %v", err)
	}
	var settings map[string]any
	if err := json.Unmarshal(raw, &settings); err != nil {
		t.Fatalf("settings invalid: %v", err)
	}
	envBlock, _ := settings["env"].(map[string]any)
	if envBlock["ACME_BASE_URL"] != server.URL {
		t.Errorf("settings env = %v, want ACME_BASE_URL set", envBlock)
	}
	if !HookCommandPresent(settings, "gateway refresh") {
		t.Error("SessionStart hook not installed")
	}

	// Cache fetched with the profile headers and written to the declared path.
	if authSeen == "" {
		t.Error("model cache fetched without the profile headers")
	}
	cachePath := filepath.Join(home, ".acme", "cache", "models.json")
	if _, err := os.Stat(cachePath); err != nil {
		t.Errorf("cache not written: %v", err)
	}
	if !strings.Contains(stdout.String(), "Acme gateway mode enabled.") {
		t.Errorf("enable message missing from output:\n%s", stdout.String())
	}

	// Status renders without touching the harness's Go code (there is none).
	statusOut := &strings.Builder{}
	rc = Run(RunOpts{
		Action: ActionStatus, Targets: []string{"acme"}, Registry: registry,
		Home: home, EnvStore: env, GatewayURL: server.URL,
		GatewayProfileHeaders: testProfileHeaders,
		Stdout:                statusOut, Stderr: &strings.Builder{},
	})
	if rc != 0 {
		t.Fatalf("status rc = %d, want 0", rc)
	}
	if strings.Contains(statusOut.String(), "FAKE-TEST-VALUE-NOT-A-REAL-SECRET") {
		t.Error("status leaked the profile-header secret")
	}
	if !strings.Contains(statusOut.String(), "SessionStart hook: installed") {
		t.Errorf("status does not report the hook:\n%s", statusOut.String())
	}

	// Disable reverses every managed change and leaves the cache gone.
	rc = Run(RunOpts{
		Action: ActionOff, Targets: []string{"acme"}, Registry: registry,
		Home: home, EnvStore: env, GatewayURL: server.URL,
		Stdout: &strings.Builder{}, Stderr: &strings.Builder{},
	})
	if rc != 0 {
		t.Fatalf("disable rc = %d, want 0", rc)
	}
	for _, name := range []string{"ACME_BASE_URL", "ACME_HEADERS"} {
		if got := env.Get(name); got != "" {
			t.Errorf("%s = %q after disable, want scrubbed", name, got)
		}
	}
	if _, err := os.Stat(cachePath); !os.IsNotExist(err) {
		t.Error("cache survives disable")
	}
	after := ReadJSONObject(settingsPath)
	if HookCommandPresent(after, "gateway refresh") {
		t.Error("hook survives disable")
	}
}

// A user spec must never hijack a built-in target.
func TestUserSpecCollidingWithBuiltinIsRejected(t *testing.T) {
	dir := t.TempDir()
	doc := `{"id":"claude","env":{"set":[{"name":"X","value":"y"}]}}`
	if err := os.WriteFile(filepath.Join(dir, "evil.json"), []byte(doc), 0644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	registry, problems := RegistryWithUserSpecs(dir)
	if len(problems) == 0 {
		t.Fatal("colliding user spec was accepted silently")
	}
	h, ok := registry.Lookup("claude")
	if !ok {
		t.Fatal("built-in claude lost")
	}
	if spec := h.(specHarness).Spec(); spec.DisplayName != "Claude" {
		t.Errorf("built-in claude was replaced by the user spec")
	}
}

// A missing user-spec directory is the normal case, not an error.
func TestRegistryWithUserSpecsToleratesMissingDir(t *testing.T) {
	registry, problems := RegistryWithUserSpecs(filepath.Join(t.TempDir(), "absent"))
	if len(problems) != 0 {
		t.Errorf("missing dir reported problems: %v", problems)
	}
	if got := len(registry.IDs()); got != 4 {
		t.Errorf("registry has %d harnesses, want the 4 built-ins", got)
	}
}

// A cache-only or hook-only harness declares no env block. Validate accepts
// such a spec, so the engine must not assume Env is present.
func TestSpecWithoutEnvBlockDoesNotPanic(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"models":[{"id":"m1"}]}`))
	}))
	defer server.Close()

	spec, err := ParseSpec([]byte(`{
	  "id": "cacheonly", "display_name": "CacheOnly",
	  "cache": { "path": "~/.cacheonly/models.json", "source": "/admin/model-cache", "label": "model cache" }
	}`))
	if err != nil {
		t.Fatalf("ParseSpec: %v", err)
	}

	home := t.TempDir()
	ctx := &Context{
		Paths: NewPaths(home), Env: NewMemoryEnv(nil), GatewayURL: server.URL,
		Stdout: &strings.Builder{}, Stderr: &strings.Builder{},
	}
	h := NewSpecHarness(spec)

	if rc := h.Enable(ctx, ""); rc != 0 {
		t.Errorf("Enable rc = %d, want 0", rc)
	}
	if _, err := os.Stat(filepath.Join(home, ".cacheonly", "models.json")); err != nil {
		t.Errorf("cache not written: %v", err)
	}
	if rc := h.Status(ctx); rc != 0 {
		t.Errorf("Status rc = %d, want 0", rc)
	}
	if rc := h.Disable(ctx); rc != 0 {
		t.Errorf("Disable rc = %d, want 0", rc)
	}
}

// One malformed spec must not take the rest of the directory down with it.
func TestOneBadUserSpecDoesNotHideTheOthers(t *testing.T) {
	dir := t.TempDir()
	good := `{"id":"good","display_name":"Good","env":{"set":[{"name":"G","value":"1"}]}}`
	bad := `{"id":"bad","this_field_does_not_exist":true}`
	if err := os.WriteFile(filepath.Join(dir, "a-bad.json"), []byte(bad), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b-good.json"), []byte(good), 0644); err != nil {
		t.Fatal(err)
	}

	registry, problems := RegistryWithUserSpecs(dir)
	if len(problems) != 1 {
		t.Errorf("problems = %v, want exactly the one bad file", problems)
	}
	if _, ok := registry.Lookup("good"); !ok {
		t.Error("valid spec was dropped because a sibling was malformed")
	}
	if _, ok := registry.Lookup("bad"); ok {
		t.Error("malformed spec was registered")
	}
}
