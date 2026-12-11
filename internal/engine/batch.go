// Batch operations are thin aggregators: every item still goes through the
// same plan/apply protocol and keeps its own checkpoint. No shortcuts.
package engine

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
)

// BatchPlan prepares one plan per requested skill and merges their write ops
// for review. Items that cannot be planned are reported as conflicts instead
// of aborting the whole batch.
func (e *Engine) BatchPlan(rawSkills, tool, op string) (*model.Plan, error) {
	if strings.TrimSpace(rawSkills) == "" {
		return nil, errf(codes.Usage, "--skills is required (comma separated)")
	}
	if op != "bind" && op != "unbind" && op != "remove" {
		return nil, errf(codes.Usage, "--op must be bind, unbind or remove")
	}
	seen := map[string]bool{}
	skills := []string{}
	for _, s := range strings.Split(rawSkills, ",") {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			skills = append(skills, s)
		}
	}
	if len(skills) == 0 {
		return nil, errf(codes.Usage, "no skills given")
	}

	allOps := []model.WriteOp{}
	subIDs := []string{}
	conflicts := []BatchConflict{}
	for _, s := range skills {
		var p *model.Plan
		var err error
		switch op {
		case "bind":
			p, _, err = e.BindPlan(s, tool)
		case "unbind":
			p, err = e.UnbindPlan(s, tool)
		case "remove":
			p, err = e.SkillRemovePlan(s)
		}
		if err != nil {
			code, msg := codes.BatchItem, err.Error()
			if be, ok := err.(*BizError); ok {
				code = be.Code
			}
			conflicts = append(conflicts, BatchConflict{Skill: s, Code: code, Msg: msg})
			continue
		}
		allOps = append(allOps, p.Ops...)
		subIDs = append(subIDs, p.ID)
	}
	if len(subIDs) == 0 {
		be := errf(codes.PrecheckFailed, "batch has no executable items: %d conflict(s)", len(conflicts))
		be.Hint = "resolve the listed conflicts and re-run the batch"
		return nil, be
	}
	idsJSON, _ := json.Marshal(subIDs)
	confJSON, _ := json.Marshal(conflicts)
	p := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "batch",
		CreatedAt: util.Now(),
		Summary:   fmt.Sprintf("批量 %s %d 个 skill", op, len(subIDs)),
		Ops:       allOps,
		Payload: map[string]string{
			"op": op, "tool": tool,
			"subPlans": string(idsJSON), "conflicts": string(confJSON),
			"skills": strings.Join(skills, ","),
		},
	}
	if err := e.savePlan(p); err != nil {
		return nil, err
	}
	return p, nil
}

// BatchApply runs the sub-plans in order. Each keeps its own checkpoint, so a
// later failure never rolls back an earlier successful item. When an item
// fails, the batch plan is kept with the remaining sub-plans so the same plan
// can be retried: already-applied items replay their receipts and are skipped.
func (e *Engine) BatchApply(planID string) (*BatchApplyOut, error) {
	out := &BatchApplyOut{}
	plan, _, err := e.planForApply(planID, "batch", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	subIDs := []string{}
	_ = json.Unmarshal([]byte(plan.Payload["subPlans"]), &subIDs)
	conflicts := []BatchConflict{}
	_ = json.Unmarshal([]byte(plan.Payload["conflicts"]), &conflicts)

	results := []BatchItem{}
	failed := 0
	remaining := []string{}
	for _, id := range subIDs {
		var res any
		var itemErr error
		switch plan.Payload["op"] {
		case "bind":
			r, _, e2 := e.BindApply(id)
			res, itemErr = r, e2
		case "unbind":
			res, itemErr = e.UnbindApply(id)
		case "remove":
			res, itemErr = e.SkillApply(id)
		}
		item := BatchItem{Plan: id, OK: itemErr == nil}
		if itemErr != nil {
			failed++
			item.Error = itemErr.Error()
			remaining = append(remaining, id)
		} else {
			if m, ok := res.(interface{ IsAlreadyApplied() bool }); ok && m.IsAlreadyApplied() {
				item.AlreadyApplied = true
			}
			item.Result = res
		}
		results = append(results, item)
		e.emitEvent(model.EventProgress("", "item", plan.Payload["op"],
			fmt.Sprintf("batch %d/%d", len(results), len(subIDs)), len(results), len(subIDs)))
		// Stop at the first failure: a later item may depend on it, and a
		// pending recovery transaction would block every subsequent apply.
		if itemErr != nil {
			break
		}
	}

	out.Op = plan.Payload["op"]
	out.Requested = len(strings.Split(plan.Payload["skills"], ","))
	out.Executed, out.Failed = len(results), failed
	out.Conflicts, out.Results = conflicts, results
	if failed > 0 {
		// Keep the batch plan so the caller can retry the remaining items.
		subJSON, _ := json.Marshal(remaining)
		confJSON, _ := json.Marshal(conflicts)
		plan.Payload["subPlans"] = string(subJSON)
		plan.Payload["conflicts"] = string(confJSON)
		if err := e.Store.SavePlan(plan); err != nil {
			return nil, err
		}
		e.Store.AppendLog(txnEvent{
			Event: "batch.partial", Plan: planID, Failed: failed, Remaining: len(remaining),
		})
		retryable := true
		out.Retryable = &retryable
		out.Hint = "re-run batch apply with the same plan id to finish remaining items"
		return out, nil
	}
	e.Store.AppendLog(txnEvent{
		Event: "batch.apply", Plan: planID, Items: len(subIDs), Ops: len(plan.Ops),
	})
	e.finishApply(planID, out, nil)
	return out, nil
}
