//go:build windows

package adapter

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"skillm/internal/util"
)

// One directory can be spelled several ways on Windows: an 8.3 short name is the
// one that bites here, because %TEMP% is often already short and a repo
// initialised through it stores short paths. Every spelling must resolve to the
// same directory, or discovery reports one tool twice.

// shortForm returns the 8.3 spelling of p, or p itself when the volume does not
// generate short names.
func shortForm(t *testing.T, p string) string {
	t.Helper()
	long, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return p
	}
	buf := make([]uint16, syscall.MAX_PATH)
	n, err := syscall.GetShortPathName(long, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return p
	}
	return syscall.UTF16ToString(buf[:n])
}

// twoSpellings returns the canonical spelling of dir and a different spelling of
// the same directory, or skips when this volume has no such spelling.
func twoSpellings(t *testing.T, dir string) (canon, other string) {
	t.Helper()
	c, ok := util.Canonical(dir)
	if !ok {
		t.Fatalf("Canonical(%q) 报告路径不存在", dir)
	}
	for _, cand := range []string{shortForm(t, dir), strings.ToUpper(dir)} {
		if !strings.EqualFold(cand, c) {
			return c, cand
		}
	}
	t.Skip("本卷既没有 8.3 别名、大小写也不改变拼写，无法复现两种写法")
	return c, dir
}

// A candidate written as a short name must be reported — and used — as the long
// path the tool actually reads.
func TestCandidateResolvesShortNameToLongSpelling(t *testing.T) {
	home, local := prepare(t)
	dir := skillsDir(t, filepath.Join(home, ".short", "skills"))
	canon, other := twoSpellings(t, dir)
	writeAdapter(t, local, "alpha", "Alpha", other)

	a, err := Load("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Probe(); err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !strings.EqualFold(a.SkillsDir, canon) {
		t.Fatalf("SkillsDir = %q，期望 %q：短名要展开成真实路径，否则账本里会存下另一种写法", a.SkillsDir, canon)
	}
}

// Registered under one spelling, looked up by another — the index has to answer
// with the adapter, not with "nothing here yet".
func TestIndexMatchesThroughShortName(t *testing.T) {
	home, local := prepare(t)
	dir := skillsDir(t, filepath.Join(home, ".short", "skills"))
	canon, other := twoSpellings(t, dir)
	writeAdapter(t, local, "alpha", "Alpha", other)

	ix := BuildIndex()
	a, how := ix.Lookup(canon)
	if a == nil || a.ID != "alpha" {
		t.Fatalf("Lookup(长名) = %v，期望 alpha：同一个目录换个写法还是它", a)
	}
	if how != "path" {
		t.Errorf("matchedBy = %q，期望 path：能按路径认出来就不该退到 fileid", how)
	}
}

// Same directory, two spellings, two catalog entries: discovery deduplicates by
// physical directory, so this must stay one row.
func TestDiscoverMergesOneDirectorySpelledTwoWays(t *testing.T) {
	home, _ := prepare(t)
	dir := skillsDir(t, filepath.Join(home, ".dup", "skills"))
	canon, other := twoSpellings(t, dir)

	old := Catalog
	t.Cleanup(func() { Catalog = old })
	Catalog = []KnownTool{
		{ID: "alpha", Name: "Alpha", Dirs: []string{canon}},
		{ID: "beta", Name: "Beta", Dirs: []string{other}},
	}

	rows := Discover(&Index{byID: map[string]*Adapter{}, byKey: map[string]*Adapter{}})
	if len(rows) != 1 {
		t.Fatalf("同一目录被列成 %d 行：%+v", len(rows), rows)
	}
	if got := len(rows[0].Dirs); got != 2 {
		t.Errorf("合并后 Dirs 有 %d 条，期望 2 条（两种写法都留着给人看）", got)
	}
}

// Scan hits are spelled the way the walk found them; a hit inside a directory
// that is already on screen must not add a second row. The catalog entry is
// spelled short, the walk spells it long — one directory, two strings.
func TestScanHitInsideKnownDirectoryDoesNotDuplicate(t *testing.T) {
	home, _ := prepare(t)
	dir := skillsDir(t, filepath.Join(home, ".dup", "skills"))
	_, other := twoSpellings(t, dir)
	longHome, ok := util.Canonical(home)
	if !ok {
		t.Fatalf("Canonical(%q) 报告路径不存在", home)
	}
	// The walk starts at USERPROFILE, so point it at the long spelling while the
	// catalog keeps the short one.
	t.Setenv("USERPROFILE", longHome)

	old := Catalog
	t.Cleanup(func() { Catalog = old })
	Catalog = []KnownTool{{ID: "alpha", Name: "Alpha", Dirs: []string{other}}}

	rows := Discover(&Index{byID: map[string]*Adapter{}, byKey: map[string]*Adapter{}})
	if len(rows) != 1 {
		t.Fatalf("同一目录被列成 %d 行：%+v", len(rows), rows)
	}
}
