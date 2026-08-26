// Copyright 2026. All rights reserved.
// Use of this source code is governed by a MIT-style
// license that can be found in the LICENSE file.

package config

import (
	"path/filepath"
	"testing"
)

func TestLinkDocsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	cfg := Default()
	cfg.LinkDocs = LinkDocsConfig{
		DevRoot:          "/dev",
		VaultPath:        "/dev/obsidian-sync",
		OutputDir:        "repo-docs",
		Extensions:       []string{".md", ".txt"},
		IncludeCodesight: true,
		SkipRepos:        []string{"llama.cpp", "_archive"},
	}
	if _, err := Save(cfg, path); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.LinkDocs.DevRoot != "/dev" || got.LinkDocs.VaultPath != "/dev/obsidian-sync" {
		t.Errorf("paths not persisted: %+v", got.LinkDocs)
	}
	if got.LinkDocs.OutputDir != "repo-docs" || !got.LinkDocs.IncludeCodesight {
		t.Errorf("output_dir/include_codesight not persisted: %+v", got.LinkDocs)
	}
	// Regression: extensions was missing from the serialized link_docs block, so
	// any subsequent `asi config set-*` silently wiped a configured value.
	if len(got.LinkDocs.Extensions) != 2 || got.LinkDocs.Extensions[0] != ".md" {
		t.Errorf("extensions not persisted: %+v", got.LinkDocs.Extensions)
	}
	if len(got.LinkDocs.SkipRepos) != 2 || got.LinkDocs.SkipRepos[1] != "_archive" {
		t.Errorf("skip_repos not persisted: %+v", got.LinkDocs.SkipRepos)
	}
}

func TestLinkDocsSurvivesUnrelatedSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")

	cfg := Default()
	cfg.LinkDocs.Extensions = []string{".md"}
	cfg.LinkDocs.SkipRepos = []string{"llama.cpp"}
	if _, err := Save(cfg, path); err != nil {
		t.Fatalf("Save: %v", err)
	}

	if _, err := SetRemoteBranch("dev", path); err != nil {
		t.Fatalf("SetRemoteBranch: %v", err)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(got.LinkDocs.Extensions) != 1 || got.LinkDocs.Extensions[0] != ".md" {
		t.Errorf("extensions lost across an unrelated save: %+v", got.LinkDocs.Extensions)
	}
	if len(got.LinkDocs.SkipRepos) != 1 {
		t.Errorf("skip_repos lost across an unrelated save: %+v", got.LinkDocs.SkipRepos)
	}
}
