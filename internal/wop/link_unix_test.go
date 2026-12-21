//go:build !windows

package wop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On unix a projection is a symlink, and os.RemoveAll / os.Stat are the two
// plausible-looking calls that would delete or misreport the repository on the
// other end. These tests exist for those two mistakes: a "link works" test
// passes with either of them.

func TestCreateLinkReachesTarget(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "repo", "skill")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte("# x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "tool", "skills", "skill")

	if err := CreateLink(link, target); err != nil {
		t.Fatalf("CreateLink: %v", err)
	}
	if !IsLink(link) {
		t.Fatal("IsLink 认不出刚建的链接")
	}
	if IsLink(target) {
		t.Fatal("目标目录被误判为链接")
	}
	got, err := ReadTarget(link)
	if err != nil {
		t.Fatalf("ReadTarget: %v", err)
	}
	if filepath.ToSlash(got) != filepath.ToSlash(linkTarget(t, link)) {
		t.Fatalf("ReadTarget = %q, Readlink = %q", got, linkTarget(t, link))
	}
	if _, err := os.Stat(filepath.Join(link, "SKILL.md")); err != nil {
		t.Fatalf("透过链接读不到目标内容：%v", err)
	}
}

// linkTarget is os.Readlink without wop's absolutising, so the test compares
// against the file system rather than against its own helper.
func linkTarget(t *testing.T, link string) string {
	t.Helper()
	p, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("Readlink: %v", err)
	}
	return p
}

func TestRemoveLinkKeepsTargetContent(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "repo", "skill")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "SKILL.md"), []byte("# x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "tool", "skills", "skill")
	if err := CreateLink(link, target); err != nil {
		t.Fatal(err)
	}

	if err := RemoveLink(link); err != nil {
		t.Fatalf("RemoveLink: %v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("链接应被删除，实际：%v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "SKILL.md")); err != nil {
		t.Fatalf("删除链接动了仓库内容：%v", err)
	}
}

// A real directory is not a projection. os.RemoveAll here would delete the
// user's own folder, which is the one outcome RemoveLink must refuse.
func TestRemoveLinkRefusesRealDirectory(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep.md")
	if err := os.WriteFile(keep, []byte("# keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	err := RemoveLink(dir)
	if err == nil {
		t.Fatal("对真目录 RemoveLink 必须报错")
	}
	if !strings.Contains(err.Error(), "not a link") {
		t.Fatalf("错误信息应说明这不是链接：%v", err)
	}
	if _, serr := os.Stat(keep); serr != nil {
		t.Fatalf("拒绝之后内容必须原样保留：%v", serr)
	}
}

// A symlink whose target was deleted is still a link and still removable:
// that is the state the repository moving leaves behind, and 断开 must work on
// it instead of reporting a missing directory.
func TestDanglingLinkIsStillRemovable(t *testing.T) {
	root := t.TempDir()
	link := filepath.Join(root, "tool", "skills", "gone")
	if err := CreateLink(link, filepath.Join(root, "repo", "gone")); err != nil {
		t.Fatal(err)
	}
	if !IsLink(link) {
		t.Fatal("悬空链接必须仍被 IsLink 认出")
	}
	if _, err := ReadTarget(link); err != nil {
		t.Fatalf("悬空链接的目标仍可读：%v", err)
	}
	if err := RemoveLink(link); err != nil {
		t.Fatalf("RemoveLink 悬空链接：%v", err)
	}
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Fatalf("悬空链接应被删除，实际：%v", err)
	}
}
