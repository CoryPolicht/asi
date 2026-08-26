package vaultscan

import (
	"regexp"
	"sort"
	"strings"
)

var tokenRE = regexp.MustCompile("[a-z0-9]+")

// Tokenize extracts lowercased [a-z0-9]+ runs, dedupes and sorts.
func Tokenize(text string) []string {
	lower := strings.ToLower(text)
	matches := tokenRE.FindAllString(lower, -1)
	set := make(map[string]struct{}, len(matches))
	for _, m := range matches {
		set[m] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Jaccard returns |A∩B|/|A∪B| with pinned quirk Jaccard(∅,∅)=1.0.
func Jaccard(a, b []string) float64 {
	if len(a) == 0 && len(b) == 0 {
		return 1.0
	}
	setA := setFromSorted(a)
	setB := setFromSorted(b)
	inter := 0
	union := make(map[string]struct{})
	for k := range setA {
		union[k] = struct{}{}
	}
	for k := range setB {
		if _, ok := setA[k]; ok {
			inter++
		}
		union[k] = struct{}{}
	}
	if len(union) == 0 {
		return 0.0
	}
	return float64(inter) / float64(len(union))
}

// Containment returns |task∩bag|/len(bag); 0 when bag empty.
func Containment(task, bag []string) float64 {
	if len(bag) == 0 {
		return 0.0
	}
	setTask := setFromSorted(task)
	setBag := setFromSorted(bag)
	inter := 0
	for k := range setBag {
		if _, ok := setTask[k]; ok {
			inter++
		}
	}
	return float64(inter) / float64(len(bag))
}

func setFromSorted(list []string) map[string]struct{} {
	m := make(map[string]struct{}, len(list))
	for _, s := range list {
		m[s] = struct{}{}
	}
	return m
}
