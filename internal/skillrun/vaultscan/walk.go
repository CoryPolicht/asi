package vaultscan

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// WorkFile describes a markdown file under Tasks/Work.
type WorkFile struct {
	Name string // "task.md"
	Path string // absolute
	Note Note
}

// AllMarkdownStems walks vaultRoot recursively, skips dirs starting with ".",
// and returns a map of every .md stem (filename without suffix).
func AllMarkdownStems(vaultRoot string) map[string]bool {
	stems := make(map[string]bool)
	_ = filepath.WalkDir(vaultRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// skip subtree on error, continue
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".md") {
			stem := strings.TrimSuffix(d.Name(), ".md")
			stems[stem] = true
		}
		return nil
	})
	return stems
}

// ResolveWikilink checks if a wikilink resolves to a known stem (case-sensitive).
// It strips [[ ]], takes the part before '|', then the part after the last '/'.
func ResolveWikilink(link string, stems map[string]bool) bool {
	s := strings.TrimSpace(link)
	s = strings.TrimPrefix(s, "[[")
	s = strings.TrimSuffix(s, "]]")
	if idx := strings.Index(s, "|"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	return stems[s]
}

// ScanWorkDir lists *.md files directly under <vault>/Tasks/Work (non-recursive)
// and immediate subdirectories, sorted by name. Missing Tasks/Work → (nil,nil,nil).
func ScanWorkDir(vaultRoot string) (files []WorkFile, subdirs []string, err error) {
	dir := filepath.Join(vaultRoot, "Tasks", "Work")
	info, e := os.Stat(dir)
	if e != nil {
		return nil, nil, nil
	}
	if !info.IsDir() {
		return nil, nil, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	var fileNames []string
	var dirNames []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			dirNames = append(dirNames, name)
		} else if strings.HasSuffix(name, ".md") {
			fileNames = append(fileNames, name)
		}
	}
	sort.Strings(fileNames)
	sort.Strings(dirNames)
	// Parse files, silently skip unreadable ones.
	var out []WorkFile
	for _, name := range fileNames {
		path := filepath.Join(dir, name)
		note, err := ParseNoteFile(path)
		if err != nil {
			continue
		}
		out = append(out, WorkFile{Name: name, Path: path, Note: note})
	}
	return out, dirNames, nil
}
