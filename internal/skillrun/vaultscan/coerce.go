package vaultscan

import (
	"fmt"
	"strings"
)

// AsString converts a frontmatter value to string.
// nil→"", string→s, non-empty []any→AsString(elem0), other→fmt.Sprint.
func AsString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	if list, ok := v.([]any); ok {
		if len(list) > 0 {
			return AsString(list[0])
		}
		return ""
	}
	return fmt.Sprint(v)
}

// ScalarString returns the string only for string values; everything else yields "".
func ScalarString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// AsStringList converts a value to a slice of strings.
// nil→[], non-empty string→[s], []any→AsString per elem dropping empties, other→[].
func AsStringList(v any) []string {
	if v == nil {
		return []string{}
	}
	if s, ok := v.(string); ok && s != "" {
		return []string{s}
	}
	if list, ok := v.([]any); ok {
		out := make([]string, 0, len(list))
		for _, e := range list {
			s := AsString(e)
			if s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return []string{}
}

// TagList splits each string item on "," and flattens, trimming and dropping empties.
func TagList(v any) []string {
	raw := AsStringList(v)
	seen := make([]string, 0, len(raw)*2)
	for _, item := range raw {
		parts := strings.Split(item, ",")
		for _, p := range parts {
			s := strings.TrimSpace(p)
			if s != "" {
				seen = append(seen, s)
			}
		}
	}
	return seen
}

// IsEmpty reports true for nil, "", empty []any; false otherwise.
func IsEmpty(v any) bool {
	if v == nil {
		return true
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s) == ""
	}
	if list, ok := v.([]any); ok {
		return len(list) == 0
	}
	return false
}

// CoerceStatus reproduces audit.py _coerce_status semantics.
func CoerceStatus(v any) string {
	if v == nil {
		return "unknown"
	}
	if list, ok := v.([]any); ok {
		if len(list) == 0 {
			return "unknown"
		}
		return AsString(list[0])
	}
	if s, ok := v.(string); ok {
		if s == "" {
			return "unknown"
		}
		return s
	}
	return fmt.Sprint(v)
}
