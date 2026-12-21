package engine

import (
	"os"
	"path/filepath"
	"testing"

	"skillm/internal/util"
	"skillm/internal/wop"
)

// 仓库刷新＝「下载来的 skill 落在工具目录里」的补票入口：扫描要跨工具合并、
// 判定要说清纳入会发生什么；纳入要走 skill.add 的子计划，每条各自落检查点。

func intakeTool(t *testing.T, e *Engine, id string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), id)
	adoptAdapter(t, e, id, dir, "junction")
	return dir
}

func intakeSkill(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	writeFile(t, filepath.Join(p, "SKILL.md"), "---\nname: "+name+"\ndescription: "+name+" from a tool dir\n---\n# "+name+"\n")
	return p
}

func TestIntakeScanMergesToolsAndClassifies(t *testing.T) {
	e, repo := testEngine(t)
	a := intakeTool(t, e, "aaa")
	b := intakeTool(t, e, "bbb")

	// 同一个 skill 装进两个工具：刷新要合成一行，两个来源都列出来。
	intakeSkill(t, a, "shared")
	intakeSkill(t, b, "shared")
	// 只在 a 里的新东西。
	onlyA := intakeSkill(t, a, "only-a")
	// 仓库已有同名且内容一致：same（纳入只换位置，内容不动）。
	writeFile(t, filepath.Join(repo, "same", "SKILL.md"), "---\nname: same\ndescription: same from a tool dir\n---\n# same\n")
	intakeSkill(t, b, "same")

	out, err := e.intakeScanFor([]string{"aaa", "bbb"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	by := map[string]IntakeRow{}
	for _, r := range out.Rows {
		by[r.Name] = r
	}
	shared, ok := by["shared"]
	if !ok {
		t.Fatalf("shared row missing: %+v", out.Rows)
	}
	if shared.Verdict != "new" {
		t.Fatalf("shared verdict = %q, want new", shared.Verdict)
	}
	if len(shared.Tools) != 2 || shared.ToolNames[0] == shared.ToolNames[1] {
		t.Fatalf("shared must list both tools, got %+v", shared)
	}
	if got := by["only-a"]; got.Verdict != "new" || !util.SamePath(got.Path, onlyA) {
		t.Fatalf("only-a = %+v", got)
	}
	if got := by["same"]; got.Verdict != "same" || got.Diff == nil || !got.Diff.Same {
		t.Fatalf("same = %+v", got)
	}
	if out.Summary.New != 2 || out.Summary.Same != 1 || out.Summary.Actionable != 2 {
		t.Fatalf("summary = %+v", out.Summary)
	}
	// 没探测到的工具不能算进 unreadable：那是「没装」，不是「读不到」。
	if len(out.Unreadable) != 0 {
		t.Fatalf("unreadable should be empty, got %v", out.Unreadable)
	}
}

func TestIntakeScanSeesManagedProjections(t *testing.T) {
	e, repo := testEngine(t)
	a := intakeTool(t, e, "aaa")
	// 先正常并入一份，之后刷新必须把它判成 managed，而不是又冒出一个「未入库」。
	src := intakeSkill(t, a, "demo")
	if _, err := e.SkillAddPlan(src, "demo", true, false); err != nil {
		t.Fatalf("plan: %v", err)
	}
	p, err := e.SkillAddPlan(intakeSkill(t, a, "keep"), "keep", true, false)
	if err != nil {
		t.Fatalf("plan keep: %v", err)
	}
	if _, err := e.SkillAddApply(p.ID); err != nil {
		t.Fatalf("apply keep: %v", err)
	}
	// demo 只是生成了计划还没执行，所以它仍是 new；keep 已经是投影。
	out, err := e.intakeScanFor([]string{"aaa", "bbb"})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	by := map[string]IntakeRow{}
	for _, r := range out.Rows {
		by[r.Name] = r
	}
	if got := by["keep"]; got.Verdict != "managed" {
		t.Fatalf("keep = %+v, want managed", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "keep")); err != nil {
		t.Fatalf("keep should be in repo: %v", err)
	}
}

func TestIntakePlanAndApplyMovesEveryRow(t *testing.T) {
	e, repo := testEngine(t)
	a := intakeTool(t, e, "aaa")
	b := intakeTool(t, e, "bbb")
	p1 := intakeSkill(t, a, "one")
	p2 := intakeSkill(t, b, "two")

	plan, err := e.IntakePlan(p1+","+p2, false)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Kind != "intake" {
		t.Fatalf("kind = %q", plan.Kind)
	}
	// 每条 2 步：移进仓库 + 在原目录就地建回投影。
	if len(plan.Ops) != 4 {
		t.Fatalf("ops = %d, want 4: %+v", len(plan.Ops), plan.Ops)
	}
	out, err := e.IntakeApply(plan.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if out.Executed != 2 || out.Failed != 0 {
		t.Fatalf("apply out = %+v", out)
	}
	for _, name := range []string{"one", "two"} {
		if _, err := os.Stat(filepath.Join(repo, name, "SKILL.md")); err != nil {
			t.Fatalf("%s should be in the repo: %v", name, err)
		}
	}
	if !wop.IsJunction(p1) || !wop.IsJunction(p2) {
		t.Fatalf("tool dirs should now be projections, got %v %v", wop.IsJunction(p1), wop.IsJunction(p2))
	}
	// 重放同一份计划：已经消费过，应当安静地回到同一结果，而不是再搬一次。
	again, err := e.IntakeApply(plan.ID)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if again.Executed != out.Executed {
		t.Fatalf("replay = %+v, want the recorded receipt", again)
	}
}

func TestIntakePlanReportsConflictsWithoutAborting(t *testing.T) {
	e, _ := testEngine(t)
	a := intakeTool(t, e, "aaa")
	good := intakeSkill(t, a, "good")
	// 没有 SKILL.md 的目录不是 skill，只能作为冲突报出来，不能拖垮整批。
	bad := filepath.Join(a, "bad")
	if err := os.MkdirAll(bad, 0o755); err != nil {
		t.Fatal(err)
	}
	plan, err := e.IntakePlan(good+","+bad, false)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	out, err := e.IntakeApply(plan.ID)
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if out.Executed != 1 || len(out.Conflicts) != 1 || out.Conflicts[0].Path == "" {
		t.Fatalf("out = %+v", out)
	}
}
