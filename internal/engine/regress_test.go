package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/wop"
)

// writeToolAdapter registers a custom adapter whose skills directory is a temp
// dir, so tests never touch a real tool directory.
func writeToolAdapter(t *testing.T, id, skillsDir string) {
	t.Helper()
	p, ok := adapter.UserPath(id)
	if !ok {
		t.Fatal("cannot resolve user adapter path")
	}
	body := fmt.Sprintf(`{
  "id": %q, "name": %q, "version": 1,
  "detect": {"dirs": [%q], "resolve": "realpath", "marker": "SKILL.md"},
  "skillsDir": "",
  "link": {"preferred": "junction", "fallback": [], "entryKind": "dir", "atomic": true},
  "skill": {"manifest": "SKILL.md",
    "frontmatter": {"required": ["name","description"], "optional": [], "nameMustMatchDir": true},
    "ignore": []},
  "verify": {"readBack": true, "requireParsableFrontmatter": true},
  "disable": {"mode": "unlink"}
}`, id, id, filepath.ToSlash(skillsDir))
	writeFile(t, p, body)
}

// A skill folder can be imported by copy (the source stays put) or by move.
// Copy used to be refused outright, so "文件夹导入" did not exist.
func TestFolderCopyImportKeepsSourceAndRecordsMode(t *testing.T) {
	e, repo := testEngine(t)
	src := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(src, "SKILL.md"), "---\nname: demo\ndescription: d\n---\n# demo\n")

	p, err := e.SkillAddPlan(src, "demo", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ops) != 1 || p.Ops[0].Op != "dir.copy" {
		t.Fatalf("expected one dir.copy op, got %+v", p.Ops)
	}
	if p.Payload["mode"] != "copy" {
		t.Fatalf("mode = %q, want copy", p.Payload["mode"])
	}
	res, err := e.SkillApply(p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res["mode"] != "copy" {
		t.Fatalf("apply result mode = %v, want copy", res["mode"])
	}
	if _, err := os.Stat(filepath.Join(src, "SKILL.md")); err != nil {
		t.Fatalf("copy import must leave the source alone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "demo", "SKILL.md")); err != nil {
		t.Fatalf("repo copy missing: %v", err)
	}
}

// --ref must reach `git clone --branch`, not only the preview note. The source
// has to be a real repository now that planning validates it.
func TestGitPlanPassesRefToCloneOp(t *testing.T) {
	e, _ := testEngine(t)
	upstream := gitFixture(t)
	runGit(t, upstream, "checkout", "-q", "-b", "release/1.0")
	p, err := e.SkillGitPlan(upstream, "demo", "release/1.0")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ops) != 1 {
		t.Fatalf("expected one op, got %+v", p.Ops)
	}
	op := p.Ops[0]
	if op.Kind != "release/1.0" {
		t.Fatalf("git.clone op must carry the ref (got %q); executor reads ref from op.Kind", op.Kind)
	}
	if !strings.Contains(op.Note, "--branch release/1.0") {
		t.Fatalf("preview note does not show the branch: %q", op.Note)
	}
}

// Disable removes the junctions; enable must put them back, otherwise the card
// says 启用中 while every tool still reads nothing.
func TestDisableThenEnableRestoresProjection(t *testing.T) {
	e, repo := testEngine(t)
	toolDir := filepath.Join(t.TempDir(), "tool-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeToolAdapter(t, "t1", toolDir)

	skill := filepath.Join(repo, "demo")
	writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: demo\ndescription: d\n---\n# demo\n")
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

	bindPlan, _, err := e.BindPlan("demo", "t1")
	if err != nil {
		t.Fatalf("bind plan: %v", err)
	}
	if _, _, err := e.BindApply(bindPlan.ID); err != nil {
		t.Fatalf("bind apply: %v", err)
	}
	linkPath := filepath.Join(toolDir, "demo")
	if !wop.IsJunction(linkPath) {
		t.Fatal("bind did not create a junction")
	}

	if _, err := e.SkillEnable("demo", false); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if wop.IsJunction(linkPath) {
		t.Fatal("disable must remove the projection")
	}
	meta, _ = e.Store.LoadMeta(p)
	if got := meta.Skills["demo"].PausedTools; len(got) != 1 || got[0] != "t1" {
		t.Fatalf("disable did not remember the projection: %v", got)
	}

	res, err := e.SkillEnable("demo", true)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if !wop.IsJunction(linkPath) {
		t.Fatal("enable did not rebuild the projection")
	}
	if got, _ := res["projections"].([]string); len(got) != 1 || got[0] != "t1" {
		t.Fatalf("enable reported %v, want [t1]", res["projections"])
	}
	ver, err := e.Verify("")
	if err != nil {
		t.Fatal(err)
	}
	if ver["ok"] != 1 || ver["bad"] != 0 {
		t.Fatalf("restored projection is not healthy: %+v", ver)
	}
	meta, _ = e.Store.LoadMeta(p)
	if got := meta.Skills["demo"].PausedTools; len(got) != 0 {
		t.Fatalf("enable did not clear the paused list: %v", got)
	}
}

// doctor used to see only ledger entries, so ghost metadata, orphan folders,
// malformed frontmatter and foreign tool entries all reported healthy.
func TestDoctorReportsCrossReferenceProblems(t *testing.T) {
	e, repo := testEngine(t)
	toolDir := filepath.Join(t.TempDir(), "tool-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeToolAdapter(t, "t1", toolDir)

	p, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	// meta 有、目录没有
	meta.Skills["ghost"] = model.SkillMeta{Enabled: true}
	// 目录有、meta 没有
	writeFile(t, filepath.Join(repo, "orphan", "SKILL.md"), "---\nname: orphan\ndescription: d\n---\n")
	// frontmatter 不合法
	writeFile(t, filepath.Join(repo, "bad", "SKILL.md"), "no frontmatter here\n")
	meta.Skills["bad"] = model.SkillMeta{Enabled: true}
	if err := e.Store.SaveMeta(p, meta); err != nil {
		t.Fatal(err)
	}
	// 工具目录里的外部条目
	if err := os.MkdirAll(filepath.Join(toolDir, "foreign"), 0o755); err != nil {
		t.Fatal(err)
	}

	doc, err := e.Doctor()
	if err != nil {
		t.Fatal(err)
	}
	findings, ok := doc["checks"].([]doctorFinding)
	if !ok {
		t.Fatalf("doctor has no checks list: %+v", doc["checks"])
	}
	got := map[codes.Code]bool{}
	for _, f := range findings {
		got[f.Code] = true
	}
	for _, want := range []codes.Code{codes.WMetaGhost, codes.WOrphanDir, codes.WFrontmatter, codes.WForeignEntry} {
		if !got[want] {
			t.Errorf("doctor did not report %s (got %v)", want, got)
		}
	}
	warns, _ := doc["warnings"].([]model.Warning)
	if len(warns) == 0 {
		t.Fatal("doctor reported findings but no warnings")
	}
	if issues, _ := doc["issues"].(int); issues == 0 {
		t.Fatal("a ghost skill breaks a tool, so issues must count it")
	}
}

// A plan the user confirms must not be refused later by its own precheck.
func TestBindPlanRefusesUnmanagedOccupant(t *testing.T) {
	e, repo := testEngine(t)
	toolDir := filepath.Join(t.TempDir(), "tool-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeToolAdapter(t, "t1", toolDir)
	writeFile(t, filepath.Join(repo, "demo", "SKILL.md"), "---\nname: demo\ndescription: d\n---\n")
	// Something the ledger does not know about already sits at the destination.
	if err := os.MkdirAll(filepath.Join(toolDir, "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(toolDir, "demo", "keep.txt"), "user file")

	_, _, err := e.BindPlan("demo", "t1")
	if err == nil {
		t.Fatal("plan must refuse an occupied destination instead of promising an op that apply rejects")
	}
	be, ok := err.(*BizError)
	if !ok || be.Code != "E_PRECHECK_FAILED" {
		t.Fatalf("want E_PRECHECK_FAILED, got %v", err)
	}
	if be.Hint == "" {
		t.Fatal("conflict without a hint is not actionable")
	}
	// The occupant must be untouched.
	if _, statErr := os.Stat(filepath.Join(toolDir, "demo", "keep.txt")); statErr != nil {
		t.Fatalf("planner modified the occupant: %v", statErr)
	}
}

// A tool that disappeared must not block enabling the skill, but its
// projection intent has to survive so a later enable can retry it.
func TestEnableKeepsUnrebuildableProjection(t *testing.T) {
	e, repo := testEngine(t)
	toolDir := filepath.Join(t.TempDir(), "tool-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeToolAdapter(t, "t1", toolDir)
	p, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := e.Store.LoadMeta(p)
	meta.Skills["demo"] = model.SkillMeta{Enabled: false, PausedTools: []string{"t1"}}
	writeFile(t, filepath.Join(repo, "demo", "SKILL.md"), "---\nname: demo\ndescription: d\n---\n")
	if err := e.Store.SaveMeta(p, meta); err != nil {
		t.Fatal(err)
	}
	// The tool is gone: its adapter file no longer exists.
	ap, _ := adapter.UserPath("t1")
	if err := os.Remove(ap); err != nil {
		t.Fatal(err)
	}

	if _, err := e.SkillEnable("demo", true); err != nil {
		t.Fatalf("enable must not fail on a missing tool: %v", err)
	}
	meta, _ = e.Store.LoadMeta(p)
	m := meta.Skills["demo"]
	if !m.Enabled {
		t.Fatal("skill was not enabled")
	}
	if len(m.PausedTools) != 1 || m.PausedTools[0] != "t1" {
		t.Fatalf("unrebuildable projection was forgotten: %v", m.PausedTools)
	}
}
