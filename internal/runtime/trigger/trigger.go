// Package trigger converts schedule definition blocks into cron.Schedule
// values from github.com/robfig/cron/v3.
//
// Schedule block shapes:
//
//	{"kind": "daily", "at": "HH:MM"}
//	{"kind": "interval", "interval_minutes": N, "start_hour": H, "end_hour": H}
//	{"kind": "weekly", "at": "HH:MM", "days": ["Mon", "Tue", ...]}
package trigger

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// asInt converts a value from a json-decoded map[string]any to int.
// encoding/json decodes every JSON number as float64, so we must accept
// float64 (and int/int64 for completeness) and reject non-integral floats.
func asInt(v any) (int, bool) {
	switch val := v.(type) {
	case int:
		return val, true
	case int64:
		return int(val), true
	case float64:
		if val != float64(int(val)) {
			return 0, false
		}
		return int(val), true
	case json.Number:
		i, err := val.Int64()
		if err != nil {
			return 0, false
		}
		return int(i), true
	default:
		return 0, false
	}
}

// dayMap maps 3-letter and full day names to lowercase APScheduler-style
// abbreviations.
var dayMap = map[string]string{
	"mon": "mon", "monday": "mon",
	"tue": "tue", "tuesday": "tue",
	"wed": "wed", "wednesday": "wed",
	"thu": "thu", "thursday": "thu",
	"fri": "fri", "friday": "fri",
	"sat": "sat", "saturday": "sat",
	"sun": "sun", "sunday": "sun",
}

var atRe = regexp.MustCompile(`^(\d{1,2}):(\d{2})$`)

// toTrigger converts a schedule definition block to a cron.Schedule.
//
// The scheduleBlock must have a "kind" field ("daily", "interval", or
// "weekly") and additional fields depending on the kind.
func ToTrigger(scheduleBlock map[string]any) (cron.Schedule, error) {
	kindRaw, ok := scheduleBlock["kind"]
	if !ok {
		return nil, fmt.Errorf("trigger: schedule block missing 'kind' field")
	}
	kind := strings.TrimSpace(fmt.Sprintf("%v", kindRaw))
	if kind == "" {
		return nil, fmt.Errorf("trigger: schedule block missing 'kind' field")
	}
	kind = strings.ToLower(kind)

	switch kind {
	case "daily":
		return toDaily(scheduleBlock)
	case "interval":
		return toInterval(scheduleBlock)
	case "weekly":
		return toWeekly(scheduleBlock)
	default:
		return nil, fmt.Errorf("trigger: unknown schedule kind %q; expected 'daily', 'interval', or 'weekly'", kind)
	}
}

func toDaily(block map[string]any) (cron.Schedule, error) {
	atRaw, ok := block["at"]
	if !ok {
		return nil, fmt.Errorf("trigger: daily schedule block missing 'at' field (expected 'HH:MM')")
	}
	atStr := fmt.Sprintf("%v", atRaw)
	matches := atRe.FindStringSubmatch(strings.TrimSpace(atStr))
	if matches == nil {
		return nil, fmt.Errorf("trigger: invalid 'at' format %q: expected 'HH:MM' (integer hour and minute)", atStr)
	}

	hour, err := strconv.Atoi(matches[1])
	if err != nil {
		return nil, fmt.Errorf("trigger: invalid 'at' format %q: expected 'HH:MM' (integer hour and minute)", atStr)
	}
	minute, err := strconv.Atoi(matches[2])
	if err != nil {
		return nil, fmt.Errorf("trigger: invalid 'at' format %q: expected 'HH:MM' (integer hour and minute)", atStr)
	}

	spec := fmt.Sprintf("%d %d * * *", minute, hour)
	return cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(spec)
}

func toInterval(block map[string]any) (cron.Schedule, error) {
	intervalRaw, ok := block["interval_minutes"]
	if !ok {
		return nil, fmt.Errorf("trigger: interval schedule block missing 'interval_minutes'")
	}
	intervalMinutes, ok := asInt(intervalRaw)
	if !ok {
		return nil, fmt.Errorf("trigger: interval_minutes must be a positive integer, got %v", intervalRaw)
	}
	if intervalMinutes <= 0 {
		return nil, fmt.Errorf("trigger: interval_minutes must be a positive integer, got %d", intervalMinutes)
	}
	// Guard: robfig/cron rejects a minute-step > 59.
	// Only relevant for non-60-divisible intervals (minute-step path).
	if intervalMinutes%60 != 0 && intervalMinutes > 59 {
		return nil, fmt.Errorf("trigger: interval_minutes (%d) must be <= 59 when not divisible by 60 (robfig/cron minute-step limit)", intervalMinutes)
	}

	startRaw, ok1 := block["start_hour"]
	endRaw, ok2 := block["end_hour"]
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("trigger: interval schedule block missing 'start_hour' or 'end_hour'")
	}
	startHour, ok1 := asInt(startRaw)
	endHour, ok2 := asInt(endRaw)
	if !ok1 || !ok2 {
		return nil, fmt.Errorf("trigger: interval start_hour/end_hour must be integers, got %v/%v", startRaw, endRaw)
	}
	if startHour >= endHour {
		return nil, fmt.Errorf("trigger: start_hour (%d) must be less than end_hour (%d)", startHour, endHour)
	}

	var spec string
	if intervalMinutes%60 == 0 {
		// Divides evenly into 60: use hour-step.
		hourStep := intervalMinutes / 60
		// Go cron uses exclusive end bounds, so endHour - 1.
		spec = fmt.Sprintf("0 %d-%d/%d * * *", startHour, endHour-1, hourStep)
	} else {
		// Use minute-step with hour range.
		spec = fmt.Sprintf("*/%d %d-%d * * *", intervalMinutes, startHour, endHour-1)
	}
	return cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(spec)
}

func toWeekly(block map[string]any) (cron.Schedule, error) {
	atRaw, ok := block["at"]
	if !ok {
		return nil, fmt.Errorf("trigger: weekly schedule block missing 'at' field (expected 'HH:MM')")
	}
	atStr := fmt.Sprintf("%v", atRaw)
	matches := atRe.FindStringSubmatch(strings.TrimSpace(atStr))
	if matches == nil {
		return nil, fmt.Errorf("trigger: invalid 'at' format %q: expected 'HH:MM' (integer hour and minute)", atStr)
	}

	hour, err := strconv.Atoi(matches[1])
	if err != nil {
		return nil, fmt.Errorf("trigger: invalid 'at' format %q: expected 'HH:MM' (integer hour and minute)", atStr)
	}
	minute, err := strconv.Atoi(matches[2])
	if err != nil {
		return nil, fmt.Errorf("trigger: invalid 'at' format %q: expected 'HH:MM' (integer hour and minute)", atStr)
	}

	daysRaw, ok := block["days"]
	if !ok {
		return nil, fmt.Errorf("trigger: weekly schedule block missing 'days' field")
	}
	days, ok := daysRaw.([]any)
	if !ok {
		return nil, fmt.Errorf("trigger: days must be a list of day names")
	}

	var dow []time.Weekday
	for _, d := range days {
		dStr := strings.TrimSpace(fmt.Sprintf("%v", d))
		key := strings.ToLower(dStr)
		abbr, ok := dayMap[key]
		if !ok {
			return nil, fmt.Errorf("trigger: unknown day name %q; expected one of %v", dStr, sortedDayNames())
		}
		dow = append(dow, dayToTime(abbr))
	}

	// Build day-of-week string for cron spec.
	dowStr := make([]string, len(dow))
	for i, d := range dow {
		dowStr[i] = d.String()[:3]
	}

	spec := fmt.Sprintf("%d %d * * %s", minute, hour, strings.Join(dowStr, ","))
	return cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow).Parse(spec)
}

func dayToTime(s string) time.Weekday {
	switch s {
	case "mon":
		return time.Monday
	case "tue":
		return time.Tuesday
	case "wed":
		return time.Wednesday
	case "thu":
		return time.Thursday
	case "fri":
		return time.Friday
	case "sat":
		return time.Saturday
	case "sun":
		return time.Sunday
	default:
		return time.Sunday
	}
}

func sortedDayNames() []string {
	names := make([]string, 0, 7)
	for n := range dayMap {
		if len(n) == 3 {
			names = append(names, n)
		}
	}
	// Simple sort.
	for i := 0; i < len(names); i++ {
		for j := i + 1; j < len(names); j++ {
			if names[i] > names[j] {
				names[i], names[j] = names[j], names[i]
			}
		}
	}
	return names
}
