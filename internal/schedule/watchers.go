package schedule

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/corypolicht/asi/internal/msg"
)

// watcherOptionalRe matches {{key|default}} placeholders.
var watcherOptionalRe = regexp.MustCompile(`\{\{\s*([^}|]+?)\s*\|\s*([^}]*?)\s*\}\}`)

// watcherRequiredRe matches {{key}} placeholders (no default).
var watcherRequiredRe = regexp.MustCompile(`\{\{\s*([^}|]+?)\s*\}\}`)

// watcherQuotedOptionalRe matches a JSON string value whose ENTIRE content
// is a {{key|default}} placeholder, e.g. `"interval_seconds": "{{interval_seconds|300}}"`.
// Capturing the surrounding quotes lets RenderTemplate decide, per
// placeholder, whether the field is string- or numeric/bool-typed — based
// on the template's own default literal, not a blind scan of the rendered
// JSON. Placeholders embedded inside a longer string (e.g. an
// on_fire_prompt sentence) don't match this and fall through to
// watcherOptionalRe unchanged.
var watcherQuotedOptionalRe = regexp.MustCompile(`"\{\{\s*([^}|]+?)\s*\|\s*([^}]*?)\s*\}\}"`)

// watcherQuotedRequiredRe is the required-placeholder counterpart of
// watcherQuotedOptionalRe. Required placeholders have no default to infer
// a type from, so they are always treated as string-typed.
var watcherQuotedRequiredRe = regexp.MustCompile(`"\{\{\s*([^}|]+?)\s*\}\}"`)

// jsonNumberRe matches a bare JSON number literal (int or float).
var jsonNumberRe = regexp.MustCompile(`^-?\d+(\.\d+)?$`)

func isJSONNumberLiteral(s string) bool {
	return jsonNumberRe.MatchString(s)
}

func isJSONBoolLiteral(s string) bool {
	return s == "true" || s == "false"
}

// WatcherDefinition represents a watcher config loaded from catalog.
type WatcherDefinition map[string]any

// WatcherAsset is a manifest-shaped asset dict returned by InstallWatchers.
type WatcherAsset struct {
	Type         string `json:"type"`
	ID           string `json:"id"`
	Path         string `json:"path"`
	TemplateHash string `json:"template_hash"`
}

// RenderTemplate renders a {{var|default}} template string.
//
// * {{key|default}} — replace with vars[key] if present, else default.
// * {{key}} (no default) — replace with vars[key]; raises if key absent.
func RenderTemplate(templateStr string, vars map[string]string) (string, error) {
	// First pass: quoted optional placeholders that are the ENTIRE content
	// of a JSON string value, e.g. `"port": "{{port|8765}}"`. The
	// placeholder's default literal declares the field's type: a numeric
	// or bool default (e.g. "300", "true") unquotes the substituted value;
	// any other default (e.g. "api-health-check") keeps it quoted as a
	// JSON string, regardless of what the caller supplies for it. This is
	// what keeps a numeric-looking override for a string-typed field (e.g.
	// name="12345") from being corrupted into a bare JSON number.
	res := watcherQuotedOptionalRe.ReplaceAllStringFunc(templateStr, func(match string) string {
		groups := watcherQuotedOptionalRe.FindStringSubmatch(match)
		k, d := strings.TrimSpace(groups[1]), strings.TrimSpace(groups[2])
		val := d
		if v, ok := vars[k]; ok {
			val = v
		}
		if (isJSONNumberLiteral(d) && isJSONNumberLiteral(val)) || (isJSONBoolLiteral(d) && isJSONBoolLiteral(val)) {
			return val
		}
		return `"` + val + `"`
	})

	// Second pass: quoted required placeholders, e.g. `"url": "{{url}}"}`.
	// No default is available to infer a type from, so these are always
	// string-typed.
	var missing []string
	res = watcherQuotedRequiredRe.ReplaceAllStringFunc(res, func(match string) string {
		groups := watcherQuotedRequiredRe.FindStringSubmatch(match)
		k := strings.TrimSpace(groups[1])
		if v, ok := vars[k]; ok {
			return `"` + v + `"`
		}
		// Special-case keys that are safe to leave unrendered.
		if k == "status" || k == "path" || k == "event" {
			return match
		}
		missing = append(missing, k)
		return match
	})

	// Third pass: optional variables {{key|default}} embedded inside a
	// larger string (e.g. an on_fire_prompt sentence) — plain text
	// substitution, no type conversion is possible here.
	res = watcherOptionalRe.ReplaceAllStringFunc(res, func(match string) string {
		inner := match[2 : len(match)-2] // strip {{ and }}
		parts := strings.SplitN(inner, "|", 2)
		if len(parts) != 2 {
			return match
		}
		k := strings.TrimSpace(parts[0])
		d := strings.TrimSpace(parts[1])
		if v, ok := vars[k]; ok {
			return v
		}
		return d
	})

	// Fourth pass: required variables {{key}} embedded inside a larger
	// string.
	res = watcherRequiredRe.ReplaceAllStringFunc(res, func(match string) string {
		inner := match[2 : len(match)-2]
		k := strings.TrimSpace(inner)
		if v, ok := vars[k]; ok {
			return v
		}
		// Special-case keys that are safe to leave unrendered.
		if k == "status" || k == "path" || k == "event" {
			return match
		}
		missing = append(missing, k)
		return match
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("schedule: missing required variable: %q", missing[0])
	}

	return res, nil
}

// LoadWatcherTemplate loads and parses catalog/watchers/<watcherID>.json.
func LoadWatcherTemplate(catalogRoot, watcherID string) (WatcherDefinition, error) {
	path := filepath.Join(catalogRoot, "watchers", watcherID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("schedule: watcher config not found: %s", path)
		}
		return nil, fmt.Errorf("schedule: read %s: %w", path, err)
	}

	var def WatcherDefinition
	if err := json.Unmarshal(data, &def); err != nil {
		return nil, fmt.Errorf("schedule: parse %s: %w", path, err)
	}
	return def, nil
}

// InstallWatchers renders each watcher template and writes to the store
// directory. Idempotent: unchanged content is not rewritten.
func InstallWatchers(catalogRoot, storeDir string, watcherIDs []string, vars map[string]string, dryRun bool) ([]WatcherAsset, error) {
	if len(watcherIDs) == 0 {
		return nil, nil
	}

	if !dryRun {
		if err := os.MkdirAll(storeDir, 0o755); err != nil {
			return nil, fmt.Errorf("schedule: mkdir %s: %w", storeDir, err)
		}
	}

	var installed []WatcherAsset

	for _, wid := range watcherIDs {
		tpl, err := LoadWatcherTemplate(catalogRoot, wid)
		if err != nil {
			msg.Warn(fmt.Sprintf("watcher config not found in catalog: %q", wid))
			continue
		}

		tplStr, err := json.MarshalIndent(tpl, "", "  ")
		if err != nil {
			msg.Warn(fmt.Sprintf("watcher %s: marshal template: %v", wid, err))
			continue
		}

		rendered, err := RenderTemplate(string(tplStr), vars)
		if err != nil {
			msg.Warn(fmt.Sprintf("watcher %s: render: %v", wid, err))
			continue
		}

		// Resolve the output filename from the rendered name field.
		nameObj := tpl["name"]
		var filename string
		if n, ok := nameObj.(string); ok {
			renderedName, err := RenderTemplate(n, vars)
			if err != nil {
				renderedName = wid // fallback
			}
			filename = renderedName + ".json"
		} else {
			filename = wid + ".json"
		}

		templateHash := "sha256:" + fmt.Sprintf("%x", sha256.Sum256([]byte(rendered)))

		var existing string
		if !dryRun {
			existingData, err := os.ReadFile(filepath.Join(storeDir, filename))
			if err == nil {
				existing = string(existingData)
			}
		}

		if existing != "" && existing == rendered {
			msg.Info(fmt.Sprintf("watcher [%s] %s -> %s (up to date)", wid, wid, filepath.Join(storeDir, filename)))
		} else if dryRun {
			msg.Info(fmt.Sprintf("[dry-run] watcher [%s] %s -> %s", wid, wid, filepath.Join(storeDir, filename)))
		} else {
			if err := os.WriteFile(filepath.Join(storeDir, filename), []byte(rendered), 0o644); err != nil {
				msg.Warn(fmt.Sprintf("watcher %s: write %s: %v", wid, filename, err))
				continue
			}
			msg.Info(fmt.Sprintf("watcher [%s] %s -> %s", wid, wid, filepath.Join(storeDir, filename)))
		}

		installed = append(installed, WatcherAsset{
			Type:         "watcher",
			ID:           wid,
			Path:         filepath.Join(storeDir, filename),
			TemplateHash: templateHash,
		})
	}

	return installed, nil
}

// UninstallWatcherFiles removes watcher files whose template_hash matches a
// claim. On drift (file modified since install), the file is skipped with a
// warning unless force is true.
func UninstallWatcherFiles(storeDir string, claims []WatcherAsset, dryRun, force bool) ([]string, error) {
	if len(claims) == 0 {
		return nil, nil
	}

	var removed []string

	for _, claim := range claims {
		if claim.Type != "watcher" {
			continue
		}

		path := claim.Path
		info, err := os.Stat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			msg.Warn(fmt.Sprintf("watcher: stat %s: %v", path, err))
			continue
		}
		if info.IsDir() {
			continue
		}

		content, err := os.ReadFile(path)
		if err != nil {
			msg.Warn(fmt.Sprintf("watcher: read %s: %v", path, err))
			continue
		}

		actualHash := "sha256:" + fmt.Sprintf("%x", sha256.Sum256(content))
		expectedHash := claim.TemplateHash

		if expectedHash != "" && actualHash != expectedHash {
			if force {
				msg.Warn(fmt.Sprintf("watcher drift (forced): %q was edited; removing anyway", filepath.Base(path)))
			} else {
				msg.Warn(fmt.Sprintf("watcher drift: %q was edited since install; skipping (use --force to remove)", filepath.Base(path)))
				continue
			}
		}

		if dryRun {
			msg.Info(fmt.Sprintf("[dry-run] remove watcher %s", path))
		} else {
			if err := os.Remove(path); err != nil {
				msg.Warn(fmt.Sprintf("watcher: remove %s: %v", path, err))
				continue
			}
			msg.Info(fmt.Sprintf("removed watcher %s", path))
		}

		removed = append(removed, filepath.Base(path))
	}

	return removed, nil
}
