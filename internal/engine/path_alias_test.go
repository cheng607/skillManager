//go:build windows

package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/wop"
)

// These tests pin down "same directory, different spelling". On Windows one
// directory can be reached through a junction, an 8.3 short name, a subst drive
// or a mapped network drive, and doctor compared paths as plain lowercased
// strings. That is exactly the product's own scenario ("仓库里全是 junction"),
// so a wrong answer here means wrong verdicts on every entry.

func mkdirP(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// shortForm returns the 8.3 form of an existing path. It reports false when the
// volume does not generate short names (8dot3name disabled), because then the
// short form is the long form and there is nothing to distinguish.
func shortForm(t *testing.T, p string) (string, bool) {
	t.Helper()
	ptr, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", false
	}
	buf := make([]uint16, windows.MAX_PATH)
	n, err := windows.GetShortPathName(ptr, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		return "", false
	}
	s := windows.UTF16ToString(buf[:n])
	if strings.EqualFold(strings.ReplaceAll(s, "/", `\`), strings.ReplaceAll(p, "/", `\`)) {
		return "", false
	}
	return s, true
}

// substDrive maps target onto a free drive letter as X:, and removes it on
// cleanup. subst needs no administrator rights, which is why it shows up in real
// user setups ("我把仓库放在 X: 盘").
func substDrive(t *testing.T, target string) string {
	t.Helper()
	for c := 'Q'; c <= 'Z'; c++ {
		drive := string(c) + ":"
		if _, err := os.Stat(drive + `\`); err == nil {
			continue // letter already in use
		}
		if err := exec.Command("subst", drive, target).Run(); err != nil {
			continue
		}
		t.Cleanup(func() { _ = exec.Command("subst", drive, "/d").Run() })
		return drive
	}
	t.Skip("没有空闲盘符，无法用 subst 复现（本机禁止 subst？）")
	return ""
}

type insideCase struct {
	name  string
	child string
	dir   string
	want  bool
}

func TestInsideDirSeesThroughPathAliases(t *testing.T) {
	base := t.TempDir()
	repo := mkdirP(t, filepath.Join(base, "repo"))
	child := mkdirP(t, filepath.Join(repo, "demo"))

	alias := filepath.Join(base, "alias")
	if err := wop.CreateJunction(alias, repo); err != nil {
		t.Fatalf("创建 junction 失败：%v", err)
	}

	cases := []insideCase{
		{"直接子项", child, repo, true},
		{"兄弟目录不算里面", mkdirP(t, filepath.Join(base, "repo2", "x")), repo, false},
		{"自己不算里面", repo, repo, false},
		{"盘根包住盘上所有目录", base, filepath.VolumeName(base) + `\`, true},
		{"正斜杠与反斜杠混写", strings.ReplaceAll(child, `\`, "/"), repo, true},
		{"仓库路径写成 junction 别名", child, alias, true},
		{"子项经 junction 访问", filepath.Join(alias, "demo"), repo, true},
	}

	if sRepo, ok := shortForm(t, repo); ok {
		cases = append(cases, insideCase{"仓库路径写成 8.3 短名", child, sRepo, true})
		if sChild, ok := shortForm(t, child); ok {
			cases = append(cases, insideCase{"子项写成 8.3 短名", sChild, repo, true})
		}
	}

	if drive := substDrive(t, base); drive != "" {
		cases = append(cases, insideCase{"仓库路径写成 subst 盘", child, drive + `\repo`, true})
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := insideDir(c.child, c.dir); got != c.want {
				t.Fatalf("insideDir(%q, %q) = %v，期望 %v：同一个目录的另一种写法不能改变判断",
					c.child, c.dir, got, c.want)
			}
		})
	}
}

// A repo the user initialised through a short path (very common: %TEMP%, Program
// Files, or a path copied out of an old tool) used to make every junction into
// it look foreign. The correct verdict is "指向本仓库但账本没登记".
func TestDoctorSeesUntrackedLinkThroughShortRepoPath(t *testing.T) {
	e, repo := testEngine(t)
	sRepo, ok := shortForm(t, repo)
	if !ok {
		t.Skip("本卷未启用 8.3 短名，无法复现该写法")
	}
	if _, err := e.RepoInit(sRepo, false); err != nil {
		t.Fatalf("把活动仓库切换成短名写法失败：%v", err)
	}

	writeFile(t, filepath.Join(repo, "demo", "SKILL.md"), "---\nname: demo\ndescription: d\n---\n")
	meta, err := e.Store.LoadMeta(sRepo)
	if err != nil {
		t.Fatal(err)
	}
	meta.Skills["demo"] = model.SkillMeta{Enabled: true}
	if err := e.Store.SaveMeta(sRepo, meta); err != nil {
		t.Fatal(err)
	}

	toolDir := mkdirP(t, filepath.Join(t.TempDir(), "tool-skills"))
	writeToolAdapter(t, "t1", toolDir)
	if err := wop.CreateJunction(filepath.Join(toolDir, "demo"), filepath.Join(repo, "demo")); err != nil {
		t.Fatalf("创建指向仓库的 junction 失败：%v", err)
	}

	got := doctorFindingsOf(t, e, "t1")
	if hasCode(got, codes.WForeignEntry) {
		t.Fatalf("指向本仓库的链接被判成外部条目：仓库路径是短名写法，但目录是同一个")
	}
	if !hasCode(got, codes.WUntrackedLink) {
		t.Fatalf("应当报「指向本仓库但没有账本记录」，实际 findings=%v", got)
	}
}

// The mirror case: the ledger already knows this link, but stores the path in
// the short form (a repo that was initialised through a short path writes short
// paths). Doctor must not report the same entry as an untracked link.
func TestDoctorDoesNotReprojectRegisteredLinkUnderShortSpelling(t *testing.T) {
	e, repo := testEngine(t)
	toolDir := mkdirP(t, filepath.Join(t.TempDir(), "tool-skills"))
	writeToolAdapter(t, "t1", toolDir)
	writeFile(t, filepath.Join(repo, "demo", "SKILL.md"), "---\nname: demo\ndescription: d\n---\n")
	p, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	meta.Skills["demo"] = model.SkillMeta{Enabled: true}
	if err := e.Store.SaveMeta(p, meta); err != nil {
		t.Fatal(err)
	}
	plan, _, err := e.BindPlan("demo", "t1")
	if err != nil {
		t.Fatalf("bind plan: %v", err)
	}
	if _, _, err := e.BindApply(plan.ID); err != nil {
		t.Fatalf("bind apply: %v", err)
	}

	linkPath := filepath.Join(toolDir, "demo")
	sLink, ok := shortForm(t, linkPath)
	if !ok {
		t.Skip("本卷未启用 8.3 短名，无法复现该写法")
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 1 {
		t.Fatalf("账本条目数 %d，期望 1", len(l.Entries))
	}
	l.Entries[0].Path = sLink
	if err := e.Store.SaveLedger(l); err != nil {
		t.Fatal(err)
	}

	got := doctorFindingsOf(t, e, "t1")
	if hasCode(got, codes.WUntrackedLink) {
		t.Fatalf("已登记的链接被重复报成「未登记」：账本里写的是同一个目录的短名")
	}
	if hasCode(got, codes.WForeignEntry) {
		t.Fatalf("已登记的链接被判成外部条目：账本里写的是同一个目录的短名")
	}
}

// doctorFindingsOf lists the codes doctor reported for one tool. Doctor walks
// every adapter it can probe, and the builtin ones point at real directories on
// the machine running the test; asserting on the aggregate would fail for
// reasons that have nothing to do with the case under test.
func doctorFindingsOf(t *testing.T, e *Engine, tool string) []codes.Code {
	t.Helper()
	doc, err := e.Doctor()
	if err != nil {
		t.Fatal(err)
	}
	findings, ok := doc["checks"].([]doctorFinding)
	if !ok {
		t.Fatalf("doctor 没有 checks 列表：%+v", doc["checks"])
	}
	var out []codes.Code
	for _, f := range findings {
		if f.Tool == tool {
			out = append(out, f.Code)
		}
	}
	return out
}

func hasCode(got []codes.Code, want codes.Code) bool {
	for _, c := range got {
		if c == want {
			return true
		}
	}
	return false
}
