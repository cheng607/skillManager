// 仓库刷新（intake）：把「工具目录里有、仓库里还没有」的 skill 列成一张可审阅
// 的表，选定后再走 skill.add 同一套计划/应用协议把它收进仓库。
//
// 为什么不是自动收编：工具目录是别人的地盘——下载器、别的工具、用户自己解压
// 都会往里写。刷新只读、纳入显式，才能保证每一次搬动都有预演、备份与检查点；
// 后台进程去动别人的目录，是这个产品最不该有的行为。
//
// 为什么不在这里另写一套移动逻辑：一份 skill 进来要做的事（移动目录、仓库同名
// 先归档、就地建回投影、写账本、写 meta、生成检查点）已经全部在 SkillAddPlan /
// SkillAddApply 里，且被测试覆盖。intake 是聚合器：每条路径生成一个 skill.add
// 子计划，执行时逐个应用，各自保留检查点——一条失败不回滚前面已成功的部分。
package engine

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
)

// verdictRank orders the list the way a person triages it: 未入库先看，已纳管垫底。
func verdictRank(v string) int {
	switch v {
	case "new":
		return 0
	case "diff":
		return 1
	case "same":
		return 2
	case "blocked":
		return 3
	default:
		return 4
	}
}

// IntakeScan merges every detected tool's skill directory into one row set.
//
// A skill installed into two tools shows up once, carrying both tool names: the
// repo copy is the thing being created, the projections are consequences. The
// row's Path is the real directory (not a link), because that is the folder a
// 纳入 would move; a tool that already links to the repo only contributes its
// name.
func (e *Engine) IntakeScan() (*IntakeOut, error) {
	return e.intakeScanFor(adapter.All())
}

// intakeScanFor is the same scan over an explicit tool list. The tests need a
// deterministic tool set (the built-in adapters probe this machine's real
// directories), and a filtered scan costs nothing to expose internally.
func (e *Engine) intakeScanFor(ids []string) (*IntakeOut, error) {
	p, err := e.Store.RepoPath()
	if err != nil {
		return nil, err
	}
	out := &IntakeOut{Repo: p, Rows: make([]IntakeRow, 0)}
	rows := map[string]*IntakeRow{}
	order := make([]string, 0)

	for _, id := range ids {
		scan, err := e.ToolScan(id)
		if err != nil {
			// 没装/没探测到不是失败，刷新要能在只装了半个工具链的机器上跑完。
			// 这一层只拿得到 codes.Errorf 的字符串前缀（adapter 不能 import
			// engine，见 codes.Errorf 的注释），所以按前缀判。
			if be, ok := err.(*BizError); ok && be.Code == codes.ToolNotDetected {
				continue
			}
			if strings.HasPrefix(err.Error(), string(codes.ToolNotDetected)) {
				continue
			}
			out.Unreadable = append(out.Unreadable, id)
			continue
		}
		out.Summary.Tools++
		name := id
		if a, lerr := adapter.Load(id); lerr == nil && a.Name != "" {
			name = a.Name
		}
		for _, it := range scan.Items {
			key := strings.ToLower(it.Name)
			if key == "" {
				continue
			}
			row, ok := rows[key]
			if !ok {
				row = &IntakeRow{Name: it.Name, Path: it.Path, Tools: []string{}, ToolNames: []string{}}
				rows[key] = row
				order = append(order, key)
			}
			if !hasString(row.Tools, id) {
				row.Tools = append(row.Tools, id)
				row.ToolNames = append(row.ToolNames, name)
			}
			if it.Junction {
				// 链接那份不搬；它只证明这个工具也看得到这个 skill。
				row.Junction = true
				if row.Target == "" {
					row.Target = it.Target
				}
				if sameDir(it.Target, joinSkill(p, it.Name)) {
					continue
				}
			}
			if !it.Junction {
				// 真目录才是要搬进仓库的那份，以它为准。
				row.Path = it.Path
				row.Junction = false
				row.Target = ""
				row.InRepo = it.InRepo
				row.RepoPath = it.RepoPath
				row.Diff = it.Diff
			}
		}
	}

	for _, key := range order {
		row := rows[key]
		row.Verdict = intakeVerdict(row, p)
		out.Rows = append(out.Rows, *row)
	}
	sort.SliceStable(out.Rows, func(i, j int) bool {
		ri, rj := verdictRank(out.Rows[i].Verdict), verdictRank(out.Rows[j].Verdict)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(out.Rows[i].Name) < strings.ToLower(out.Rows[j].Name)
	})

	out.Summary.Rows = len(out.Rows)
	for _, r := range out.Rows {
		switch r.Verdict {
		case "new":
			out.Summary.New++
		case "diff":
			out.Summary.Diff++
		case "same":
			out.Summary.Same++
		case "managed":
			out.Summary.Managed++
		case "blocked":
			out.Summary.Blocked++
		}
	}
	out.Summary.Actionable = out.Summary.New + out.Summary.Diff
	return out, nil
}

// intakeVerdict decides what 纳入 would mean for this row. Order matters:
// a link is judged first (it cannot be moved), then whether the repo has the
// name, then whether the content already matches.
func intakeVerdict(row *IntakeRow, repo string) string {
	if row.Junction && row.Target != "" && !sameDir(row.Target, joinSkill(repo, row.Name)) {
		return "blocked"
	}
	if row.Junction {
		return "managed"
	}
	if row.InRepo {
		if row.Diff != nil && row.Diff.Same {
			return "same"
		}
		return "diff"
	}
	return "new"
}

// IntakePlan aggregates one skill.add plan per path into a single reviewable
// plan. Items that cannot be planned become conflicts (the rest still runs).
func (e *Engine) IntakePlan(rawPaths string, replace bool) (*model.Plan, error) {
	seen := map[string]bool{}
	paths := make([]string, 0)
	for _, s := range strings.Split(rawPaths, ",") {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			paths = append(paths, s)
		}
	}
	if len(paths) == 0 {
		return nil, errf(codes.Usage, "--paths is required (comma separated)")
	}

	allOps := []model.WriteOp{}
	subIDs := []string{}
	planned := []string{}
	conflicts := []IntakeConflict{}
	for _, pth := range paths {
		p, err := e.SkillAddPlan(pth, "", true, replace)
		if err != nil {
			code, msg := codes.BatchItem, err.Error()
			if be, ok := err.(*BizError); ok {
				code = be.Code
			}
			conflicts = append(conflicts, IntakeConflict{Path: pth, Code: string(code), Msg: msg})
			continue
		}
		allOps = append(allOps, p.Ops...)
		subIDs = append(subIDs, p.ID)
		planned = append(planned, pth)
	}
	if len(subIDs) == 0 {
		be := errf(codes.PrecheckFailed, "没有可纳入的条目：%d 项都有冲突", len(conflicts))
		be.Hint = "看 conflicts 里每条的原因；改完再刷新一次"
		return nil, be
	}
	subJSON, _ := json.Marshal(subIDs)
	confJSON, _ := json.Marshal(conflicts)
	pathJSON, _ := json.Marshal(planned)
	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "intake",
		CreatedAt: util.Now(),
		Summary:   fmt.Sprintf("纳入 %d 个 skill（工具目录 → 仓库）", len(subIDs)),
		Ops:       allOps,
		Payload: map[string]string{
			"subPlans": string(subJSON), "conflicts": string(confJSON),
			"paths": string(pathJSON), "replace": map[bool]string{true: "true", false: ""}[replace],
		},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// IntakeApply runs the sub-plans in order. Each keeps its own checkpoint, so a
// later failure never rolls back an earlier successful item. On failure the
// intake plan is kept with the remaining sub-plans and can be retried with the
// same plan id — already-applied items replay their receipts and are skipped.
func (e *Engine) IntakeApply(planID string) (*IntakeApplyOut, error) {
	out := &IntakeApplyOut{Results: []IntakeItem{}}
	plan, _, err := e.planForApply(planID, "intake", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	subIDs := []string{}
	_ = json.Unmarshal([]byte(plan.Payload["subPlans"]), &subIDs)
	paths := []string{}
	_ = json.Unmarshal([]byte(plan.Payload["paths"]), &paths)
	conflicts := []IntakeConflict{}
	_ = json.Unmarshal([]byte(plan.Payload["conflicts"]), &conflicts)

	out.Requested = len(subIDs)
	failed := 0
	remainingIDs := []string{}
	remainingPaths := []string{}
	for i, id := range subIDs {
		res, itemErr := e.SkillAddApply(id)
		item := IntakeItem{Plan: id, OK: itemErr == nil}
		if i < len(paths) {
			item.Path = paths[i]
		}
		if itemErr != nil {
			failed++
			item.Error = itemErr.Error()
			remainingIDs = append(remainingIDs, id)
			if i < len(paths) {
				remainingPaths = append(remainingPaths, paths[i])
			}
		} else if res != nil {
			item.Skill, item.Linked, item.LinkNote = res.Skill, res.Linked, res.LinkNote
			item.Checkpoint = res.Checkpoint
			if res.IsAlreadyApplied() {
				item.AlreadyApplied = true
			}
		}
		out.Results = append(out.Results, item)
		e.emitEvent(model.EventProgress("", "item", "intake",
			fmt.Sprintf("纳入 %d/%d", len(out.Results), len(subIDs)), len(out.Results), len(subIDs)))
		// Stop at the first failure: a pending recovery transaction blocks every
		// later apply, so reporting the rest as "not tried" is the honest answer.
		if itemErr != nil {
			break
		}
	}
	out.Executed, out.Failed, out.Conflicts = len(out.Results), failed, conflicts

	if failed > 0 {
		subJSON, _ := json.Marshal(remainingIDs)
		pathJSON, _ := json.Marshal(remainingPaths)
		plan.Payload["subPlans"], plan.Payload["paths"] = string(subJSON), string(pathJSON)
		if err := e.Store.SavePlan(plan); err != nil {
			return nil, err
		}
		e.audit(txnEvent{Event: "intake.partial", Plan: planID, Failed: failed, Remaining: len(remainingIDs)})
		retryable := true
		out.Retryable = &retryable
		out.Hint = "同一个 plan id 再执行一次，只跑剩下的条目"
		return out, nil
	}
	e.audit(txnEvent{Event: "intake.apply", Plan: planID, Items: len(subIDs), Ops: len(plan.Ops)})
	e.finishApply(planID, out, nil)
	return out, nil
}

// ---------------------------------------------------------------- helpers

func hasString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func joinSkill(repo, name string) string { return repo + "/" + name }
