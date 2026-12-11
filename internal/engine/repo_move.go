package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"skillm/internal/adapter"
	"skillm/internal/codes"
	"skillm/internal/hash"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// diskFreeBytes returns free bytes on the volume that would contain path.
// path need not exist; its volume root is enough.
func diskFreeBytes(path string) (uint64, error) {
	root := filepath.VolumeName(filepath.Clean(path))
	if root == "" {
		return 0, fmt.Errorf("cannot determine volume of %s", path)
	}
	if !strings.HasSuffix(root, string(os.PathSeparator)) {
		root += string(os.PathSeparator)
	}
	p, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		return 0, err
	}
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")
	var free, total, totalFree uint64
	r, _, e := proc.Call(uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&free)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&totalFree)))
	if r == 0 {
		return 0, e
	}
	return free, nil
}

func dirBytes(root string) int64 {
	var total int64
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	for _, en := range entries {
		full := filepath.Join(root, en.Name())
		if en.IsDir() {
			total += dirBytes(full)
			continue
		}
		if fi, err := en.Info(); err == nil {
			total += fi.Size()
		}
	}
	return total
}

// RepoMovePlan previews a whole-repository migration. It never writes.
func (e *Engine) RepoMovePlan(toRaw string) (*model.Plan, []model.Warning, error) {
	from, err := e.Store.RepoPath()
	if err != nil {
		return nil, nil, err
	}
	to, err := util.Abs(toRaw)
	if err != nil {
		return nil, nil, errf(codes.Usage, "invalid destination %q: %v", toRaw, err)
	}
	var warns []model.Warning
	if strings.HasPrefix(to, `\\`) {
		return nil, nil, errf(codes.UnsupportedLocation, "UNC/network paths cannot hold junctions: %s", to)
	}
	if util.SamePath(from, to) {
		return nil, nil, errf(codes.Usage, "destination equals current repository")
	}
	if rel, _ := filepath.Rel(from, to); !strings.HasPrefix(rel, "..") && rel != "." {
		return nil, nil, errf(codes.Usage, "destination %s is inside the repository", to)
	}
	if rel, _ := filepath.Rel(to, from); !strings.HasPrefix(rel, "..") && rel != "." {
		return nil, nil, errf(codes.Usage, "repository %s is inside the destination", from)
	}
	if _, err := os.Lstat(to); err == nil {
		return nil, nil, errf(codes.PrecheckFailed, "destination already exists: %s", to)
	}
	if strings.Contains(strings.ToLower(to), "onedrive") {
		warns = append(warns, model.Warning{Code: codes.WSyncFolder, Msg: "destination looks like a sync folder; junctions may be unreliable"})
	}

	size := dirBytes(from)
	free, ferr := diskFreeBytes(to)
	if ferr != nil {
		warns = append(warns, model.Warning{Code: codes.WDiskUnknown, Msg: "cannot read free space on destination volume: " + ferr.Error()})
	} else if free < uint64(size)*11/10 {
		return nil, nil, errf(codes.Insufficient, "need ~%d bytes, free %d bytes on destination", size, free)
	}

	srcHash, err := hash.ContentHash(from, nil)
	if err != nil {
		return nil, nil, err
	}
	r, err := e.Store.LoadRepo(from)
	if err != nil {
		return nil, nil, err
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, nil, err
	}
	if l.RepoID != "" && l.RepoID != r.ID {
		return nil, nil, errf(codes.RepoMismatch, "ledger belongs to another repo (%s != %s)", l.RepoID, r.ID)
	}
	oldLedgerHash, _ := util.HashJSON(l)

	c, err := e.Store.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	newC := *c
	newC.RepoPath = to
	cfgBytes, err := json.MarshalIndent(&newC, "", "  ")
	if err != nil {
		return nil, nil, err
	}

	newL := *l
	newL.Entries = append([]model.Entry{}, l.Entries...)
	for i := range newL.Entries {
		// Component-wise containment through util.Canonical, not a lowercased
		// string prefix: a repo reached through a junction, an 8.3 short name or
		// a subst drive would otherwise look "outside" and block the move.
		if !util.SamePath(filepath.Dir(newL.Entries[i].Target), from) && !insideDir(newL.Entries[i].Target, from) {
			return nil, nil, errf(codes.RepoMismatch, "entry %s points outside repo: %s", newL.Entries[i].ID, newL.Entries[i].Target)
		}
		newL.Entries[i].Target = filepath.Join(to, newL.Entries[i].Skill)
	}
	ledgerBytes, err := json.MarshalIndent(&newL, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	newLedgerHash, _ := util.HashJSON(&newL)

	cpID := util.CheckpointID()
	backupDir := filepath.Join(e.Store.BackupsDir, cpID, "repo.move")
	ops := []model.WriteOp{
		{
			Op: "dir.copy", Path: from, Target: to,
			Precheck: model.Precheck{TargetNotExists: true},
			Note:     fmt.Sprintf("复制仓库 %s → %s", from, to),
		},
		{
			Op: "file.write", Path: e.Store.ConfigPath, Content: string(cfgBytes),
			Backup: &model.BackupInfo{From: e.Store.ConfigPath, To: filepath.Join(backupDir, "config.json")},
			Note:   "config.repoPath → " + to,
		},
	}
	for _, en := range l.Entries {
		// A projection that is already gone needs no removal; only the create
		// half is planned, otherwise the precheck fails and a single hand-deleted
		// link blocks moving the whole repository.
		if pathExists(en.Path) {
			ops = append(ops,
				model.WriteOp{
					Op: "link.remove", Path: en.Path, Target: en.Target, Kind: "junction",
					Precheck: model.Precheck{IsJunction: true, Target: en.Target},
					Note:     "断开旧投影 " + en.Path,
				})
		}
		ops = append(ops,
			model.WriteOp{
				Op: "link.create", Path: en.Path, Target: filepath.Join(to, en.Skill), Kind: "junction",
				Precheck: model.Precheck{NotExists: true},
				Note:     fmt.Sprintf(`mklink /J "%s" "%s"`, en.Path, filepath.Join(to, en.Skill)),
			},
		)
	}
	ops = append(ops, model.WriteOp{
		Op: "file.write", Path: e.Store.LedgerPath, Content: string(ledgerBytes),
		Backup: &model.BackupInfo{From: e.Store.LedgerPath, To: filepath.Join(backupDir, "ledger.json")},
		Note:   "ledger.target → " + to,
	})

	plan := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "repo.move",
		CreatedAt: util.Now(), Summary: fmt.Sprintf("迁移仓库 %s → %s", from, to),
		Ops: ops,
		Payload: map[string]string{
			"from": from, "to": to, "repoId": r.ID, "srcHash": srcHash,
			"bytes": strconv.FormatInt(size, 10), "oldLedgerHash": oldLedgerHash,
			"newLedgerHash": newLedgerHash, "backupDir": backupDir,
		},
	}
	if err := e.savePlan(plan); err != nil {
		return nil, nil, err
	}
	return plan, warns, nil
}

// RepoMoveApply executes a repo.move plan with a two-phase transaction.
// deleteOld is an explicit confirmation; without it the old repository is
// left untouched as a safety net.
func (e *Engine) RepoMoveApply(planID string, deleteOld bool) (*RepoMoveOut, []model.Warning, error) {
	out := &RepoMoveOut{}
	plan, warns, err := e.planForApply(planID, "repo.move", out)
	if err != nil {
		return nil, nil, err
	}
	if plan == nil {
		return out, warns, nil
	}
	from, to := plan.Payload["from"], plan.Payload["to"]

	c, err := e.Store.LoadConfig()
	if err != nil {
		return nil, nil, err
	}
	if !util.SamePath(c.RepoPath, from) {
		return nil, nil, errf(codes.PlanStale, "config points at %s, plan expected %s", c.RepoPath, from)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, nil, err
	}
	lh, _ := util.HashJSON(l)
	if lh != plan.Payload["oldLedgerHash"] {
		return nil, nil, errf(codes.PlanStale, "ledger changed since plan %s was made", planID)
	}
	if _, err := os.Stat(filepath.Join(from, ".skillm", "repo.json")); err != nil {
		return nil, nil, errf(codes.RepoMissing, "source repository vanished: %s", from)
	}
	if _, err := os.Lstat(to); err == nil {
		return nil, nil, errf(codes.PrecheckFailed, "destination appeared since plan: %s", to)
	}

	lock, err := e.Store.AcquireLock("repo.move.apply " + planID)
	if err != nil {
		return nil, nil, err
	}
	defer lock.Release()
	if err := e.guardRecovery(); err != nil {
		return nil, nil, err
	}
	ops := append([]model.WriteOp{}, plan.Ops...)
	archiveOld := ""
	if deleteOld {
		// Archiving inside the transaction keeps the old repo recoverable from
		// the checkpoint. os.RemoveAll here was irreversible and its undo hint
		// could never work because the source path no longer existed.
		archiveOld = filepath.Join(plan.Payload["backupDir"], "old-repo")
		ops = append(ops, model.WriteOp{
			Op: "dir.move", Path: from, Target: archiveOld,
			Precheck: model.Precheck{TargetNotExists: true},
			Note:     fmt.Sprintf("归档旧仓库 %q → %q", from, archiveOld),
		})
	}
	t, err := e.beginTxn("repo.move", planID, len(ops))
	if err != nil {
		return nil, nil, err
	}
	applied := []model.WriteOp{}
	fail := func(stage string, cause error) (*RepoMoveOut, []model.Warning, error) {
		return nil, nil, e.failTxn(t, applied, stage, cause)
	}

	// Phase 1: copy and verify the replica before touching anything live.
	copyOp := ops[0]
	done1, err := wop.ExecuteTracked([]model.WriteOp{copyOp}, e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i, op, phase) })
	applied = append(applied, done1...)
	if err != nil {
		return fail("repo.move.copy", err)
	}
	copied, err := hash.ContentHash(to, nil)
	if err != nil || copied != plan.Payload["srcHash"] {
		return fail("repo.move.verifyReplica", errf(codes.VerifyFailed, "replica hash mismatch: got %s want %s (%v)", copied, plan.Payload["srcHash"], err))
	}
	e.log("repo.move: replica verified, switching projections")

	// Phase 2: config + junctions + ledger (+ optional archive), all compensatable.
	done2, err := wop.ExecuteTracked(ops[1:], e.log, func(i, n int, op model.WriteOp, phase string) { t.Op(i+1, op, phase) })
	applied = append(applied, done2...)
	if err != nil {
		return fail("repo.move.switch", err)
	}

	// Read-back verification through every new junction.
	newL, err := e.Store.LoadLedger()
	if err != nil {
		return fail("repo.move.loadLedger", err)
	}
	for _, en := range newL.Entries {
		if !wop.IsJunction(en.Path) {
			return fail("repo.move.verifyLink", errf(codes.VerifyFailed, "%s is not a junction after move", en.Path))
		}
		gotTarget, terr := wop.ReadTarget(en.Path)
		if terr != nil || !util.SamePath(gotTarget, en.Target) {
			return fail("repo.move.verifyTarget", errf(codes.VerifyFailed, "junction %s target mismatch: got %q want %q", en.Path, gotTarget, en.Target))
		}
		var ignore []string
		if a, e2 := adapter.Load(en.Tool); e2 == nil {
			ignore = a.Skill.Ignore
		}
		gotHash, herr := hash.ContentHash(en.Path, ignore)
		if herr != nil || gotHash != en.ContentHash {
			return fail("repo.move.verifyContent", errf(codes.VerifyFailed, "content hash mismatch through %s: got %s want %s", en.Path, gotHash, en.ContentHash))
		}
	}
	c2, err := e.Store.LoadConfig()
	if err != nil || !util.SamePath(c2.RepoPath, to) {
		return fail("repo.move.verifyConfig", errf(codes.VerifyFailed, "config does not point at new repo"))
	}

	// Commit: the checkpoint records the whole switch, including the archive.
	cpID := util.CheckpointID()
	cp := model.Checkpoint{
		ID: cpID, At: util.Now(), Summary: "仓库迁移 " + from + " → " + to,
		Forward: ops, PostState: model.PostState{LedgerHash: plan.Payload["newLedgerHash"]},
		Payload: map[string]string{
			"action": "repo.move", "from": from, "to": to,
			"repoId": plan.Payload["repoId"], "backupDir": plan.Payload["backupDir"],
			"srcHash": plan.Payload["srcHash"], "bytes": plan.Payload["bytes"],
			"archivedOld": archiveOld,
		},
	}
	if err := e.Store.SaveCheckpoint(&cp); err != nil {
		return fail("repo.move.saveCheckpoint", err)
	}
	t.Done(cpID)
	out.From, out.To, out.Checkpoint = from, to, cpID
	out.Verified, out.Projections = true, len(newL.Entries)
	out.Bytes, out.ContentHash = plan.Payload["bytes"], plan.Payload["srcHash"]
	out.OldRepo, out.OldRepoRemoved, out.OldRepoArchived = from, false, archiveOld
	out.Undo = "checkpoint restore " + cpID + " → checkpoint apply"
	e.finishApply(planID, out, warns)
	e.audit(txnEvent{
		Event: "repo.move.apply", ID: planID, From: from, To: to, Checkpoint: cpID,
	})
	return out, warns, nil
}
