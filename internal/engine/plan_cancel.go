// Plan cancellation removes preview files that will never be applied,
// including the sub-plans created by a batch preview.
package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"skillm/internal/codes"
	"strings"
)

// PlanCancel drops a plan and every sub-plan it owns. A missing plan is only
// tolerated when an id was actually given — there is nothing left to cancel —
// but an empty id is a usage error, not a silent success.
func (e *Engine) PlanCancel(planID string) (map[string]any, error) {
	planID = strings.TrimSpace(planID)
	if planID == "" {
		return nil, errf(codes.Usage, "plan cancel 需要 --plan <id>")
	}
	lock, err := e.Store.AcquireLock("plan.cancel " + planID)
	if err != nil {
		return nil, err
	}
	defer lock.Release()

	removed := 0
	p, err := e.Store.LoadPlan(planID)
	switch {
	case err != nil && strings.HasPrefix(err.Error(), string(codes.Usage)):
		// A malformed id is a usage error, not "already cancelled": reporting
		// success for "../../meta" would hide the typo.
		return nil, err
	case err == nil:
		if p.Kind == "batch" {
			var subs []string
			if json.Unmarshal([]byte(p.Payload["subPlans"]), &subs) == nil {
				for _, id := range subs {
					if err := e.Store.DropPlan(id); err == nil {
						removed++
					} else if !os.IsNotExist(err) {
						return nil, err
					}
				}
			}
		}
		if err := e.Store.DropPlan(planID); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		removed++
	}
	e.Store.AppendLog(map[string]any{
		"event": "plan.cancel", "plan": planID, "removed": removed,
	})
	return map[string]any{"cancelled": planID, "removed": removed}, nil
}

// PlanList returns live preview ids so stale plans can be inspected and
// cancelled instead of accumulating unnoticed in the state directory.
func (e *Engine) PlanList() (map[string]any, error) {
	entries, err := os.ReadDir(e.Store.PlansDir)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for _, en := range entries {
		if !en.IsDir() && filepath.Ext(en.Name()) == ".json" {
			ids = append(ids, en.Name()[:len(en.Name())-len(".json")])
		}
	}
	if ids == nil {
		ids = []string{}
	}
	return map[string]any{"plans": ids, "count": len(ids)}, nil
}
