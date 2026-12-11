package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// writeFakeAdapter installs a custom adapter whose single skills directory is
// dir. Tests use it instead of the built-in WorkBuddy adapter so the view never
// depends on what this machine happens to have installed.
func writeFakeAdapter(t *testing.T, id, dir string) {
	t.Helper()
	userDir, err := adapter.UserDir()
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{
  "id": %q,
  "name": %q,
  "version": 1,
  "detect": {"dirs": [%q]},
  "link": {"preferred": "junction"},
  "skill": {
    "manifest": "SKILL.md",
    "frontmatter": {"required": ["name", "description"], "nameMustMatchDir": true}
  },
  "disable": {"mode": "unlink"}
}`, id, strings.ToUpper(id), filepath.ToSlash(dir))
	writeFile(t, filepath.Join(filepath.FromSlash(userDir), id+".json"), body)
}

func writeSkillDir(t *testing.T, dir, name, desc string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "SKILL.md"), "---\nname: "+name+"\ndescription: "+desc+"\n---\n# "+name+"\n")
}

func onlyTool(t *testing.T, out *EffectiveOut, id string) EffectiveTool {
	t.Helper()
	for _, tr := range out.Tools {
		if tr.Tool == id {
			return tr
		}
	}
	t.Fatalf("tool %q missing from %+v", id, out.Tools)
	return EffectiveTool{}
}

func TestEffectiveCountsManagedAsEffectiveAndUnboundAsGap(t *testing.T) {
	e, repo := testEngine(t)
	skillsDir := t.TempDir()
	writeFakeAdapter(t, "fake", skillsDir)
	for _, name := range []string{"demo", "other"} {
		if _, err := e.SkillNew(name, "when to use it"); err != nil {
			t.Fatal(err)
		}
	}
	p, _, err := e.BindPlan("demo", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.BindApply(p.ID); err != nil {
		t.Fatal(err)
	}

	out, err := e.Effective("fake")
	if err != nil {
		t.Fatal(err)
	}
	if !out.RepoReady {
		t.Fatal("repo should be readable")
	}
	tool := onlyTool(t, out, "fake")
	if tool.Status != "detected" {
		t.Fatalf("status = %q, want detected (%s)", tool.Status, tool.Error)
	}
	if len(tool.Dirs) != 1 || !tool.Dirs[0].Active {
		t.Fatalf("dirs = %+v, want the only candidate marked active", tool.Dirs)
	}
	if tool.Counts.Visible != 1 || tool.Counts.Effective != 1 {
		t.Fatalf("counts = %+v, want 1 visible / 1 effective", tool.Counts)
	}
	if len(tool.Entries) != 1 {
		t.Fatalf("entries = %+v", tool.Entries)
	}
	en := tool.Entries[0]
	if en.Skill != "demo" || !en.Managed || en.Status != "effective" {
		t.Fatalf("entry = %+v", en)
	}
	if want := filepath.Join(repo, "demo"); !util.SamePath(en.Target, want) {
		t.Fatalf("target = %q, want %q", en.Target, want)
	}
	if len(tool.NotLoaded) != 1 || tool.NotLoaded[0].Skill != "other" {
		t.Fatalf("notLoaded = %+v, want the unbound skill", tool.NotLoaded)
	}
	if !strings.Contains(tool.NotLoaded[0].Reason, "未接入") {
		t.Fatalf("reason = %q", tool.NotLoaded[0].Reason)
	}
	if out.Summary.Visible != 1 || out.Summary.NotLoaded != 1 {
		t.Fatalf("summary = %+v", out.Summary)
	}
}

func TestEffectiveClassifiesBrokenForeignAndUnreadable(t *testing.T) {
	e, _ := testEngine(t)
	skillsDir := t.TempDir()
	writeFakeAdapter(t, "fake", skillsDir)

	// A readable skill that is not the repository's: loads, but skillm does not
	// own it.
	writeSkillDir(t, filepath.Join(skillsDir, "foreign"), "foreign", "an external copy")
	// A directory without a manifest: present, invisible to the tool.
	if err := os.MkdirAll(filepath.Join(skillsDir, "half"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A dangling junction: the entry exists, the content does not.
	target := filepath.Join(t.TempDir(), "gone")
	writeSkillDir(t, target, "dead", "will be deleted")
	link := filepath.Join(skillsDir, "dead")
	if err := wop.CreateJunction(link, target); err != nil {
		t.Skipf("junction unsupported here: %v", err)
	}
	if err := os.RemoveAll(target); err != nil {
		t.Fatal(err)
	}
	// A manifest the adapter's frontmatter policy rejects.
	writeFile(t, filepath.Join(skillsDir, "bad", "SKILL.md"), "---\nname: bad\n---\n")

	out, err := e.Effective("fake")
	if err != nil {
		t.Fatal(err)
	}
	tool := onlyTool(t, out, "fake")
	bySkill := map[string]EffectiveEntry{}
	for _, en := range tool.Entries {
		bySkill[en.Skill] = en
	}
	if got := bySkill["foreign"]; got.Status != "foreign" || got.Kind != "dir" || !strings.Contains(got.Reason, "真实目录") {
		t.Fatalf("foreign = %+v", got)
	}
	if got := bySkill["half"]; got.Status != "broken" || !strings.Contains(got.Reason, "SKILL.md") {
		t.Fatalf("half = %+v", got)
	}
	if got := bySkill["dead"]; got.Status != "broken" || !strings.Contains(got.Reason, "链接断了") {
		t.Fatalf("dead = %+v", got)
	}
	if got := bySkill["bad"]; got.Status != "broken" || !strings.Contains(got.Reason, "frontmatter") {
		t.Fatalf("bad = %+v", got)
	}
	// Broken first, so the page leads with what needs a decision.
	if tool.Entries[0].Status != "broken" {
		t.Fatalf("first entry = %+v, want a broken one", tool.Entries[0])
	}
	if tool.Counts.Broken != 3 || tool.Counts.Foreign != 1 || tool.Counts.Effective != 0 {
		t.Fatalf("counts = %+v", tool.Counts)
	}
	for _, en := range tool.Entries {
		if en.Managed {
			t.Fatalf("nothing here belongs to the ledger: %+v", en)
		}
	}
}

func TestEffectiveReportsProjectionTheLedgerClaimsButDiskLacks(t *testing.T) {
	e, _ := testEngine(t)
	skillsDir := t.TempDir()
	writeFakeAdapter(t, "fake", skillsDir)
	if _, err := e.SkillNew("demo", "when to use it"); err != nil {
		t.Fatal(err)
	}
	p, _, err := e.BindPlan("demo", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.BindApply(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := wop.RemoveLink(filepath.Join(skillsDir, "demo")); err != nil {
		t.Fatal(err)
	}

	out, err := e.Effective("fake")
	if err != nil {
		t.Fatal(err)
	}
	tool := onlyTool(t, out, "fake")
	if len(tool.Entries) != 0 {
		t.Fatalf("entries = %+v, want none", tool.Entries)
	}
	if len(tool.NotLoaded) != 1 || tool.NotLoaded[0].Skill != "demo" {
		t.Fatalf("notLoaded = %+v", tool.NotLoaded)
	}
	if !strings.Contains(tool.NotLoaded[0].Reason, "账本") {
		t.Fatalf("reason = %q", tool.NotLoaded[0].Reason)
	}
}

func TestEffectiveWithoutRepositoryStillReportsForeignEntries(t *testing.T) {
	e, _ := testEngine(t)
	skillsDir := t.TempDir()
	writeFakeAdapter(t, "fake", skillsDir)
	writeSkillDir(t, filepath.Join(skillsDir, "foreign"), "foreign", "an external copy")
	if err := os.Remove(e.Store.ConfigPath); err != nil {
		t.Fatal(err)
	}

	out, err := e.Effective("")
	if err != nil {
		t.Fatalf("an uninitialised repo must not be an error: %v", err)
	}
	if out.RepoReady {
		t.Fatal("repoReady should be false")
	}
	if out.Notice == "" {
		t.Fatal("an empty half-view needs a notice")
	}
	tool := onlyTool(t, out, "fake")
	if tool.Counts.Foreign != 1 || len(tool.NotLoaded) != 0 {
		t.Fatalf("tool = %+v", tool)
	}
}

func TestEffectiveRejectsUnknownTool(t *testing.T) {
	e, _ := testEngine(t)
	_, err := e.Effective("nope")
	var be *BizError
	if !errors.As(err, &be) {
		t.Fatalf("err = %v, want BizError", err)
	}
	if be.Code != codes.UnsupportedTool {
		t.Fatalf("code = %s, want %s", be.Code, codes.UnsupportedTool)
	}
	if be.Hint == "" {
		t.Fatal("the error must name the available tools")
	}
}

func TestEffectiveSkipsToolNotDetected(t *testing.T) {
	e, _ := testEngine(t)
	writeFakeAdapter(t, "fake", filepath.Join(t.TempDir(), "missing"))
	out, err := e.Effective("")
	if err != nil {
		t.Fatal(err)
	}
	tool := onlyTool(t, out, "fake")
	if tool.Status != "notDetected" {
		t.Fatalf("status = %q", tool.Status)
	}
	if len(tool.Entries) != 0 || len(tool.NotLoaded) != 0 {
		t.Fatalf("a missing directory has nothing to report: %+v", tool)
	}
	if len(tool.Dirs) != 1 || tool.Dirs[0].Exists {
		t.Fatalf("dirs should still show the candidate: %+v", tool.Dirs)
	}
}

// 共享目录的连带影响要能从两端看见。只看 borrower 那一页，用户知道「我给 Cursor
// 装的东西 Claude 也读」；只看 owner 那一页，用户不知道「我改 Claude 的目录，Cursor
// 跟着变」。后者才是改错东西时最容易踩的那一半，所以只声明了 sharedDirs 的一方
// 必须出现在目录所有者的视图里。
func TestEffectiveReportsWhoElseReadsAnOwnedDir(t *testing.T) {
	e, _ := testEngine(t)
	ownerDir := t.TempDir()
	borrowerDir := t.TempDir()

	writeFile(t, filepath.Join(filepath.FromSlash(mustUserDir(t)), "owner.json"), fmt.Sprintf(`{
  "id": "owner", "name": "Owner", "version": 2,
  "detect": {"dirs": [%q]},
  "link": {"preferred": "junction"},
  "disable": {"mode": "unlink"}
}`, filepath.ToSlash(ownerDir)))
	writeFile(t, filepath.Join(filepath.FromSlash(mustUserDir(t)), "borrower.json"), fmt.Sprintf(`{
  "id": "borrower", "name": "Borrower", "version": 2,
  "detect": {"dirs": [%q], "sharedDirs": [%q]},
  "link": {"preferred": "junction"},
  "disable": {"mode": "unlink"}
}`, filepath.ToSlash(borrowerDir), filepath.ToSlash(ownerDir)))

	out, err := e.Effective("owner")
	if err != nil {
		t.Fatal(err)
	}
	owner := onlyTool(t, out, "owner")
	var found bool
	for _, d := range owner.Dirs {
		if d.Role != "global" || !util.SameDir(d.Resolved, ownerDir) {
			continue
		}
		found = true
		if len(d.Readers) != 1 || d.Readers[0] != "borrower" {
			t.Fatalf("readers = %v, want [borrower]", d.Readers)
		}
		if !strings.Contains(d.Note, "连带影响") {
			t.Fatalf("note = %q, want it to name the consequence", d.Note)
		}
	}
	if !found {
		t.Fatalf("owner's own directory is missing from dirs: %+v", owner.Dirs)
	}
}

func mustUserDir(t *testing.T) string {
	t.Helper()
	dir, err := adapter.UserDir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}
