package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/frontmatter"
)

// A description is user input and used to be pasted into the header verbatim,
// so "\n---\nname: evil" re-declared the frontmatter. The skill then had a
// header whose name disagreed with its folder, which every tool rejected at
// bind time.
func TestSkillNewEscapesDescription(t *testing.T) {
	e, repo := testEngine(t)
	evil := "harmless\n---\nname: evil\ndescription: hijacked"
	if _, err := e.SkillNew("innocent", evil); err != nil {
		t.Fatalf("SkillNew: %v", err)
	}

	doc, err := frontmatter.ParseFile(filepath.Join(repo, "innocent", "SKILL.md"))
	if err != nil {
		t.Fatalf("header is not parseable: %v", err)
	}
	if got := doc.Flat["name"]; got != "innocent" {
		t.Fatalf("name was hijacked: %q", got)
	}
	if got := doc.Flat["description"]; got != evil {
		t.Fatalf("description lost its text: %q", got)
	}

	// The point of the fix: an adapter with nameMustMatchDir can bind it.
	toolDir := filepath.Join(t.TempDir(), "tool-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeToolAdapter(t, "t1", toolDir)
	p, warns, err := e.BindPlan("innocent", "t1")
	if err != nil {
		t.Fatalf("bind plan rejected the header: %v", err)
	}
	if len(warns) != 0 {
		t.Fatalf("unexpected warnings: %v", warns)
	}
	if _, _, err := e.BindApply(p.ID); err != nil {
		t.Fatalf("bind apply: %v", err)
	}
}

// Multi-line descriptions are common ("Use this when the user wants...\n...").
// They must be written as a readable block and keep their line breaks.
func TestSkillNewMultiLineDescription(t *testing.T) {
	e, repo := testEngine(t)
	desc := "Use this when the user wants a deck.\nAlso handles notes."
	if _, err := e.SkillNew("deck", desc); err != nil {
		t.Fatalf("SkillNew: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(repo, "deck", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "description: |") {
		t.Fatalf("multi-line description was not written as a block:\n%s", raw)
	}
	doc, err := frontmatter.Parse(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Flat["description"] != desc {
		t.Fatalf("description = %q", doc.Flat["description"])
	}
}

// Names that would break the header or the filesystem are refused before any
// directory is created.
func TestSkillNewRejectsBadNames(t *testing.T) {
	e, repo := testEngine(t)
	for _, name := range []string{"", ".", "..", "a/b", `a\b`, "a:b", "a*b", "a\nb", ".hidden", "bad."} {
		if _, err := e.SkillNew(name, "d"); err == nil {
			t.Fatalf("name %q was accepted", name)
		}
	}
	entries, err := os.ReadDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, en := range entries {
		if en.Name() == ".skillm" {
			continue
		}
		t.Fatalf("a rejected name still created %q", en.Name())
	}
}
