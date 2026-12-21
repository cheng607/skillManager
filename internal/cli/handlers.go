// One function per command. Each one is small on purpose: validation of the
// arguments, then a single call into the engine, then hand the result back
// untouched so the JSON contract is whatever out.go says it is.
package cli

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"skillm/internal/codes"
	"skillm/internal/engine"
	"skillm/internal/model"
)

// ---- 仓库 ----

func repoInit(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	path := c.flag("--path")
	if path == "" {
		if !c.on("--here") {
			be := &engine.BizError{
				Code: codes.Usage,
				Msg:  "repo init 需要显式 --path <目录>；要在当前目录初始化请加 --here",
			}
			be.Hint = "skillm repo init --path D:/skills  或  skillm repo init --here"
			return nil, "", nil, be
		}
		wd, err := os.Getwd()
		if err != nil {
			return nil, "", nil, &engine.BizError{Code: codes.Usage, Msg: "cannot resolve current directory: " + err.Error()}
		}
		path = wd
	}
	res, err := e.RepoInit(path, c.on("--force"))
	return res, "", nil, err
}

func repoInfo(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.RepoInfo()
	return res, "", nil, err
}

func repoMove(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	p, warns, err := e.RepoMovePlan(c.flag("--to"))
	if err != nil {
		return nil, "", nil, err
	}
	preview := &engine.PlanPreview{
		Summary: p.Summary, Ops: p.Ops,
		From: p.Payload["from"], To: p.Payload["to"],
	}
	return e.PlanOutcome("repo.move", p, preview, warns, e.DryRun, c.on("--yes"), c.on("--delete-old"))
}

func repoApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, warns, err := e.RepoMoveApply(c.flag("--plan"), c.on("--delete-old"))
	return res, "", warns, err
}

// ---- skill ----

func skillList(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.SkillListFiltered(engine.SkillListFilter{
		Group: c.flag("--group"), State: c.flag("--state"), Query: c.flag("--q"),
	})
	return res, "", nil, err
}

func skillShow(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "skill show <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.SkillShow(args[0])
	return res, "", nil, err
}

// skillAdd picks the copy/move path or the git path before planning: the two
// have different preconditions (a local folder vs. a reachable remote) and must
// not share a plan kind by accident.
func skillAdd(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "skill add <folder|git-url> [--as NAME] [--move] [--replace] [--git] [--ref REF]  (folder: default copy, --move takes ownership, --replace takes over a same-name skill)")
	if err != nil {
		return nil, "", nil, err
	}
	if c.on("--git") {
		p, err := e.SkillGitPlan(args[0], c.flag("--as"), c.flag("--ref"))
		if err != nil {
			return nil, "", nil, err
		}
		return e.PlanOutcome("skill.add", p, previewOf(p), nil, e.DryRun, c.on("--yes"), false)
	}
	p, err := e.SkillAddPlan(args[0], c.flag("--as"), c.on("--move"), c.on("--replace"))
	if err != nil {
		return nil, "", nil, err
	}
	return e.PlanOutcome("skill.add", p, previewOf(p), nil, e.DryRun, c.on("--yes"), false)
}

func skillNew(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "skill new <name> [--desc TEXT]")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.SkillNew(args[0], c.flag("--desc"))
	return res, "", nil, err
}

func skillRemove(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "skill remove <id>")
	if err != nil {
		return nil, "", nil, err
	}
	p, err := e.SkillRemovePlan(args[0])
	if err != nil {
		return nil, "", nil, err
	}
	return e.PlanOutcome("skill.remove", p, previewOf(p), nil, e.DryRun, c.on("--yes"), false)
}

func skillEnable(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	return skillSetEnabled(e, c, true)
}

func skillDisable(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	return skillSetEnabled(e, c, false)
}

func skillSetEnabled(e *engine.Engine, c call, on bool) (any, string, []model.Warning, error) {
	args, err := c.need(1, "skill enable|disable <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.SkillEnable(args[0], on)
	return res, "", nil, err
}

func skillSetGroup(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(2, "skill set-group <id> <group|null>")
	if err != nil {
		return nil, "", nil, err
	}
	var g *string
	if args[1] != "null" && args[1] != "" {
		g = &args[1]
	}
	res, err := e.SkillSetGroup(args[0], g)
	return res, "", nil, err
}

func skillUpstream(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "skill upstream <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.SkillUpstream(args[0])
	return res, "", nil, err
}

func skillApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.SkillApply(c.flag("--plan"))
	return res, "", nil, err
}

// ---- 分组 ----

func groupList(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.GroupList()
	return res, "", nil, err
}

func groupCreate(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "group create <name> [--color C]")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.GroupCreate(args[0], c.flag("--color"))
	return res, "", nil, err
}

func groupRename(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(2, "group rename <old> <new> [--color C]")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.GroupRename(args[0], args[1], c.flag("--color"))
	return res, "", nil, err
}

func groupDelete(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "group delete <name>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.GroupDelete(args[0])
	return res, "", nil, err
}

func groupReorder(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "group reorder <a,b,c>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.GroupReorder(strings.Split(args[0], ","))
	return res, "", nil, err
}

// ---- 工具 ----

func toolList(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.ToolList(false)
	return res, "", nil, err
}

func toolDetect(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.ToolList(true)
	return res, "", nil, err
}

func toolScan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.ToolScan(c.flag("--tool"))
	return res, "", nil, err
}

func toolDiscover(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.DiscoverTools()
	return res, "", nil, err
}

// ---- 仓库刷新：工具目录 → 仓库 ----

// intakeScan 只读：列出所有工具目录里不属于仓库的 skill，一行一个。
func intakeScan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.IntakeScan()
	return res, "", nil, err
}

// intakePlan 把选中的路径聚合成一个可预演的计划：每条各生成一个 skill.add
// 子计划（各自备份、各自检查点），这里只把它们的写操作并起来给人看。
func intakePlan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	p, err := e.IntakePlan(c.flag("--paths"), c.on("--replace"))
	if err != nil {
		return nil, "", nil, err
	}
	preview := previewOf(p)
	preview.Conflicts, preview.PlanID = p.Payload["conflicts"], p.ID
	return e.PlanOutcome("intake", p, preview, nil, e.DryRun, c.on("--yes"), false)
}

func intakeApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.IntakeApply(c.flag("--plan"))
	return res, "", nil, err
}

func adapterList(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.AdapterList()
	return res, "", nil, err
}

func adapterShow(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "tool adapter show <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.AdapterShow(args[0])
	return res, "", nil, err
}

func adapterTest(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "tool adapter test <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.AdapterTest(args[0])
	return res, "", nil, err
}

func adapterSave(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	raw, err := adapterPayload(c)
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.AdapterSave(raw)
	return res, "", nil, err
}

func adapterRemove(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "tool adapter remove <id> [--force]")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.AdapterRemove(args[0], c.on("--force"))
	return res, "", nil, err
}

func adapterRestore(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "tool adapter restore <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.AdapterRestore(args[0])
	return res, "", nil, err
}

// adapterPayload accepts a file path or base64 JSON: the GUI cannot write files,
// so it sends --b64 with the same bytes a script would put in --file.
func adapterPayload(c call) ([]byte, error) {
	if p := c.flag("--file"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, &engine.BizError{Code: codes.Usage, Msg: fmt.Sprintf("cannot read %s: %v", p, err)}
		}
		return b, nil
	}
	if s := c.flag("--b64"); s != "" {
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return nil, &engine.BizError{Code: codes.Usage, Msg: "invalid base64 adapter payload"}
		}
		return b, nil
	}
	return nil, &engine.BizError{Code: codes.Usage, Msg: "tool adapter save --file <adapter.json> | --b64 <base64>"}
}

// ---- 接入 ----

func bindPlan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	p, warns, err := e.BindPlan(c.flag("--skill"), c.flag("--tool"))
	if err != nil {
		return nil, "", nil, err
	}
	preview := previewOf(p)
	preview.Skill, preview.Tool = c.flag("--skill"), c.flag("--tool")
	return e.PlanOutcome("bind", p, preview, warns, e.DryRun, c.on("--yes"), false)
}

func bindApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, warns, err := e.BindApply(c.flag("--plan"))
	return res, "", warns, err
}

func unbindPlan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	p, err := e.UnbindPlan(c.flag("--skill"), c.flag("--tool"))
	if err != nil {
		return nil, "", nil, err
	}
	return e.PlanOutcome("unbind", p, previewOf(p), nil, e.DryRun, c.on("--yes"), false)
}

func unbindApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.UnbindApply(c.flag("--plan"))
	return res, "", nil, err
}

func batchPlan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	p, err := e.BatchPlan(c.flag("--skills"), c.flag("--tool"), c.flag("--op"))
	if err != nil {
		return nil, "", nil, err
	}
	preview := previewOf(p)
	preview.Conflicts, preview.PlanID = p.Payload["conflicts"], p.ID
	return e.PlanOutcome("batch", p, preview, nil, e.DryRun, c.on("--yes"), false)
}

func batchApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.BatchApply(c.flag("--plan"))
	return res, "", nil, err
}

// ---- 核对 ----

func effective(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.Effective(c.flag("--tool"))
	return res, "", nil, err
}

func matrix(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.Matrix()
	return res, "", nil, err
}

func verify(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.Verify(c.flag("--tool"))
	return res, "", nil, err
}

func doctor(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.Doctor()
	return res, "", nil, err
}

// ---- 检查点与恢复 ----

func checkpointList(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.CheckpointList()
	return res, "", nil, err
}

func checkpointShow(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "checkpoint show <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.CheckpointShow(args[0])
	return res, "", nil, err
}

func checkpointDiff(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "checkpoint diff <id>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.CheckpointDiff(args[0])
	return res, "", nil, err
}

func checkpointRestore(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "checkpoint restore <id>")
	if err != nil {
		return nil, "", nil, err
	}
	p, err := e.CheckpointRestorePlan(args[0])
	if err != nil {
		return nil, "", nil, err
	}
	return e.PlanOutcome("restore", p, previewOf(p), nil, e.DryRun, c.on("--yes"), false)
}

func checkpointApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.CheckpointApply(c.flag("--plan"))
	return res, "", nil, err
}

func recoverStatus(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.RecoveryStatus()
	return res, "", nil, err
}

func recoverPlan(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "recover plan <txnId>")
	if err != nil {
		return nil, "", nil, err
	}
	p, err := e.RecoveryPlan(args[0])
	if err != nil {
		return nil, "", nil, err
	}
	return e.PlanOutcome("recovery", p, previewOf(p), nil, e.DryRun, c.on("--yes"), false)
}

func recoverApply(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.RecoveryApply(c.flag("--plan"))
	return res, "", nil, err
}

func recoverKeep(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	args, err := c.need(1, "recover keep <txnId>")
	if err != nil {
		return nil, "", nil, err
	}
	res, err := e.RecoveryKeep(args[0])
	return res, "", nil, err
}

// ---- 计划 ----

func planList(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.PlanList()
	return res, "", nil, err
}

func planCancel(e *engine.Engine, c call) (any, string, []model.Warning, error) {
	res, err := e.PlanCancel(c.flag("--plan"))
	return res, "", nil, err
}
