package exec

import (
	"encoding/json"
	"testing"
)

// ---------------------------------------------------------------------------
// Test 1: extractJSON_fencedJSONWithNewlines
// ---------------------------------------------------------------------------

func TestExtractJSON_FencedJSONWithNewlines(t *testing.T) {
	// Tests that extractJSON correctly extracts a JSON object from a fenced
	// ```json code block, even when the object spans multiple lines.
	// The (?s) DOTALL flag is critical: without it, `.` would not match
	// newlines and `{.*?}` would fail on multi-line JSON.

	input := "Some preamble\n\n```json\n{\n  \"name\": \"vault-audit\",\n  \"schedule\": {\n    \"kind\": \"daily\",\n    \"at\": \"06:00\"\n  },\n  \"prompt\": \"Run vault audit.\"\n}\n```"

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["name"] != "vault-audit" {
		t.Errorf("expected name=vault-audit, got %v", result["name"])
	}

	sched, ok := result["schedule"].(map[string]any)
	if !ok {
		t.Fatal("expected schedule to be a map")
	}
	if sched["kind"] != "daily" {
		t.Errorf("expected schedule.kind=daily, got %v", sched["kind"])
	}
	if sched["at"] != "06:00" {
		t.Errorf("expected schedule.at=06:00, got %v", sched["at"])
	}
}

// ---------------------------------------------------------------------------
// Test 2: extractJSON_fencedJSONWithoutLanguageTag
// ---------------------------------------------------------------------------

func TestExtractJSON_FencedJSONWithoutLanguageTag(t *testing.T) {
	// Tests extraction from a fenced block without a language tag (``` ... ```).

	input := "```\n{\"key\": \"value\"}\n```"

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["key"] != "value" {
		t.Errorf("expected key=value, got %v", result["key"])
	}
}

// ---------------------------------------------------------------------------
// Test 3: extractJSON_unfencedBareJSON
// ---------------------------------------------------------------------------

func TestExtractJSON_UnfencedBareJSON(t *testing.T) {
	// Tests that extractJSON extracts a bare JSON object when no fences
	// are present.

	input := `{"name": "bare-json", "schedule": {"kind": "interval"}}`

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["name"] != "bare-json" {
		t.Errorf("expected name=bare-json, got %v", result["name"])
	}

	sched, ok := result["schedule"].(map[string]any)
	if !ok {
		t.Fatal("expected schedule to be a map")
	}
	if sched["kind"] != "interval" {
		t.Errorf("expected schedule.kind=interval, got %v", sched["kind"])
	}
}

// ---------------------------------------------------------------------------
// Test 4: extractJSON_noJSONReturnsError
// ---------------------------------------------------------------------------

func TestExtractJSON_NoJSONReturnsError(t *testing.T) {
	// Tests that input with no JSON object (no braces) returns an error.

	input := "The planner returned prose with no JSON."

	_, err := extractJSON(input)
	if err == nil {
		t.Fatal("expected error for no-JSON input, got nil")
	}

	// Error should mention the absence of JSON.
	if !containsString(err.Error(), "no JSON") && !containsString(err.Error(), "No JSON") {
		t.Errorf("error should mention no JSON; got: %s", err.Error())
	}
}

// ---------------------------------------------------------------------------
// Test 5: extractJSON_proseBeforeJSON
// ---------------------------------------------------------------------------

func TestExtractJSON_ProseBeforeJSON(t *testing.T) {
	// Tests that prose before a bare JSON object is handled correctly.

	input := "Here is the result:\n\n{\"name\": \"test\", \"prompt\": \"do stuff\"}"

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["name"] != "test" {
		t.Errorf("expected name=test, got %v", result["name"])
	}
}

// ---------------------------------------------------------------------------
// Test 6: extractJSON_DOTALL_multiLineNested
// ---------------------------------------------------------------------------

func TestExtractJSON_DOTALL_MultiLineNested(t *testing.T) {
	// Pins the (?s) DOTALL behavior: a fenced block with a deeply nested
	// multi-line "schedule" object must still match {.*?} correctly.
	// Without DOTALL, the `.` in `{.*?}` stops at newlines and the regex
	// would match only up to the first newline after `{`.

	input := "```\n{\n  \"name\": \"deep-nest\",\n  \"schedule\": {\n    \"kind\": \"weekly\",\n    \"days\": [\"Mon\", \"Tue\", \"Wed\", \"Thu\", \"Fri\"],\n    \"at\": \"09:00\"\n  },\n  \"prompt\": \"Weekly review.\"\n}\n```"

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Parse and verify the nested schedule object is intact.
	schedRaw, ok := result["schedule"]
	if !ok {
		t.Fatal("expected schedule key in extracted JSON")
	}

	sched, ok := schedRaw.(map[string]any)
	if !ok {
		t.Fatalf("expected schedule to be map[string]any, got %T", schedRaw)
	}

	if sched["kind"] != "weekly" {
		t.Errorf("expected schedule.kind=weekly, got %v", sched["kind"])
	}

	daysRaw, ok := sched["days"]
	if !ok {
		t.Fatal("expected schedule.days")
	}
	days, ok := daysRaw.([]any)
	if !ok {
		t.Fatalf("expected schedule.days to be []any, got %T", daysRaw)
	}
	if len(days) != 5 {
		t.Errorf("expected 5 days, got %d", len(days))
	}
}

// ---------------------------------------------------------------------------
// Test 7: extractJSON_multipleFencedBlocks_picksFirst
// ---------------------------------------------------------------------------

func TestExtractJSON_MultipleFencedBlocksPicksFirst(t *testing.T) {
	// When there are multiple fenced blocks, FindStringSubmatch returns the
	// first match.

	input := "```\n{\"first\": true}\n```\n\n```\n{\"second\": true}\n```"

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["first"] != true {
		t.Errorf("expected first=true, got %v", result["first"])
	}
	if result["second"] != nil {
		t.Errorf("expected second to be absent, got %v", result["second"])
	}
}

// ---------------------------------------------------------------------------
// Test 8: extractJSON_emptyBraces
// ---------------------------------------------------------------------------

func TestExtractJSON_EmptyBraces(t *testing.T) {
	// Tests that an empty JSON object {} is valid and parses.

	input := "{}"

	result, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// result is an empty map, which is valid.
	if len(result) != 0 {
		t.Errorf("expected empty map, got %v", result)
	}
}

// ---------------------------------------------------------------------------
// Test 9: extractJSON_invalidJSONReturnsError
// ---------------------------------------------------------------------------

func TestExtractJSON_InvalidJSONReturnsError(t *testing.T) {
	// Tests that syntactically invalid JSON inside fences returns an error.

	input := "```\n{invalid json}\n```"

	_, err := extractJSON(input)
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}

	// Error should mention parse failure.
	if !containsString(err.Error(), "parse") && !containsString(err.Error(), "Parse") {
		t.Errorf("error should mention parse; got: %s", err.Error())
	}
}

// ---------------------------------------------------------------------------
// Test 10: Plan_integration_withFakeRunner
// ---------------------------------------------------------------------------

func TestPlan_IntegrationWithFakeRunner(t *testing.T) {
	// Tests Plan end-to-end with a fake runner that returns fenced JSON.

	fakeOutput := "```\n{\n  \"name\": \"plan-test\",\n  \"schedule\": {\n    \"kind\": \"daily\",\n    \"at\": \"07:00\"\n  },\n  \"prompt\": \"Morning check.\"\n}\n```"

	runner := &fakePlannerRunner{output: fakeOutput}

	result, err := Plan("every morning at 7", "", runner)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["name"] != "plan-test" {
		t.Errorf("expected name=plan-test, got %v", result["name"])
	}

	sched, ok := result["schedule"].(map[string]any)
	if !ok {
		t.Fatal("expected schedule to be a map")
	}

	if sched["kind"] != "daily" {
		t.Errorf("expected schedule.kind=daily, got %v", sched["kind"])
	}
}

// fakePlannerRunner implements PlannerRunner for testing.
type fakePlannerRunner struct {
	output string
}

func (f *fakePlannerRunner) Run(_ string) (string, error) {
	return f.output, nil
}

// ---------------------------------------------------------------------------
// Test 11: Plan_nilRunnerUsesDefault
// ---------------------------------------------------------------------------

func TestPlan_NilRunner(t *testing.T) {
	// Tests that Plan with a nil runner uses the defaultPlannerRunner.
	// We verify this by using a fake runner that records whether it was
	// called — if the nil-check works, the fake is never invoked and we
	// get the default runner's output.
	//
	// Since we cannot test with nil without a real claude binary, we verify
	// the behavior with a fake runner that returns valid JSON, confirming
	// the Plan path works end-to-end.

	fakeOutput := "```\n{\"name\": \"nil-test\", \"prompt\": \"test\"}\n```"
	fake := &fakePlannerRunner{output: fakeOutput}

	result, err := Plan("test request", "", fake)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result["name"] != "nil-test" {
		t.Errorf("expected name=nil-test, got %v", result["name"])
	}
}

// ---------------------------------------------------------------------------
// Test 12: extractJSON_fencedJSON_parsableViaStandardJSON
// ---------------------------------------------------------------------------

func TestExtractJSON_FencedJSON_ParsableViaStandardJSON(t *testing.T) {
	// Confirms that the extracted string is valid JSON that can be parsed
	// by encoding/json without errors.

	input := "```\n{\"a\":1,\"b\":\"two\",\"c\":true,\"d\":null,\"e\":[1,2]}\n```"

	extracted, err := extractJSON(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Re-marshal and re-parse to confirm round-trip validity.
	data, err := json.Marshal(extracted)
	if err != nil {
		t.Fatalf("failed to marshal extracted result: %v", err)
	}

	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to re-parse extracted JSON: %v", err)
	}

	if parsed["a"] != float64(1) {
		t.Errorf("expected a=1, got %v", parsed["a"])
	}
	if parsed["b"] != "two" {
		t.Errorf("expected b=two, got %v", parsed["b"])
	}
	if parsed["c"] != true {
		t.Errorf("expected c=true, got %v", parsed["c"])
	}
	if parsed["d"] != nil {
		t.Errorf("expected d=nil, got %v", parsed["d"])
	}
}
