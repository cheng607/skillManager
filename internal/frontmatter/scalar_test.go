package frontmatter

import (
	"strings"
	"testing"
)

// The whole point of Scalar is that Parse(Scalar(v)) == Clean(v). Every nasty
// value that used to be able to break out of the header is in this table.
func TestScalarRoundTrip(t *testing.T) {
	cases := []string{
		"plain text",
		"Uses punctuation: dashes - and colons",
		"true", "false", "null", "~", "yes", "no", "on", "off",
		"123", "1.5", "-3", "0x10",
		"- starts with a dash",
		"? question",
		": colon first",
		"#hash first",
		"|pipe", ">gt", "@at", "`tick", "%pct",
		"trailing colon:",
		"inline # comment",
		"quote \" inside",
		"back\\slash",
		"tab\there",
		"  leading spaces",
		"trailing spaces  ",
		"中文描述，带标点。",
		"emoji 🎉 ok",
		"line one\nline two",
		"line one\nline two\n",
		"line one\nline two\n\n",
		"multi\n\nblank\n\nlines",
		"evil\n---\nname: pwned\ndescription: hijacked",
		"evil\n  ---\nname: pwned",
		"\nleading newline",
		"---",
		"...",
	}
	for _, in := range cases {
		text := "---\nname: demo\ndescription: " + Scalar(in) + "\n---\n\n# demo\n"
		doc, err := Parse(text)
		if err != nil {
			t.Fatalf("Parse(%q) failed: %v\nheader:\n%s", in, err, text)
		}
		if got := doc.Flat["name"]; got != "demo" {
			t.Fatalf("name was rewritten to %q by desc %q\nheader:\n%s", got, in, text)
		}
		if got := doc.Flat["description"]; got != Clean(in) {
			t.Fatalf("description round trip failed\n in: %q\nout: %q\nheader:\n%s", Clean(in), got, text)
		}
	}
}

func TestScalarEmpty(t *testing.T) {
	text := "---\ndescription: " + Scalar("") + "\n---\n"
	doc, err := Parse(text)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Flat["description"] != "" {
		t.Fatalf("empty value read back as %q", doc.Flat["description"])
	}
}

// A multi-line description should stay readable instead of becoming one long
// escaped line.
func TestScalarMultiLineUsesBlock(t *testing.T) {
	got := Scalar("first line\nsecond line")
	if !strings.HasPrefix(got, "|") {
		t.Fatalf("multi-line value should use a block scalar, got %q", got)
	}
	if !strings.Contains(got, "\n  second line") {
		t.Fatalf("block body is not indented: %q", got)
	}
}

// Values that a literal block cannot carry safely fall back to quoting.
func TestScalarFallsBackToQuotes(t *testing.T) {
	for _, in := range []string{"a\n---\nb", "a \nb", "trailing\n  "} {
		got := Scalar(in)
		if !strings.HasPrefix(got, `"`) {
			t.Fatalf("%q should be quoted, got %q", in, got)
		}
	}
}

// A "---" line inside an indented block must not close the header.
func TestSplitBlockIgnoresIndentedDelimiter(t *testing.T) {
	text := "---\nname: demo\ndescription: |-\n  first\n  ---\n  third\n---\nbody\n"
	doc, err := Parse(text)
	if err != nil {
		t.Fatalf("indented --- closed the block: %v", err)
	}
	if doc.Flat["description"] != "first\n---\nthird" {
		t.Fatalf("unexpected body: %q", doc.Flat["description"])
	}
}

func TestCleanStripsControlChars(t *testing.T) {
	if got := Clean("a\r\nb\x00c\x7f"); got != "a\nb c " {
		t.Fatalf("Clean = %q", got)
	}
	if got := Clean("keep\ttab"); got != "keep\ttab" {
		t.Fatalf("tab was dropped: %q", got)
	}
}
