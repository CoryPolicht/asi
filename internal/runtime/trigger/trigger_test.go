package trigger

import (
	"testing"
	"time"
)

func TestToTrigger_Daily(t *testing.T) {
	block := map[string]any{
		"kind": "daily",
		"at":   "08:30",
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	// Next fire from midnight should be 08:30 same day.
	ref := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
	next := sched.Next(ref)
	expected := time.Date(2026, 7, 11, 8, 30, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next = %v, want %v", next, expected)
	}

	// Next fire from after 08:30 should be 08:30 next day.
	ref2 := time.Date(2026, 7, 11, 8, 31, 0, 0, time.UTC)
	next2 := sched.Next(ref2)
	expected2 := time.Date(2026, 7, 12, 8, 30, 0, 0, time.UTC)
	if next2 != expected2 {
		t.Errorf("Next from after fire = %v, want %v", next2, expected2)
	}
}

func TestToTrigger_DailyMidnight(t *testing.T) {
	block := map[string]any{
		"kind": "daily",
		"at":   "00:00",
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	ref := time.Date(2026, 7, 10, 23, 59, 59, 0, time.UTC)
	next := sched.Next(ref)
	expected := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next = %v, want %v", next, expected)
	}
}

func TestToTrigger_Daily2359(t *testing.T) {
	block := map[string]any{
		"kind": "daily",
		"at":   "23:59",
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	ref := time.Date(2026, 7, 11, 23, 58, 0, 0, time.UTC)
	next := sched.Next(ref)
	expected := time.Date(2026, 7, 11, 23, 59, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next = %v, want %v", next, expected)
	}
}

func TestToTrigger_Weekly(t *testing.T) {
	block := map[string]any{
		"kind": "weekly",
		"at":   "10:00",
		"days": []any{"Monday", "Wednesday", "Friday"},
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	// Saturday 2026-07-11 should skip to Monday 2026-07-13.
	sat := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
	next := sched.Next(sat)
	mon := time.Date(2026, 7, 13, 10, 0, 0, 0, time.UTC)
	if next != mon {
		t.Errorf("Next from Saturday = %v, want %v", next, mon)
	}

	// Sunday should also skip to Monday.
	sun := time.Date(2026, 7, 12, 0, 0, 0, 0, time.UTC)
	next = sched.Next(sun)
	if next != mon {
		t.Errorf("Next from Sunday = %v, want %v", next, mon)
	}

	// Wednesday should fire at 10:00 same day.
	wed := time.Date(2026, 7, 8, 9, 59, 0, 0, time.UTC)
	next = sched.Next(wed)
	expected := time.Date(2026, 7, 8, 10, 0, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next from Wednesday = %v, want %v", next, expected)
	}
}

func TestToTrigger_WeeklyShortDayNames(t *testing.T) {
	block := map[string]any{
		"kind": "weekly",
		"at":   "10:00",
		"days": []any{"Mon", "Wed", "Fri"},
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	// Should behave identically to full day names.
	sat := time.Date(2026, 7, 11, 0, 0, 0, 0, time.UTC)
	next := sched.Next(sat)
	mon := time.Date(2026, 7, 13, 10, 0, 0, 0, time.UTC)
	if next != mon {
		t.Errorf("Next from Saturday = %v, want %v", next, mon)
	}
}

func TestToTrigger_Interval60(t *testing.T) {
	block := map[string]any{
		"kind":             "interval",
		"interval_minutes": 60,
		"start_hour":       9,
		"end_hour":         17,
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	// Before the window: should fire at start_hour.
	ref := time.Date(2026, 7, 11, 8, 0, 0, 0, time.UTC)
	next := sched.Next(ref)
	expected := time.Date(2026, 7, 11, 9, 0, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next = %v, want %v", next, expected)
	}

	// After 9:00, should fire at 10:00.
	ref2 := time.Date(2026, 7, 11, 9, 1, 0, 0, time.UTC)
	next2 := sched.Next(ref2)
	expected2 := time.Date(2026, 7, 11, 10, 0, 0, 0, time.UTC)
	if next2 != expected2 {
		t.Errorf("Next = %v, want %v", next2, expected2)
	}

	// Last fire should be at 16:00 (end_hour - 1 = 16).
	ref3 := time.Date(2026, 7, 11, 16, 1, 0, 0, time.UTC)
	next3 := sched.Next(ref3)
	// Should skip to next day's 9:00.
	expected3 := time.Date(2026, 7, 12, 9, 0, 0, 0, time.UTC)
	if next3 != expected3 {
		t.Errorf("Next = %v, want %v", next3, expected3)
	}
}

func TestToTrigger_Interval30(t *testing.T) {
	block := map[string]any{
		"kind":             "interval",
		"interval_minutes": 30,
		"start_hour":       8,
		"end_hour":         17,
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	// Before the window: should fire at start_hour:00.
	ref := time.Date(2026, 7, 11, 7, 0, 0, 0, time.UTC)
	next := sched.Next(ref)
	expected := time.Date(2026, 7, 11, 8, 0, 0, 0, time.UTC)
	if next != expected {
		t.Errorf("Next = %v, want %v", next, expected)
	}

	// Should fire at 8:30.
	ref2 := time.Date(2026, 7, 11, 8, 1, 0, 0, time.UTC)
	next2 := sched.Next(ref2)
	expected2 := time.Date(2026, 7, 11, 8, 30, 0, 0, time.UTC)
	if next2 != expected2 {
		t.Errorf("Next = %v, want %v", next2, expected2)
	}

	// Should fire at 9:00.
	ref3 := time.Date(2026, 7, 11, 8, 31, 0, 0, time.UTC)
	next3 := sched.Next(ref3)
	expected3 := time.Date(2026, 7, 11, 9, 0, 0, 0, time.UTC)
	if next3 != expected3 {
		t.Errorf("Next = %v, want %v", next3, expected3)
	}

	// Last fire should be at 16:30 (end_hour - 1 = 16, so last minute within range).
	ref4 := time.Date(2026, 7, 11, 16, 31, 0, 0, time.UTC)
	next4 := sched.Next(ref4)
	// Should skip to next day's 8:00.
	expected4 := time.Date(2026, 7, 12, 8, 0, 0, 0, time.UTC)
	if next4 != expected4 {
		t.Errorf("Next = %v, want %v", next4, expected4)
	}
}

func TestToTrigger_Interval120(t *testing.T) {
	block := map[string]any{
		"kind":             "interval",
		"interval_minutes": 120,
		"start_hour":       8,
		"end_hour":         21,
	}

	sched, err := ToTrigger(block)
	if err != nil {
		t.Fatalf("ToTrigger: %v", err)
	}

	// Should fire at 8:00, 10:00, 12:00, 14:00, 16:00, 18:00, 20:00,
	// then wrap to the next day (wrap behavior is asserted separately above) —
	// so collection is bounded to day one.
	ref := time.Date(2026, 7, 11, 7, 0, 0, 0, time.UTC)
	endOfDay := time.Date(2026, 7, 11, 23, 59, 59, 0, time.UTC)
	fires := make([]time.Time, 0, 10)
	for i := 0; i < 10; i++ {
		next := sched.Next(ref)
		if next.IsZero() || next.Before(ref) || next.After(endOfDay) {
			break
		}
		fires = append(fires, next)
		ref = next.Add(time.Minute)
	}

	expectedFires := []time.Time{
		time.Date(2026, 7, 11, 8, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 11, 10, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 11, 12, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 11, 14, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 11, 16, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 11, 18, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 11, 20, 0, 0, 0, time.UTC),
	}

	if len(fires) != len(expectedFires) {
		t.Fatalf("got %d fires, want %d: %v", len(fires), len(expectedFires), fires)
	}
	for i, want := range expectedFires {
		if fires[i] != want {
			t.Errorf("fire[%d] = %v, want %v", i, fires[i], want)
		}
	}
}

func TestToTrigger_UnknownKind(t *testing.T) {
	_, err := ToTrigger(map[string]any{"kind": "monthly"})
	if err == nil {
		t.Fatal("expected error for unknown kind")
	}
}

func TestToTrigger_MissingKind(t *testing.T) {
	_, err := ToTrigger(map[string]any{"at": "08:00"})
	if err == nil {
		t.Fatal("expected error for missing kind")
	}
}

func TestToTrigger_DailyMissingAt(t *testing.T) {
	_, err := ToTrigger(map[string]any{"kind": "daily"})
	if err == nil {
		t.Fatal("expected error for missing at")
	}
}

func TestToTrigger_IntervalMissingIntervalMinutes(t *testing.T) {
	_, err := ToTrigger(map[string]any{
		"kind":       "interval",
		"start_hour": 9,
		"end_hour":   17,
	})
	if err == nil {
		t.Fatal("expected error for missing interval_minutes")
	}
}

func TestToTrigger_WeeklyMissingDays(t *testing.T) {
	_, err := ToTrigger(map[string]any{
		"kind": "weekly",
		"at":   "10:00",
	})
	if err == nil {
		t.Fatal("expected error for missing days")
	}
}

func TestToTrigger_WeeklyMissingAt(t *testing.T) {
	_, err := ToTrigger(map[string]any{
		"kind": "weekly",
		"days": []any{"Mon"},
	})
	if err == nil {
		t.Fatal("expected error for missing at")
	}
}

func TestToTrigger_IntervalInvalidStartHour(t *testing.T) {
	_, err := ToTrigger(map[string]any{
		"kind":             "interval",
		"interval_minutes": 30,
		"start_hour":       17,
		"end_hour":         9,
	})
	if err == nil {
		t.Fatal("expected error for start_hour >= end_hour")
	}
}

func TestToTrigger_IntervalEqualHours(t *testing.T) {
	_, err := ToTrigger(map[string]any{
		"kind":             "interval",
		"interval_minutes": 30,
		"start_hour":       17,
		"end_hour":         17,
	})
	if err == nil {
		t.Fatal("expected error for start_hour == end_hour")
	}
}

func TestToTrigger_IntervalNonPositiveInterval(t *testing.T) {
	_, err := ToTrigger(map[string]any{
		"kind":             "interval",
		"interval_minutes": 0,
		"start_hour":       9,
		"end_hour":         17,
	})
	if err == nil {
		t.Fatal("expected error for interval_minutes == 0")
	}

	_, err = ToTrigger(map[string]any{
		"kind":             "interval",
		"interval_minutes": -5,
		"start_hour":       9,
		"end_hour":         17,
	})
	if err == nil {
		t.Fatal("expected error for negative interval_minutes")
	}
}

func TestToTrigger_DailyNonIntegerAt(t *testing.T) {
	_, err := ToTrigger(map[string]any{"kind": "daily", "at": "ab:cd"})
	if err == nil {
		t.Fatal("expected error for non-integer at")
	}
}

func TestToTrigger_DailyBadFormat(t *testing.T) {
	_, err := ToTrigger(map[string]any{"kind": "daily", "at": "8:30.5"})
	if err == nil {
		t.Fatal("expected error for non-integer minute")
	}
}
