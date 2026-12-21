//go:build !windows

package util

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Canonical is the identity key the ledger, doctor and the intake list dedupe
// on. On unix the only alias form is a symlink — there are no 8.3 names, subst
// drives or device prefixes to fold (the Windows file covers those) — so one
// case per direction is the whole matrix.

func TestCanonicalCollapsesSymlink(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "repo")
	if err := os.MkdirAll(filepath.Join(target, "skill"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "alias")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	base, ok := Canonical(target)
	if !ok {
		t.Fatalf("Canonical(%q) 对一个存在的目录必须精确", target)
	}
	got, ok := Canonical(filepath.Join(link, "skill"))
	if !ok {
		t.Fatalf("透过 symlink 的现有子目录也应精确：%q", filepath.Join(link, "skill"))
	}
	if want := Norm(base + "/skill"); Norm(got) != want {
		t.Fatalf("Canonical = %q，want %q", got, want)
	}
}

// exact=false is a promise to the caller: the value is not a key. Reporting a
// missing tail as exact would let a deleted skill keep masquerading as the same
// directory as a new one that later appears at that spelling.
func TestCanonicalMissingTailIsNotExact(t *testing.T) {
	root := t.TempDir()
	base, ok := Canonical(root)
	if !ok {
		t.Fatalf("Canonical(%q) 必须精确", root)
	}
	got, exact := Canonical(filepath.Join(root, "gone"))
	if exact {
		t.Fatalf("缺失尾部不能声称精确：%q", got)
	}
	if want := filepath.ToSlash(base) + "/gone"; filepath.ToSlash(got) != want {
		t.Fatalf("缺失尾部要保留原拼写：got %q, want %q", got, want)
	}
}

// A symlinked ancestor must still be resolved when the tail is missing: the
// alias lives in the prefix, so leaving /tmp unresolved while appending "gone"
// would make the same directory key differently before and after creation.
func TestCanonicalResolvesAncestorOfMissingTail(t *testing.T) {
	root := t.TempDir()
	base, ok := Canonical(root)
	if !ok {
		t.Fatalf("Canonical(%q) 必须精确", root)
	}
	got, _ := Canonical(filepath.Join(root, "not", "yet"))
	if !strings.HasPrefix(filepath.ToSlash(got), filepath.ToSlash(base)+"/not/yet") {
		t.Fatalf("前缀未解析：got %q, want 前缀 %q", got, base)
	}
}
