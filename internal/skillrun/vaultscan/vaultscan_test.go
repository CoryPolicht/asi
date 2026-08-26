package vaultscan

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseNoteAbsent(t *testing.T) {
	n := ParseNoteText("Just body")
	if n.FM != nil || n.Unterminated || n.Body != "Just body" {
		t.Fatalf("unexpected: %+v", n)
	}
}

func TestParseNoteUnterminated(t *testing.T) {
	text := "---\ntitle: x"
	n := ParseNoteText(text)
	if n.FM != nil || !n.Unterminated || n.Body != strings.TrimSpace(strings.TrimLeft(text, "\xef\xbb\xbf")) {
		t.Fatalf("unterminated not detected: %+v", n)
	}
}

func TestParseNoteBOMCRLF(t *testing.T) {
	bom := "\xef\xbb\xbf"
	crlf := bom + "---\ntitle: t\r\n---\r\nBody"
	lb := bom + "---\ntitle: t\n---\nBody"
	n1 := ParseNoteText(crlf)
	n2 := ParseNoteText(lb)
	if n1.FM["title"] != n2.FM["title"] || n1.Body != n2.Body {
		t.Fatalf("bom/crlf mismatch %v vs %v", n1, n2)
	}
}

func TestParseNoteCommentInList(t *testing.T) {
	text := "---\ntags:\n# comment\n- a\n- b\n---\nbody"
	n := ParseNoteText(text)
	list, ok := n.FM["tags"].([]any)
	if !ok || len(list) != 2 || list[0] != "a" || list[1] != "b" {
		t.Fatalf("comment broke list: %+v", n.FM)
	}
}

func TestParseNoteKeysLower(t *testing.T) {
	n := ParseNoteText("---\nStatus: done\n---\n")
	if n.FM["status"] != "done" {
		t.Fatalf("keys not lowercased")
	}
}

func TestParseNoteBareKey(t *testing.T) {
	n := ParseNoteText("---\nfoo:\n---\n")
	v, ok := n.FM["foo"]
	if !ok {
		t.Fatal("missing foo")
	}
	if _, ok := v.([]any); !ok {
		t.Fatalf("bare key not list")
	}
}

func TestParseNoteKeyNull(t *testing.T) {
	n := ParseNoteText("---\nfoo: null\n---\n")
	if n.FM["foo"] != nil {
		t.Fatalf("null not nil")
	}
}

func TestParseNoteNumericString(t *testing.T) {
	n := ParseNoteText("---\ncreated: 2026\n---\n")
	if n.FM["created"] != "2026" {
		t.Fatalf("numeric coerced: %v", n.FM["created"])
	}
}

func TestParseNoteQuotedScalar(t *testing.T) {
	n := ParseNoteText("---\nname: \"  keep  \"\n---\n")
	if n.FM["name"] != "  keep  " {
		t.Fatalf("quotes not stripped correctly: %v", n.FM["name"])
	}
}

func TestParseNoteFlowList(t *testing.T) {
	n := ParseNoteText("---\ntags: [a, b]\n---\n")
	list, ok := n.FM["tags"].([]any)
	if !ok || len(list) != 2 || list[0] != "a" || list[1] != "b" {
		t.Fatalf("flow list: %+v", n.FM)
	}
}

func TestParseNoteIndentedNested(t *testing.T) {
	n := ParseNoteText("---\nowner: me\n  nested: x\n---\n")
	if _, ok := n.FM["nested"]; ok {
		t.Fatalf("indented line not skipped")
	}
	if n.FM["owner"] != "me" {
		t.Fatalf("owner missing")
	}
}

func TestAsString(t *testing.T) {
	if AsString(nil) != "" {
		t.Fatalf("nil")
	}
	if AsString("a") != "a" {
		t.Fatalf("string")
	}
	if AsString([]any{"a", "b"}) != "a" {
		t.Fatalf("list")
	}
	if AsString([]any{}) != "" {
		t.Fatalf("empty list")
	}
	if AsString(42) != "42" {
		t.Fatalf("int")
	}
}

func TestScalarString(t *testing.T) {
	if ScalarString("x") != "x" {
		t.Fatal("scalar")
	}
	if ScalarString([]any{"b"}) != "" {
		t.Fatal("list strict")
	}
	if ScalarString(nil) != "" {
		t.Fatal("nil")
	}
}

func TestAsStringList(t *testing.T) {
	if len(AsStringList("solo")) != 1 || AsStringList("solo")[0] != "solo" {
		t.Fatal("solo")
	}
	out := AsStringList([]any{"a", "", nil, "b"})
	if len(out) != 2 || out[0] != "a" || out[1] != "b" {
		t.Fatalf("list filter: %v", out)
	}
	if len(AsStringList(42)) != 0 {
		t.Fatal("non-string/list")
	}
}

func TestTagList(t *testing.T) {
	if !equalSlices(TagList("cli, self-update"), []string{"cli", "self-update"}) {
		t.Fatalf("comma string")
	}
	if !equalSlices(TagList([]any{"cli", "self-update"}), []string{"cli", "self-update"}) {
		t.Fatalf("list")
	}
	if !equalSlices(TagList([]any{"cli, ci", "x"}), []string{"cli", "ci", "x"}) {
		t.Fatalf("mixed")
	}
}

func TestIsEmpty(t *testing.T) {
	if !IsEmpty(nil) || !IsEmpty("") || !IsEmpty([]any{}) {
		t.Fatal("empty true")
	}
	if IsEmpty("x") || IsEmpty([]any{"x"}) || IsEmpty(0) {
		t.Fatal("empty false")
	}
}

func TestCoerceStatus(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{"in-progress", "in-progress"},
		{"done", "done"},
		{nil, "unknown"},
		{[]any{}, "unknown"},
		{[]any{"in-progress"}, "in-progress"},
		{[]any{"done", "review"}, "done"},
		{42, "42"},
		{"", "unknown"},
	}
	for _, c := range cases {
		if got := CoerceStatus(c.v); got != c.want {
			t.Fatalf("CoerceStatus(%v) = %q want %q", c.v, got, c.want)
		}
	}
}

func TestTokenize(t *testing.T) {
	toks := Tokenize("Hello WORLD 123 _-!")
	if !equalSlices(toks, []string{"123", "hello", "world"}) {
		t.Fatalf("tokenize: %v", toks)
	}
}

func TestJaccard(t *testing.T) {
	if Jaccard([]string{}, []string{}) != 1.0 {
		t.Fatal("empty empty")
	}
	if Jaccard([]string{"a"}, []string{"b"}) != 0.0 {
		t.Fatal("disjoint")
	}
	if Jaccard([]string{"a", "b"}, []string{"b", "c"}) != 1.0/3.0 {
		t.Fatal("partial")
	}
}

func TestContainment(t *testing.T) {
	if Containment([]string{}, []string{}) != 0.0 {
		t.Fatal("empty bag")
	}
	if Containment([]string{"a", "b"}, []string{"a", "b", "c"}) != 2.0/3.0 {
		t.Fatal("partial")
	}
	if Containment([]string{"a", "b"}, []string{"a", "b"}) != 1.0 {
		t.Fatal("full")
	}
}

func TestResolveWikilink(t *testing.T) {
	stems := map[string]bool{"MyNote": true, "Folder/Name": false}
	if !ResolveWikilink("[[MyNote]]", stems) {
		t.Fatal("plain")
	}
	if !ResolveWikilink("[[MyNote|Display]]", stems) {
		t.Fatal("pipe")
	}
	if ResolveWikilink("[[Other]]", stems) {
		t.Fatal("miss")
	}
	// Folder path
	stems2 := map[string]bool{"Name": true}
	if !ResolveWikilink("[[Folder/Name]]", stems2) {
		t.Fatal("folder slash")
	}
}

func TestAllMarkdownStems(t *testing.T) {
	dir := t.TempDir()
	_ = os.Mkdir(filepath.Join(dir, ".dot"), 0755)
	_ = os.WriteFile(filepath.Join(dir, ".dot", "a.md"), []byte(""), 0644)
	_ = os.Mkdir(filepath.Join(dir, "Archive"), 0755)
	_ = os.WriteFile(filepath.Join(dir, "Archive", "b.md"), []byte(""), 0644)
	_ = os.WriteFile(filepath.Join(dir, "c.MD"), []byte(""), 0644) // case-sensitive
	_ = os.WriteFile(filepath.Join(dir, "d.md"), []byte(""), 0644)
	stems := AllMarkdownStems(dir)
	if stems["a"] || !stems["b"] || !stems["d"] {
		t.Fatalf("stems: %v", stems)
	}
}

func TestScanWorkDir(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, "Tasks", "Work")
	_ = os.MkdirAll(work, 0755)
	_ = os.WriteFile(filepath.Join(work, "b.md"), []byte("---\n---\n"), 0644)
	_ = os.WriteFile(filepath.Join(work, "a.md"), []byte(""), 0644)
	_ = os.Mkdir(filepath.Join(work, "sub"), 0755)
	files, dirs, err := ScanWorkDir(root)
	if err != nil || len(files) != 2 || files[0].Name != "a.md" || files[1].Name != "b.md" || len(dirs) != 1 || dirs[0] != "sub" {
		t.Fatalf("scan: %v %v %v", files, dirs, err)
	}
}

func TestScanWorkDirMissing(t *testing.T) {
	files, dirs, err := ScanWorkDir("/nonexistent")
	if files != nil || dirs != nil || err != nil {
		t.Fatalf("missing should be nil,nil,nil")
	}
}

func TestEmitJSONEscape(t *testing.T) {
	var buf bytes.Buffer
	v := map[string]string{"a": "<&>"}
	if err := EmitJSON(&buf, v); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	var m map[string]string
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("invalid json")
	}
	if m["a"] != "<&>" || !contains(out, "<&>") {
		t.Fatalf("escape html: %s", out)
	}
	if !contains(out, "\n  \"a\"") {
		t.Fatalf("indent missing")
	}
}

func equalSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
func contains(s, sub string) bool {
	return bytes.Contains([]byte(s), []byte(sub))
}
