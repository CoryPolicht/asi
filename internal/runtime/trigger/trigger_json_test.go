package trigger

import (
	"encoding/json"
	"testing"
	"time"
)

func TestToTrigger_IntervalFromJSON(t *testing.T) {
	// Simulate what happens in production: the schedule block comes from
	// JSON (store.Definition.Schedule json-decoded, LoadSettings
	// json.Unmarshal into map[string]any). encoding/json decodes every
	// number as float64, so this test must pass.
	jsonBytes := []byte(`{
		"kind": "interval",
		"interval_minutes": 15,
		"start_hour": 8,
		"end_hour": 20
	}`)

	var block map[string]any
	if err := json.Unmarshal(jsonBytes, &block); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}

	// Verify the values are float64 as expected.
	if _, ok := block["interval_minutes"].(float64); !ok {
		t.Fatal("expected interval_minutes to be float64 after JSON decode")
	}
	if _, ok := block["start_hour"].(float64); !ok {
		t.Fatal("expected start_hour to be float64 after JSON decode")
	}
	if _, ok := block["end_hour"].(float64); !ok {
		t.Fatal("expected end_hour to be float64 after JSON decode")
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}
	if sched == nil {
		t.Fatal("ToTrigger returned nil schedule")
	}

	// Verify it fires correctly.
	ref := time.Date(2026, 7, 11, 7, 0, 0, 0, time.UTC)
	next := sched.Next(ref)
	expected := time.Date(2026, 7, 11, 8, 0, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next = %v, want %v", next, expected)
	}
}

func TestAsInt(t *testing.T) {
	tests := []struct {
		name  string
		input any
		want  int
		ok    bool
	}{
		{"int 42", 42, 42, true},
		{"int64 42", int64(42), 42, true},
		{"float64 42.0", float64(42), 42, true},
		{"float64 42.5", float64(42.5), 0, false},
		{"json.Number 42", json.Number("42"), 42, true},
		{"json.Number 42.5", json.Number("42.5"), 0, false},
		{"string", "42", 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := asInt(tc.input)
			if ok != tc.ok {
				t.Errorf("asInt(%v) ok = %v, want %v", tc.input, ok, tc.ok)
			}
			if got != tc.want {
				t.Errorf("asInt(%v) = %d, want %d", tc.input, got, tc.want)
			}
		})
	}
}
