// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package gateway

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// recordingHarness is a Harness that records what the dispatcher asked of it,
// so Run's routing can be tested without touching the real four.
type recordingHarness struct {
	id      string
	aliases []string
	calls   *[]string
	rc      int
}

func (h recordingHarness) ID() string        { return h.id }
func (h recordingHarness) Aliases() []string { return h.aliases }

func (h recordingHarness) record(action, model string) int {
	*h.calls = append(*h.calls, h.id+":"+action+":"+model)
	return h.rc
}

func (h recordingHarness) Enable(_ *Context, model string) int { return h.record("on", model) }
func (h recordingHarness) Disable(_ *Context) int              { return h.record("off", "") }
func (h recordingHarness) Status(_ *Context) int               { return h.record("status", "") }
func (h recordingHarness) Refresh(_ *Context) int              { return h.record("refresh", "") }

// Run must dispatch every action to the harness the registry resolves, in
// registration order, passing --model through to Enable only.
func TestRunDispatchesEachActionToRegisteredHarness(t *testing.T) {
	cases := []struct {
		action TargetAction
		want   string
	}{
		{ActionOn, "alpha:on:m1"},
		{ActionOff, "alpha:off:"},
		{ActionStatus, "alpha:status:"},
		{ActionRefresh, "alpha:refresh:"},
	}
	for _, tc := range cases {
		var calls []string
		reg := NewRegistry()
		reg.MustRegister(recordingHarness{id: "alpha", calls: &calls})

		rc := Run(RunOpts{
			Action:   tc.action,
			Model:    "m1",
			Targets:  []string{"alpha"},
			Registry: reg,
			Stdout:   &bytes.Buffer{},
			Stderr:   &bytes.Buffer{},
		})

		if rc != 0 {
			t.Errorf("action %q: rc = %d, want 0", tc.action, rc)
		}
		if fmt.Sprint(calls) != "["+tc.want+"]" {
			t.Errorf("action %q: calls = %v, want [%s]", tc.action, calls, tc.want)
		}
	}
}

// An empty target selection acts on every registered harness, in registration
// order — the registry is the only place that order is defined.
func TestRunDefaultsToEveryRegisteredHarnessInOrder(t *testing.T) {
	var calls []string
	reg := NewRegistry()
	reg.MustRegister(recordingHarness{id: "alpha", calls: &calls})
	reg.MustRegister(recordingHarness{id: "beta", calls: &calls})

	rc := Run(RunOpts{
		Action:   ActionStatus,
		Registry: reg,
		Stdout:   &bytes.Buffer{},
		Stderr:   &bytes.Buffer{},
	})

	if rc != 0 {
		t.Fatalf("rc = %d, want 0", rc)
	}
	if fmt.Sprint(calls) != "[alpha:status: beta:status:]" {
		t.Errorf("calls = %v, want [alpha:status: beta:status:]", calls)
	}
}

// A failing target must not stop the remaining targets, and its exit code
// must survive to the caller.
func TestRunContinuesPastFailingTargetAndReportsCode(t *testing.T) {
	var calls []string
	reg := NewRegistry()
	reg.MustRegister(recordingHarness{id: "alpha", calls: &calls, rc: 1})
	reg.MustRegister(recordingHarness{id: "beta", calls: &calls})

	rc := Run(RunOpts{
		Action:   ActionOn,
		Registry: reg,
		Stdout:   &bytes.Buffer{},
		Stderr:   &bytes.Buffer{},
	})

	if rc != 1 {
		t.Errorf("rc = %d, want 1 (failing target's code)", rc)
	}
	if len(calls) != 2 {
		t.Errorf("calls = %v, want both harnesses invoked", calls)
	}
}

// An unregistered target is a usage error, and the message names what IS
// registered rather than a hardcoded list.
func TestRunRejectsUnknownTargetAndListsRegistered(t *testing.T) {
	stderr := &bytes.Buffer{}
	reg := NewRegistry()
	reg.MustRegister(recordingHarness{id: "alpha"})

	rc := Run(RunOpts{
		Action:   ActionOn,
		Targets:  []string{"nope"},
		Registry: reg,
		Stdout:   &bytes.Buffer{},
		Stderr:   stderr,
	})

	if rc != 2 {
		t.Errorf("rc = %d, want 2", rc)
	}
	if !bytes.Contains(stderr.Bytes(), []byte("alpha")) {
		t.Errorf("error does not name the registered harness: %q", stderr.String())
	}
}

// Registering a harness is the ONLY step needed to make it reachable: no
// target table, alias map, or handler switchboard to update alongside.
func TestRegisterMakesHarnessReachableByIDAndAlias(t *testing.T) {
	var calls []string
	reg := NewRegistry()
	reg.MustRegister(recordingHarness{id: "alpha", aliases: []string{"a1", "a2"}, calls: &calls})

	for _, name := range []string{"alpha", "a1", "A2"} {
		if _, ok := reg.Lookup(name); !ok {
			t.Errorf("Lookup(%q) failed", name)
		}
	}
	got, err := reg.Normalize("a1,A2,alpha")
	if err != nil {
		t.Fatalf("Normalize: %v", err)
	}
	if fmt.Sprint(got) != "[alpha]" {
		t.Errorf("Normalize deduped to %v, want [alpha]", got)
	}
}

// A duplicate ID or a contested alias is a wiring mistake and must be caught
// at registration, not silently resolved at dispatch.
func TestRegisterRejectsDuplicateIDAndContestedAlias(t *testing.T) {
	reg := NewRegistry()
	reg.MustRegister(recordingHarness{id: "alpha", aliases: []string{"a1"}})

	if err := reg.Register(recordingHarness{id: "alpha"}); err == nil {
		t.Error("duplicate ID accepted")
	}
	if err := reg.Register(recordingHarness{id: "beta", aliases: []string{"a1"}}); err == nil {
		t.Error("contested alias accepted")
	}
	if err := reg.Register(recordingHarness{id: "gamma", aliases: []string{"alpha"}}); err == nil {
		t.Error("alias shadowing an existing ID accepted")
	}
}

// The built-in four must all be registered, with the aliases the CLI documents.
func TestDefaultRegistryCoversDocumentedTargetsAndAliases(t *testing.T) {
	reg := DefaultRegistry()
	if got := fmt.Sprint(reg.IDs()); got != "[claude codex antigravity copilot]" {
		t.Fatalf("IDs() = %s, want [claude codex antigravity copilot]", got)
	}
	for alias, want := range map[string]string{
		"anthropic": "claude", "claude-code": "claude",
		"openai": "codex", "codex-cli": "codex",
		"gemini": "antigravity", "google": "antigravity", "gemini-cli": "antigravity",
		"github-copilot": "copilot",
	} {
		h, ok := reg.Lookup(alias)
		if !ok {
			t.Errorf("alias %q does not resolve", alias)
			continue
		}
		if h.ID() != want {
			t.Errorf("alias %q resolved to %q, want %q", alias, h.ID(), want)
		}
	}
}

// Antigravity keeps no local model cache, so refresh is a documented no-op
// rather than an error.
func TestAntigravityRefreshIsANoOp(t *testing.T) {
	stdout := &bytes.Buffer{}

	rc := Run(RunOpts{
		Action:  ActionRefresh,
		Targets: []string{"antigravity"},
		Stdout:  stdout,
		Stderr:  &bytes.Buffer{},
	})

	if rc != 0 {
		t.Fatalf("expected rc 0 for Antigravity refresh, got %d", rc)
	}
	if !strings.Contains(stdout.String(), "no ASI-managed model cache") {
		t.Fatalf("expected Antigravity refresh no-op message, got %q", stdout.String())
	}
}

func TestNormalizeTargetsIncludesCopilotByDefault(t *testing.T) {
	targets, err := NormalizeTargets("")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude", "codex", "antigravity", "copilot"}
	if fmt.Sprint(targets) != fmt.Sprint(want) {
		t.Fatalf("targets = %v, want %v", targets, want)
	}
}

func TestNormalizeTargetsAcceptsGitHubCopilotAlias(t *testing.T) {
	targets, err := NormalizeTargets("github-copilot,copilot")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(targets) != "[copilot]" {
		t.Fatalf("targets = %v, want [copilot]", targets)
	}
}
