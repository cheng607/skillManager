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
	conflicts := []map[string]any{}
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
			conflicts = append(conflicts, map[string]any{"skill": s, "code": code, "msg": msg})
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
func (e *Engine) BatchApply(planID string) (map[string]any, error) {
	plan, replay, _, err := e.planForApply(planID, "batch")
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return replay, nil
	}
	subIDs := []string{}
	_ = json.Unmarshal([]byte(plan.Payload["subPlans"]), &subIDs)
	conflicts := []map[string]any{}
	_ = json.Unmarshal([]byte(plan.Payload["conflicts"]), &conflicts)

	results := []map[string]any{}
	failed := 0
	remaining := []string{}
	for _, id := range subIDs {
		var res map[string]any
		var itemErr error
		already := false
		switch plan.Payload["op"] {
		case "bind":
			r, _, e2 := e.BindApply(id)
			res, itemErr = r, e2
			already = r != nil && r["alreadyApplied"] == true
		case "unbind":
			res, itemErr = e.UnbindApply(id)
			already = res != nil && res["alreadyApplied"] == true
		case "remove":
			res, itemErr = e.SkillApply(id)
			already = res != nil && res["alreadyApplied"] == true
		}
		item := map[string]any{"plan": id, "ok": itemErr == nil}
		if itemErr != nil {
			failed++
			item["error"] = itemErr.Error()
			remaining = append(remaining, id)
		} else {
			if already {
				item["alreadyApplied"] = true
			}
			item["result"] = res
		}
		results = append(results, item)
		e.emitEvent(map[string]any{
			"event": "progress", "step": len(results), "total": len(subIDs),
			"phase": "item", "op": plan.Payload["op"],
			"msg": fmt.Sprintf("batch %d/%d", len(results), len(subIDs)),
		})
		// Stop at the first failure: a later item may depend on it, and a
		// pending recovery transaction would block every subsequent apply.
		if itemErr != nil {
			break
		}
	}

	result := map[string]any{
		"op": plan.Payload["op"], "requested": len(strings.Split(plan.Payload["skills"], ",")),
		"executed": len(results), "failed": failed,
		"conflicts": conflicts, "results": results,
	}
	if failed > 0 {
		// Keep the batch plan so the caller can retry the remaining items.
		subJSON, _ := json.Marshal(remaining)
		confJSON, _ := json.Marshal(conflicts)
		plan.Payload["subPlans"] = string(subJSON)
		plan.Payload["conflicts"] = string(confJSON)
		if err := e.Store.SavePlan(plan); err != nil {
			return nil, err
		}
		e.Store.AppendLog(map[string]any{
			"event": "batch.partial", "plan": planID, "failed": failed, "remaining": len(remaining),
		})
		result["retryable"] = true
		result["hint"] = "re-run batch apply with the same plan id to finish remaining items"
		return result, nil
	}
	e.Store.AppendLog(map[string]any{
		"event": "batch.apply", "plan": planID, "items": len(subIDs),
		"ops": len(plan.Ops),
	})
	e.finishApply(planID, result, nil)
	return result, nil
}
