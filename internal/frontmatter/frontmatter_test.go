package frontmatter

import (
	"strings"
	"testing"
)

func TestPlainScalars(t *testing.T) {
	doc, err := Parse("---\nname: demo\ndescription: \"quoted: yes\"\nversion: 1.2\n---\nbody\n")
	if err != nil {
		t.Fatal(err)
	}
	if doc.Flat["name"] != "demo" {
		t.Fatalf("name = %q", doc.Flat["name"])
	}
	if doc.Flat["description"] != "quoted: yes" {
		t.Fatalf("description = %q", doc.Flat["description"])
	}
	if doc.Flat["version"] != "1.2" {
		t.Fatalf("version = %q", doc.Flat["version"])
	}
}

// A block scalar must read as its text, never as its indicator ("<" / ">").
func TestFoldedBlockScalar(t *testing.T) {
	src := "---\nname: demo\ndescription: >-\n  Use this when the user\n  wants a deck.\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Flat["description"]; got != "Use this when the user wants a deck." {
		t.Fatalf("folded description = %q", got)
	}
}

func TestFoldedKeepsParagraphs(t *testing.T) {
	src := "---\ndescription: >\n  First paragraph.\n\n  Second paragraph.\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	want := "First paragraph.\nSecond paragraph.\n"
	if got := doc.Flat["description"]; got != want {
		t.Fatalf("description = %q, want %q", got, want)
	}
}

func TestLiteralBlockScalar(t *testing.T) {
	src := "---\nnotes: |\n  line one\n  line two\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	want := "line one\nline two\n"
	if got := doc.Flat["notes"]; got != want {
		t.Fatalf("notes = %q, want %q", got, want)
	}
}

func TestLiteralStrip(t *testing.T) {
	src := "---\nnotes: |-\n  a\n  b\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Flat["notes"]; got != "a\nb" {
		t.Fatalf("notes = %q", got)
	}
}

// Nested keys stay nested: they must not leak into the flat view or overwrite a
// top-level key of the same name.
func TestNestedMap(t *testing.T) {
	src := "---\nname: demo\nmetadata:\n  author: me\n  version: 2\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Flat["name"] != "demo" {
		t.Fatalf("name = %q", doc.Flat["name"])
	}
	if _, ok := doc.Flat["author"]; ok {
		t.Fatal("nested key leaked into the flat view")
	}
	meta, ok := doc.Tree["metadata"].(map[string]any)
	if !ok {
		t.Fatalf("metadata is %T", doc.Tree["metadata"])
	}
	if meta["author"] != "me" || meta["version"] != "2" {
		t.Fatalf("metadata = %#v", meta)
	}
}

func TestSequence(t *testing.T) {
	src := "---\ntags:\n  - alpha\n  - beta\nallowed-tools: [Read, Grep]\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := doc.Flat["tags"]; got != "alpha, beta" {
		t.Fatalf("tags = %q", got)
	}
	if got := doc.Flat["allowed-tools"]; got != "Read, Grep" {
		t.Fatalf("allowed-tools = %q", got)
	}
}

func TestSequenceOfMaps(t *testing.T) {
	src := "---\nsteps:\n  - name: a\n    run: b\n  - name: c\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	steps, ok := doc.Tree["steps"].([]any)
	if !ok || len(steps) != 2 {
		t.Fatalf("steps = %#v", doc.Tree["steps"])
	}
	first, ok := steps[0].(map[string]any)
	if !ok {
		t.Fatalf("first step is %T", steps[0])
	}
	if first["name"] != "a" || first["run"] != "b" {
		t.Fatalf("first step = %#v", first)
	}
}

func TestCommentAndBlank(t *testing.T) {
	src := "---\n# a comment\nname: demo   # trailing\n\nversion: 1\n---\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Flat["name"] != "demo" {
		t.Fatalf("name = %q", doc.Flat["name"])
	}
	if doc.Flat["version"] != "1" {
		t.Fatalf("version = %q", doc.Flat["version"])
	}
}

func TestCRLFAndBOM(t *testing.T) {
	src := "\ufeff---\r\nname: demo\r\ndescription: >-\r\n  folded\r\n  text\r\n---\r\n"
	doc, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Flat["description"] != "folded text" {
		t.Fatalf("description = %q", doc.Flat["description"])
	}
}

func TestErrors(t *testing.T) {
	cases := map[string]string{
		"no block":  "name: demo\n",
		"unclosed":  "---\nname: demo\n",
		"bad line":  "---\njust text\n---\n",
		"empty key": "---\n: value\n---\n",
	}
	for name, src := range cases {
		if _, err := Parse(src); err == nil {
			t.Fatalf("%s: expected an error", name)
		} else if !strings.Contains(err.Error(), "") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestEmptyBlock(t *testing.T) {
	doc, err := Parse("---\n---\nbody\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Tree) != 0 {
		t.Fatalf("tree = %#v", doc.Tree)
	}
}
