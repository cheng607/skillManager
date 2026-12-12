package hash

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestContentHashIgnoresVolatileFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "SKILL.md"), "# skill\n")
	write(t, filepath.Join(dir, "references", "guide.md"), "guide\n")
	write(t, filepath.Join(dir, "BUILD_INFO.json"), `{"refresh_date":"2026-12-07"}`)

	withIgnore, err := ContentHash(dir, []string{"BUILD_INFO.json"})
	if err != nil {
		t.Fatal(err)
	}
	clean := t.TempDir()
	write(t, filepath.Join(clean, "SKILL.md"), "# skill\n")
	write(t, filepath.Join(clean, "references", "guide.md"), "guide\n")
	want, err := ContentHash(clean, nil)
	if err != nil {
		t.Fatal(err)
	}
	if withIgnore != want {
		t.Fatalf("volatile file changed fingerprint: %s != %s", withIgnore, want)
	}
	all, err := ContentHash(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if all == want {
		t.Fatal("volatile file should change the raw fingerprint")
	}
}

func TestContentHashIsDeterministicAndOrderIndependent(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()
	for _, d := range []string{a, b} {
		write(t, filepath.Join(d, "z.txt"), "z")
		write(t, filepath.Join(d, "a.txt"), "a")
	}
	ha, err := ContentHash(a, nil)
	if err != nil {
		t.Fatal(err)
	}
	hb, err := ContentHash(b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ha != hb {
		t.Fatalf("creation order leaked into hash: %s != %s", ha, hb)
	}
	write(t, filepath.Join(b, "a.txt"), "changed")
	hc, _ := ContentHash(b, nil)
	if hc == ha {
		t.Fatal("content change did not alter fingerprint")
	}
}

func TestContentHashRejectsMissingDirectory(t *testing.T) {
	if _, err := ContentHash(filepath.Join(t.TempDir(), "absent"), nil); err == nil {
		t.Fatal("expected an error for a missing directory")
	}
}

// Tree is what 收编's diff compares against. It must describe exactly the files
// ContentHash digests — a second traversal with its own ignore rules would
// happily report "内容相同" while the hash disagrees.
func TestTreeIsTheBasisOfContentHash(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "SKILL.md"), "# skill\n")
	write(t, filepath.Join(dir, "references", "a.md"), "a\n")
	write(t, filepath.Join(dir, "references", "b.md"), "b\n")
	write(t, filepath.Join(dir, "BUILD_INFO.json"), `{"refresh_date":"2026-12-07"}`)

	tree, err := Tree(dir, []string{"BUILD_INFO.json"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tree["BUILD_INFO.json"]; ok {
		t.Fatal("ignored file must not appear in the tree")
	}
	if len(tree) != 3 {
		t.Fatalf("expected 3 files, got %v", tree)
	}
	for _, rel := range []string{"SKILL.md", "references/a.md", "references/b.md"} {
		if tree[rel] == "" {
			t.Fatalf("%s missing from tree: %v", rel, tree)
		}
	}
	// The digest of the same content in two directories must be identical, so
	// a diff can compare the tool copy with the repo copy directly.
	other := t.TempDir()
	write(t, filepath.Join(other, "SKILL.md"), "# skill\n")
	otherTree, err := Tree(other, nil)
	if err != nil {
		t.Fatal(err)
	}
	if otherTree["SKILL.md"] != tree["SKILL.md"] {
		t.Fatal("same content must hash the same in different directories")
	}
}
