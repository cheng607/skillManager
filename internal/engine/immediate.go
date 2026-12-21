// Immediate commands still go through the same write protocol as reviewed
// plans: global lock, recovery guard, WriteOp, backup, audit transaction,
// checkpoint and a persisted plan so a crash can be compensated.
package engine

import (
	"encoding/json"
	"os"
	"path/filepath"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// jsonBytes renders a value exactly the way WriteJSONAtomic writes it.
func jsonBytes(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// applyImmediate commits a short write atomically. build runs while the
// global lock is held and returns the WriteOps to execute. verify, when set,
// re-reads the result before the checkpoint is written.
func (e *Engine) applyImmediate(kind, summary string, build func(backupDir string) ([]model.WriteOp, error), verify func() error) (string, error) {
	cpID := util.CheckpointID()
	backupDir := filepath.Join(e.Store.BackupsDir, cpID)
	if e.DryRun {
		// Preview: build runs its prechecks and produces the exact ops, but no
		// directory, plan, audit line or checkpoint is written.
		if err := e.recoveryPending(); err != nil {
			return "", err
		}
		ops, err := build(backupDir)
		if err != nil {
			return "", err
		}
		e.Preview = &model.Plan{
			ID: "", Kind: kind, CreatedAt: util.Now(), Summary: summary, Ops: ops,
			Payload: map[string]string{"action": kind, "dryRun": "true"},
		}
		return "", nil
	}
	lock, err := e.Store.AcquireLock("immediate " + kind)
	if err != nil {
		return "", err
	}
	defer lock.Release()
	if err := e.guardRecovery(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	ops, err := build(backupDir)
	if err != nil {
		return "", err
	}
	if len(ops) == 0 {
		return "", nil
	}
	plan := &model.Plan{
		ID: cpID, Kind: kind, CreatedAt: util.Now(),
		Summary: summary, Ops: ops,
		Payload: map[string]string{"action": kind},
	}
	if err := e.Store.SavePlan(plan); err != nil {
		return "", err
	}
	t, err := e.beginTxn(kind, cpID, len(ops))
	if err != nil {
		return "", err
	}
	done, execErr := wop.ExecuteTracked(ops, e.log, func(i, n int, op model.WriteOp, phase string) {
		t.Op(i, op, phase)
	})
	if execErr != nil {
		return "", e.failTxn(t, done, kind+".execute", execErr)
	}
	if verify != nil {
		if err := verify(); err != nil {
			return "", e.failTxn(t, done, kind+".verify", err)
		}
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return "", e.failTxn(t, done, kind+".loadLedger", err)
	}
	lh, _ := util.HashJSON(l)
	cp := model.Checkpoint{
		ID: cpID, At: util.Now(), Summary: summary,
		Forward: ops, BackupDir: backupDir,
		PostState: model.PostState{LedgerHash: lh},
		Payload:   map[string]string{"action": kind},
	}
	if err := e.Store.SaveCheckpoint(&cp); err != nil {
		return "", e.failTxn(t, done, kind+".checkpoint", err)
	}
	t.Done(cpID)
	if err := e.Store.DropPlan(cpID); err != nil {
		e.log("warn: consumption of immediate plan failed: " + err.Error())
	}
	e.audit(txnEvent{Event: kind + ".apply", Checkpoint: cpID})
	return cpID, nil
}

// planKindMismatch explains that the id belongs to another command. It names
// both kinds so the user can tell which command the id is for.
func planKindMismatch(id, got, want string) error {
	return errf(codes.PlanStale, "plan %s is a %s plan, not %s %s plan", id, got, article(want), want)
}

// planLinkKindMismatch returns the first link kind in a plan that cannot be
// executed on this machine, or "" when the plan is platform-neutral. kind is a
// platform fact (junction on Windows, symlink on macOS): a plan carried over
// from the other OS would try to create the wrong link type. Only link ops
// carry a platform kind; an empty kind is an older plan written before the
// field existed and is treated as neutral rather than rejected.
func planLinkKindMismatch(p *model.Plan) string {
	local := wop.LinkKind()
	for _, op := range p.Ops {
		if (op.Op == "link.create" || op.Op == "link.remove") && op.Kind != "" && op.Kind != local {
			return op.Kind
		}
	}
	return ""
}

func planPlatformMismatch(id, foreign string) error {
	return errf(codes.PlanPlatformMismatch,
		"plan %s was written for %s links, but this machine uses %s; re-preview here", id, foreign, wop.LinkKind())
}

func article(kind string) string {
	if kind == "" {
		return "a"
	}
	switch kind[0] {
	case 'a', 'e', 'i', 'o', 'u':
		return "an"
	}
	return "a"
}

// planForApply loads a plan, or decodes its receipt into replay when the same
// plan was already applied. Re-applying is idempotent by design: the outcome
// is replayed instead of re-executing (and possibly duplicating) its writes.
//
// A nil plan means "already applied": replay then holds the receipt marked as
// alreadyApplied. Decoding instead of handing back a generic map keeps the
// answer in the shape this build documents, even when the receipt was written
// by an older one.
func (e *Engine) planForApply(id, kind string, replay any) (*model.Plan, []model.Warning, error) {
	p, err := e.Store.LoadPlan(id)
	if err == nil {
		if p.Kind != kind {
			return nil, nil, planKindMismatch(id, p.Kind, kind)
		}
		if foreign := planLinkKindMismatch(p); foreign != "" {
			return nil, nil, planPlatformMismatch(id, foreign)
		}
		return p, nil, nil
	}
	c, consumedErr := e.Store.LoadConsumedPlan(id)
	if consumedErr == nil {
		if c.Plan.Kind != kind {
			return nil, nil, planKindMismatch(id, c.Plan.Kind, kind)
		}
		if foreign := planLinkKindMismatch(&c.Plan); foreign != "" {
			return nil, nil, planPlatformMismatch(id, foreign)
		}
		if len(c.Result) > 0 {
			// Best effort: a receipt from an older build may carry fields this
			// one no longer has, and losing them is better than failing a
			// legitimate "already applied" answer.
			_ = json.Unmarshal(c.Result, replay)
		}
		if m, ok := replay.(Replayed); ok {
			m.MarkReplay()
		}
		return nil, c.Warnings, nil
	}
	return nil, nil, err
}

// finishApply records a successful apply as a receipt instead of deleting all
// trace of the plan, so a later duplicate apply can be answered idempotently.
func (e *Engine) finishApply(planID string, result any, warnings []model.Warning) {
	if err := e.Store.ConsumePlan(planID, result, warnings); err != nil {
		e.log("warn: recording apply receipt failed: " + err.Error())
	}
}

// savePlan persists a plan unless the engine is previewing. In dry-run the plan
// keeps its generated id in memory but nothing lands on disk, so the id is not
// resolvable later — the CLI reports dryRun instead of a planId.
func (e *Engine) savePlan(p *model.Plan) error {
	if e.DryRun {
		e.Preview = p
		return nil
	}
	return e.Store.SavePlan(p)
}

// applyPlan is the single dispatcher behind --yes: it applies a plan the same
// command just produced, so "one shot" and "two phase" share one executor.
// The result is `any` because the executor, not the dispatcher, owns the shape.
func (e *Engine) applyPlan(kind, planID string, deleteOld bool) (any, []model.Warning, error) {
	switch kind {
	case "skill.add", "skill.remove":
		res, err := e.SkillApply(planID)
		return res, nil, err
	case "bind":
		return e.BindApply(planID)
	case "unbind":
		res, err := e.UnbindApply(planID)
		return res, nil, err
	case "restore":
		res, err := e.CheckpointApply(planID)
		return res, nil, err
	case "batch":
		res, err := e.BatchApply(planID)
		return res, nil, err
	case "intake":
		res, err := e.IntakeApply(planID)
		return res, nil, err
	case "repo.move":
		return e.RepoMoveApply(planID, deleteOld)
	case "recovery":
		res, err := e.RecoveryApply(planID)
		return res, nil, err
	}
	return nil, nil, errf(codes.Usage, "plan kind %q cannot be applied automatically", kind)
}

// PlanOutcome renders the result of a plan-producing command. With --dry-run it
// drops the (unpersisted) plan id; with --yes it applies the plan immediately.
func (e *Engine) PlanOutcome(kind string, p *model.Plan, preview *PlanPreview, warns []model.Warning, dryRun, yes, deleteOld bool) (any, string, []model.Warning, error) {
	if dryRun {
		preview.DryRun = true
		return preview, "", warns, nil
	}
	if yes {
		res, applyWarns, err := e.applyPlan(kind, p.ID, deleteOld)
		if err != nil {
			return nil, p.ID, nil, err
		}
		if m, ok := res.(interface{ MarkApplied(string) }); ok {
			m.MarkApplied(p.ID)
		}
		if applyWarns == nil {
			applyWarns = warns
		}
		return res, "", applyWarns, nil
	}
	return preview, p.ID, warns, nil
}

// mutateMeta changes meta.json under the full write protocol.
func (e *Engine) mutateMeta(kind, summary string, fn func(*model.Meta) error) (string, error) {
	return e.applyImmediate(kind, summary, func(backupDir string) ([]model.WriteOp, error) {
		p, err := e.Store.RepoPath()
		if err != nil {
			return nil, err
		}
		meta, err := e.Store.LoadMeta(p)
		if err != nil {
			return nil, err
		}
		if err := fn(meta); err != nil {
			return nil, err
		}
		b, err := jsonBytes(meta)
		if err != nil {
			return nil, err
		}
		metaPath := filepath.Join(p, ".skillm", "meta.json")
		op := model.WriteOp{
			Op: "file.write", Path: metaPath, Content: string(b),
			Backup: &model.BackupInfo{From: metaPath, To: filepath.Join(backupDir, "meta.json")},
			Note:   summary,
		}
		if _, err := os.Lstat(metaPath); os.IsNotExist(err) {
			op.Precheck.NotExists = true
		}
		return []model.WriteOp{op}, nil
	}, nil)
}
