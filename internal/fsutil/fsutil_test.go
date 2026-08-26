package fsutil

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// ensure_dir — mirrors test_utils.py::test_ensure_dir_dry_run_does_not_create
// and test_ensure_dir_creates_directory
// ---------------------------------------------------------------------------

func TestEnsureDir_dryRun(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "should_not_exist")
	err := EnsureDir(target, true)
	if err != nil {
		t.Fatalf("EnsureDir(dryRun) returned err: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("dry-run should not create the directory")
	}
}

func TestEnsureDir_creates(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "new_dir", "nested")
	err := EnsureDir(target, false)
	if err != nil {
		t.Fatalf("EnsureDir error: %v", err)
	}
	if info, err := os.Stat(target); err != nil || !info.IsDir() {
		t.Fatal("directory was not created")
	}
}

// ---------------------------------------------------------------------------
// write_file — mirrors test_utils.py::test_write_file_dry_run_does_not_write
// and test_write_file_actually_writes
// ---------------------------------------------------------------------------

func TestWriteFile_dryRun(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "out.txt")
	err := WriteFile(target, "content", true)
	if err != nil {
		t.Fatalf("WriteFile(dryRun) returned err: %v", err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("dry-run should not write the file")
	}
}

func TestWriteFile_writes(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "out.txt")
	err := WriteFile(target, "hello world", false)
	if err != nil {
		t.Fatalf("WriteFile error: %v", err)
	}
	data, _ := os.ReadFile(target)
	if string(data) != "hello world" {
		t.Fatalf("expected 'hello world', got %q", string(data))
	}
}

// ---------------------------------------------------------------------------
// copy_file — mirrors test_utils.py::test_copy_file_missing_src_warns,
// test_copy_file_dry_run_does_not_copy, test_copy_file_actually_copies
// ---------------------------------------------------------------------------

func TestCopyFile_missingSrc(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "missing.txt")
	dst := filepath.Join(tmp, "dst.txt")

	// Capture output.
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	err := CopyFile(src, dst, false)
	if err != nil {
		t.Fatalf("CopyFile missing src returned err: %v", err)
	}

	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	output := string(out)

	if !strings.Contains(output, "[install] WARN") {
		t.Fatalf("expected warn message, got %q", output)
	}
	if !strings.Contains(strings.ToLower(output), "source not found") {
		t.Fatalf("expected 'source not found' in warning, got %q", output)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("dst should not exist when src is missing")
	}
}

func TestCopyFile_dryRun(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.txt")
	dst := filepath.Join(tmp, "dst.txt")
	_ = os.WriteFile(src, []byte("data"), 0o644)

	// Capture output.
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	err := CopyFile(src, dst, true)
	if err != nil {
		t.Fatalf("CopyFile(dryRun) returned err: %v", err)
	}

	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	output := string(out)

	if !strings.Contains(output, "[dry-run] copy") {
		t.Fatalf("expected dry-run output, got %q", output)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("dry-run should not copy the file")
	}
}

func TestCopyFile_copies(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src.txt")
	dst := filepath.Join(tmp, "dst.txt")
	_ = os.WriteFile(src, []byte("hello"), 0o644)

	err := CopyFile(src, dst, false)
	if err != nil {
		t.Fatalf("CopyFile error: %v", err)
	}
	data, _ := os.ReadFile(dst)
	if string(data) != "hello" {
		t.Fatalf("expected 'hello', got %q", string(data))
	}
}

// ---------------------------------------------------------------------------
// copy_tree — mirrors test_utils.py::test_copy_tree_missing_src_warns,
// test_copy_tree_dry_run_does_not_create, test_copy_tree_copies_recursively
// ---------------------------------------------------------------------------

func TestCopyTree_missingSrc(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "no_dir")
	dst := filepath.Join(tmp, "dst_dir")

	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	err := CopyTree(src, dst, false)
	if err != nil {
		t.Fatalf("CopyTree missing src returned err: %v", err)
	}

	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	output := string(out)

	if !strings.Contains(output, "[install] WARN") {
		t.Fatalf("expected warn message, got %q", output)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("dst should not exist when src is missing")
	}
}

func TestCopyTree_dryRun(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src_dir")
	dst := filepath.Join(tmp, "dst_dir")
	_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("aaa"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("bbb"), 0o644)

	// Capture output.
	old := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	err := CopyTree(src, dst, true)
	if err != nil {
		t.Fatalf("CopyTree(dryRun) returned err: %v", err)
	}

	_ = w.Close()
	os.Stdout = old
	out, _ := io.ReadAll(r)
	output := string(out)

	if !strings.Contains(output, "[dry-run]") {
		t.Fatalf("expected dry-run output, got %q", output)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("dry-run should not create the directory")
	}
}

func TestCopyTree_copiesRecursively(t *testing.T) {
	tmp := t.TempDir()
	src := filepath.Join(tmp, "src_dir")
	dst := filepath.Join(tmp, "dst_dir")
	_ = os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "a.txt"), []byte("aaa"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "sub", "b.txt"), []byte("bbb"), 0o644)

	err := CopyTree(src, dst, false)
	if err != nil {
		t.Fatalf("CopyTree error: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "a.txt")); string(data) != "aaa" {
		t.Fatalf("a.txt: expected 'aaa', got %q", string(data))
	}
	if data, _ := os.ReadFile(filepath.Join(dst, "sub", "b.txt")); string(data) != "bbb" {
		t.Fatalf("sub/b.txt: expected 'bbb', got %q", string(data))
	}
}

// ---------------------------------------------------------------------------
// root resolution — mirrors test_utils.py::test_resolve_dev_tools_root,
// test_resolve_repo_root, test_resolve_repo_root_standalone_layout,
// test_resolve_dev_tools_root_accepts_directory_anchor,
// test_find_dev_tools_root_walks_up_from_invocation_dir,
// test_find_dev_tools_root_returns_none_when_invocation_is_outside_repo
// ---------------------------------------------------------------------------

func TestResolveDevToolsRoot_fromFile(t *testing.T) {
	// Simulate: /workspace/dev-tools/bears-eat-beets/installer/asi.py
	tmp := t.TempDir()
	// Create the full path structure.
	asiPath := filepath.Join(tmp, "dev-tools", "bears-eat-beets", "installer", "asi.py")
	_ = os.MkdirAll(filepath.Dir(asiPath), 0o755)
	_ = os.WriteFile(asiPath, []byte("#!/usr/bin/env python"), 0o644)

	result := ResolveDevToolsRoot(asiPath)
	expected := filepath.Join(tmp, "dev-tools", "bears-eat-beets")
	if result != expected {
		t.Fatalf("expected %s, got %s", expected, result)
	}
}

func TestResolveRepoRoot_monorepo(t *testing.T) {
	// /workspace/dev-tools/bears-eat-beets/installer/asi.py
	// → should resolve to /workspace
	tmp := t.TempDir()
	asiPath := filepath.Join(tmp, "dev-tools", "bears-eat-beets", "installer", "asi.py")
	_ = os.MkdirAll(filepath.Dir(asiPath), 0o755)
	_ = os.WriteFile(asiPath, []byte("#!/usr/bin/env python"), 0o644)

	result := ResolveRepoRoot(asiPath)
	expected := tmp
	if result != expected {
		t.Fatalf("expected %s, got %s", expected, result)
	}
}

func TestResolveRepoRoot_standalone(t *testing.T) {
	// /workspace/bears-eat-beets/installer/asi.py
	// → should resolve to /workspace/bears-eat-beets
	tmp := t.TempDir()
	asiPath := filepath.Join(tmp, "bears-eat-beets", "installer", "asi.py")
	_ = os.MkdirAll(filepath.Dir(asiPath), 0o755)
	_ = os.WriteFile(asiPath, []byte("#!/usr/bin/env python"), 0o644)

	result := ResolveRepoRoot(asiPath)
	expected := filepath.Join(tmp, "bears-eat-beets")
	if result != expected {
		t.Fatalf("expected %s, got %s", expected, result)
	}
}

func TestResolveDevToolsRoot_directoryAnchor(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "bears-eat-beets")
	catalog := filepath.Join(root, "catalog")
	_ = os.MkdirAll(catalog, 0o755)
	_ = os.WriteFile(filepath.Join(catalog, "agents.json"), []byte("[]"), 0o644)
	_ = os.WriteFile(filepath.Join(catalog, "skills.json"), []byte("[]"), 0o644)

	result := ResolveDevToolsRoot(filepath.Join(root, "installer"))
	if result != root {
		t.Fatalf("expected %s, got %s", root, result)
	}
}

func TestFindDevToolsRoot_walksUp(t *testing.T) {
	tmp := t.TempDir()
	root := filepath.Join(tmp, "bears-eat-beets")
	nested := filepath.Join(root, "scripts", "nested")
	catalog := filepath.Join(root, "catalog")
	_ = os.MkdirAll(catalog, 0o755)
	_ = os.MkdirAll(nested, 0o755)
	_ = os.WriteFile(filepath.Join(catalog, "agents.json"), []byte("[]"), 0o644)
	_ = os.WriteFile(filepath.Join(catalog, "skills.json"), []byte("[]"), 0o644)

	found, ok := FindDevToolsRoot(nested)
	if !ok {
		t.Fatal("expected to find dev tools root")
	}
	if found != root {
		t.Fatalf("expected %s, got %s", root, found)
	}
}

func TestFindDevToolsRoot_returnsNone(t *testing.T) {
	tmp := t.TempDir()
	outside := filepath.Join(tmp, "outside")
	_ = os.MkdirAll(outside, 0o755)

	_, ok := FindDevToolsRoot(outside)
	if ok {
		t.Fatal("expected not to find dev tools root outside repo")
	}
}

func TestResolveTargetsRoot(t *testing.T) {
	root := "/workspace/dev-tools/bears-eat-beets"
	result := ResolveTargetsRoot(root)
	expected := filepath.Join(root, "targets")
	if result != expected {
		t.Fatalf("expected %s, got %s", expected, result)
	}
}

func TestResolveCatalogRoot(t *testing.T) {
	root := "/workspace/dev-tools/bears-eat-beets"
	result := ResolveCatalogRoot(root)
	expected := filepath.Join(root, "catalog")
	if result != expected {
		t.Fatalf("expected %s, got %s", expected, result)
	}
}
