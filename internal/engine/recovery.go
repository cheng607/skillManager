// Crash recovery: detect half-finished transactions from the audit log and
// require an explicit human choice. The engine never decides on its own.
package engine

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// txnEvent is one line of the audit log. It is the type for both directions:
// transactions and the few non-transactional events (batch, plan, adapter) are
// appended as this struct, and the same struct is what recovery decodes. Events
// are append-only; a transaction is pending when txn.start exists without a
// matching terminal event.
type txnEvent struct {
	Event      string `json:"event"`
	Txn        string `json:"txn,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Plan       string `json:"plan,omitempty"`
	Index      int    `json:"index,omitempty"`
	Total      int    `json:"total,omitempty"`
	Op         string `json:"op,omitempty"`
	Phase      string `json:"phase,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
	Reason     string `json:"reason,omitempty"`
	At         string `json:"at,omitempty"`
	// Fields used by the events that are not part of a transaction.
	ID        string `json:"id,omitempty"`
	Entry     string `json:"entry,omitempty"`
	From      string `json:"from,omitempty"`
	To        string `json:"to,omitempty"`
	By        string `json:"by,omitempty"`
	Items     int    `json:"items,omitempty"`
	Ops       int    `json:"ops,omitempty"`
	Failed    int    `json:"failed,omitempty"`
	Remaining int    `json:"remaining,omitempty"`
	Removed   int    `json:"removed,omitempty"`
}

// PendingTxn is the digest shown to the user on recovery.
type PendingTxn struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Plan      string `json:"plan"`
	StartedAt string `json:"startedAt"`
	Total     int    `json:"total"`
	Done      []int  `json:"done"`
	Undone    []int  `json:"undone,omitempty"`
	InFlight  int    `json:"inFlight,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// LockInfo describes the lock file, if any. Held is the authoritative value:
// metadata can outlive a crashed process even though Windows already freed it.
type LockInfo struct {
	PID    int    `json:"pid"`
	Reason string `json:"reason"`
	At     string `json:"at"`
	Alive  bool   `json:"alive"`
	Held   bool   `json:"held"`
}

// txn is a transaction audit handle created by beginTxn.
type txn struct {
	e     *Engine
	id    string
	kind  string
	total int
}

// auditSnapshot is a compacted prefix of the audit log. Everything in older
// log files has been folded into Events; Through/LineCount mark exactly how
// much of one file is already represented so future appends to that same file
// are still read. This bounds how much history guardRecovery replays.
type auditSnapshot struct {
	Through   string     `json:"through"`
	LineCount int        `json:"lineCount"`
	Events    []txnEvent `json:"events"`
	Archived  int        `json:"archived"`
}

func (e *Engine) snapshotPath() string {
	return filepath.Join(e.Store.LogsDir, "audit-snapshot.json")
}

func (e *Engine) loadSnapshot() (*auditSnapshot, bool) {
	var s auditSnapshot
	if err := util.ReadJSON(e.snapshotPath(), &s); err != nil {
		return nil, false
	}
	return &s, true
}

func auditLogNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, en := range entries {
		if !en.IsDir() && strings.HasSuffix(en.Name(), ".log") {
			names = append(names, en.Name())
		}
	}
	sort.Strings(names) // oldest first; later lines override earlier state
	return names
}

func countLines(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	if len(b) > 0 && b[len(b)-1] != '\n' {
		n++
	}
	return n
}

// readTxnEvents returns the audit events and the count of lines that could not
// be parsed. Malformed lines must never be silently dropped: a damaged
// txn.done line could otherwise turn a finished transaction into a phantom
// pending one (or hide a real one). The count is surfaced to the operator.
func (e *Engine) readTxnEvents() ([]txnEvent, int) {
	out := []txnEvent{}
	corrupt := 0
	if snap, ok := e.loadSnapshot(); ok {
		out = append(out, snap.Events...)
	}
	for _, name := range auditLogNames(e.Store.LogsDir) {
		skip := 0
		if snap, ok := e.loadSnapshot(); ok {
			if name < snap.Through {
				continue
			}
			if name == snap.Through {
				skip = snap.LineCount
			}
		}
		f, err := os.Open(filepath.Join(e.Store.LogsDir, name))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		line := 0
		for sc.Scan() {
			line++
			if line <= skip {
				continue
			}
			text := strings.TrimSpace(sc.Text())
			if text == "" {
				continue
			}
			var ev txnEvent
			if json.Unmarshal(sc.Bytes(), &ev) != nil || ev.Event == "" {
				corrupt++
				continue
			}
			out = append(out, ev)
		}
		f.Close()
	}
	return out, corrupt
}

// compactLogs folds fully-settled transactions into one snapshot and drops
// the superseded log files. It must be called while the global write lock is
// held. Snapshots are written atomically, and today's log is never deleted,
// so a crash at any point leaves a readable (at worst duplicated) history.
func (e *Engine) compactLogs() {
	names := auditLogNames(e.Store.LogsDir)
	if len(names) == 0 {
		return
	}
	snap, hasSnap := e.loadSnapshot()
	latest := names[len(names)-1]
	if hasSnap && snap.Through == latest &&
		countLines(filepath.Join(e.Store.LogsDir, latest))-snap.LineCount < 500 {
		return // nothing substantial to fold since the last compaction
	}
	events, _ := e.readTxnEvents()
	pending := map[string]bool{}
	for _, ev := range events {
		switch ev.Event {
		case "txn.start":
			pending[ev.Txn] = true
		case "txn.done", "txn.abort", "txn.keep", "txn.recovered":
			delete(pending, ev.Txn)
		}
	}
	keep := make([]txnEvent, 0, len(events))
	for _, ev := range events {
		if ev.Txn != "" && pending[ev.Txn] {
			keep = append(keep, ev)
		}
	}
	next := auditSnapshot{
		Through: latest, LineCount: countLines(filepath.Join(e.Store.LogsDir, latest)),
		Events: keep, Archived: len(events) - len(keep),
	}
	if err := util.WriteJSONAtomic(e.snapshotPath(), &next); err != nil {
		e.log("warn: audit compaction failed: " + err.Error())
		return
	}
	for _, name := range names {
		if name < latest {
			_ = os.Remove(filepath.Join(e.Store.LogsDir, name))
		}
	}
}

// writeTxnEvent records one transaction audit line. A failure is not cosmetic:
// recovery rebuilds in-flight transactions from these lines, so whoever calls
// this decides whether the loss is fatal (before a write) or only costs an
// audit record (after the write committed).
func (e *Engine) writeTxnEvent(ev txnEvent) error {
	if err := e.Store.AppendLog(ev); err != nil {
		return errf(codes.State, "写事务日志失败：%v", err)
	}
	return nil
}

// audit records a post-commit audit line. By this point the filesystem change
// has already been verified, so failing the command would report a failure for
// work that actually succeeded; a warning is the honest signal.
func (e *Engine) audit(ev txnEvent) {
	if err := e.Store.AppendLog(ev); err != nil {
		e.log("warn: 审计日志写入失败（本次改动已生效，恢复记录不完整）：" + err.Error())
	}
}

// warnLog records a best-effort audit line for mid-transaction events. Losing
// an op line narrows what recovery can explain, but the txn.start line already
// marks the transaction as pending, so the safety net still holds.
func (e *Engine) warnLog(ev txnEvent) {
	if err := e.Store.AppendLog(ev); err != nil {
		e.log("warn: 事务日志写入失败：" + err.Error())
	}
}

// beginTxn records the start of a write transaction. The plan ID doubles as
// the transaction ID so the persisted plan can always be found again.
//
// It returns an error because this is the one audit line whose loss breaks
// recovery: without "txn.start" a crash mid-write leaves nothing for doctor to
// find, and the next command would happily write on top of a half-applied
// state. Failing here is strictly safer than proceeding.
func (e *Engine) beginTxn(kind, planID string, total int) (*txn, error) {
	t := &txn{e: e, id: planID, kind: kind, total: total}
	if err := e.writeTxnEvent(txnEvent{
		Event: "txn.start", Txn: t.id, Kind: kind,
		Plan: planID, Total: total, At: util.Now(),
	}); err != nil {
		return nil, err
	}
	return t, nil
}

// Op writes one per-op audit line and emits a progress event to the shell.
func (t *txn) Op(index int, op model.WriteOp, phase string) {
	t.e.warnLog(txnEvent{
		Event: "txn.op", Txn: t.id, Index: index,
		Total: t.total, Op: op.Op, Phase: phase, At: util.Now(),
	})
	t.e.emitEvent(model.EventProgress(t.id, phase, op.Op,
		fmt.Sprintf("%s %s (%d/%d)", phase, op.Op, index+1, t.total), index+1, t.total))
}

func (t *txn) Done(checkpoint string) {
	t.e.warnLog(txnEvent{
		Event: "txn.done", Txn: t.id, Checkpoint: checkpoint, At: util.Now(),
	})
}

func (t *txn) Abort(reason string) {
	t.e.warnLog(txnEvent{
		Event: "txn.abort", Txn: t.id, Reason: reason, At: util.Now(),
	})
}

// pidAlive uses a query-only OpenProcess handle; it never signals the process.
func pidAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	k32 := syscall.NewLazyDLL("kernel32.dll")
	open := k32.NewProc("OpenProcess")
	h, _, _ := open.Call(uintptr(0x1000), 0, uintptr(pid)) // PROCESS_QUERY_LIMITED_INFORMATION
	if h == 0 {
		return false
	}
	closeP := k32.NewProc("CloseHandle")
	closeP.Call(h)
	return true
}

func (e *Engine) lockInfo() *LockInfo {
	pid, at, reason, ok := e.Store.LockOwner()
	if !ok {
		return nil
	}
	held := e.Store.LockHeld()
	return &LockInfo{PID: pid, At: at, Reason: reason, Held: held, Alive: held && pidAlive(pid)}
}

// RecoveryStatus lists transactions that never reached a terminal event.
func (e *Engine) RecoveryStatus() (*RecoveryStatusOut, error) {
	pending := map[string]*PendingTxn{}
	order := []string{}
	events, corrupt := e.readTxnEvents()
	for _, ev := range events {
		if ev.Event == "txn.start" {
			d := []int{}
			if _, ok := pending[ev.Txn]; !ok {
				order = append(order, ev.Txn)
			}
			// -1 means "no op in flight"; zero is a valid op index and must
			// not be mistaken for one.
			pending[ev.Txn] = &PendingTxn{
				ID: ev.Txn, Kind: ev.Kind, Plan: ev.Plan,
				StartedAt: ev.At, Total: ev.Total, Done: d, Undone: []int{}, InFlight: -1,
			}
			continue
		}
		p, ok := pending[ev.Txn]
		if !ok {
			continue
		}
		switch ev.Event {
		case "txn.op":
			if ev.Phase == "done" {
				found := false
				for _, i := range p.Done {
					if i == ev.Index {
						found = true
					}
				}
				if !found {
					p.Done = append(p.Done, ev.Index)
				}
			} else {
				p.InFlight = ev.Index
			}
		case "txn.undo":
			found := false
			for _, i := range p.Undone {
				if i == ev.Index {
					found = true
				}
			}
			if !found {
				p.Undone = append(p.Undone, ev.Index)
			}
		case "txn.done", "txn.abort", "txn.keep", "txn.recovered":
			delete(pending, ev.Txn)
		}
	}
	items := make([]PendingTxn, 0, len(pending))
	for _, id := range order {
		if p, ok := pending[id]; ok {
			sort.Ints(p.Done)
			sort.Ints(p.Undone)
			if len(p.Undone) > 0 {
				p.Hint = "部分补偿已完成；recover plan/apply 只处理剩余操作"
			} else {
				p.Hint = "恢复到操作前用 recover plan/apply；保留现状用 recover keep"
			}
			items = append(items, *p)
		}
	}
	sort.Slice(items, func(i, j int) bool { return items[i].StartedAt < items[j].StartedAt })
	lock := e.lockInfo()
	// OS-level locks die with the process, so leftover metadata alone must not
	// block every write. Only an unfinished transaction needs a human choice.
	return &RecoveryStatusOut{
		Pending: items, Count: len(items), Lock: lock,
		CorruptLines:  corrupt,
		NeedsRecovery: len(items) > 0,
	}, nil
}

// guardRecovery blocks normal writes until pending transactions are resolved.
func (e *Engine) guardRecovery() error {
	if err := e.recoveryPending(); err != nil {
		return err
	}
	// Fold settled history into a snapshot under the caller's write lock so
	// recovery replay stays bounded no matter how long the tool has been used.
	e.compactLogs()
	return nil
}

// recoveryPending is the read-only half of guardRecovery: it answers "may a
// write start now?" without touching the log, so a dry-run can report the same
// refusal a real apply would produce.
func (e *Engine) recoveryPending() error {
	st, err := e.RecoveryStatus()
	if err != nil {
		return err
	}
	if st.Count > 0 {
		be := errf(codes.RecoveryPending, "有 %d 个未完成的写事务，请先处理", st.Count)
		be.Hint = "skillm recover status 查看；recover plan/apply 回滚，或 recover keep 保留现状"
		return be
	}
	return nil
}

// clearDeadLock drops owner metadata only if no process holds the OS lock.
// A live lock is left alone; the following AcquireLock then reports E_LOCKED.
func (e *Engine) clearDeadLock() error {
	if e.Store.LockHeld() {
		return nil
	}
	if err := e.Store.ClearLockMetadata(); err != nil {
		// Another writer may have taken the lock between the two calls.
		if strings.Contains(err.Error(), "locked") {
			return nil
		}
		return err
	}
	return nil
}

// failTxn compensates the applied operations and closes the audit transaction.
// A fully compensated transaction ends with txn.abort and never blocks a later
// write. If compensation is partial, the transaction stays pending with txn.undo
// markers so recover plan/apply can finish the remaining work precisely.
func (e *Engine) failTxn(t *txn, done []model.WriteOp, stage string, cause error) error {
	var pending []int
	wop.RollbackTracked(done, e.log, func(index int, err error) {
		if err != nil {
			return
		}
		pending = append(pending, index)
		e.warnLog(txnEvent{
			Event: "txn.undo", Txn: t.id, Index: index, At: util.Now(),
		})
	})
	reason := fmt.Sprintf("%s: %v", stage, cause)
	if len(pending) == len(done) {
		t.Abort(reason + "; rolledBack")
		return cause
	}
	// Keep the transaction pending on purpose: the on-disk state is not back
	// at the pre-transaction state and silently marking it done would drift.
	e.warnLog(txnEvent{
		Event: "txn.blocked", Txn: t.id, Reason: reason, At: util.Now(),
	})
	be := errf(codes.RecoveryPending, "%s；部分补偿失败，需 recover plan/apply", reason)
	be.Hint = "skillm recover status 查看，再执行 recover plan/apply"
	return be
}

// RecoveryPlan builds a compensating plan for the completed ops of a pending
// transaction. Ops that never began are intentionally excluded.
func (e *Engine) RecoveryPlan(txnID string) (*model.Plan, error) {
	st, err := e.RecoveryStatus()
	if err != nil {
		return nil, err
	}
	var target *PendingTxn
	for i := range st.Pending {
		p := st.Pending[i]
		if p.ID == txnID {
			target = &p
			break
		}
	}
	if target == nil {
		return nil, errf(codes.PlanStale, "事务 %s 没有待恢复状态", txnID)
	}
	plan, err := e.Store.LoadPlan(target.Plan)
	if err != nil {
		be := errf(codes.PlanStale, "事务 %s 的预演已丢失，无法自动回滚", txnID)
		be.Hint = "按 recover status 显示的路径手动处理，然后 recover keep"
		return nil, be
	}
	undone := map[int]bool{}
	for _, idx := range target.Undone {
		undone[idx] = true
	}
	// A begin event without a done event means the op may have partially
	// written to disk. It must be compensated too, otherwise repo.move's
	// dir.copy crash leaves an untracked replica behind.
	indices := append([]int{}, target.Done...)
	if target.InFlight >= 0 && !undone[target.InFlight] {
		seen := false
		for _, idx := range indices {
			if idx == target.InFlight {
				seen = true
			}
		}
		if !seen {
			indices = append(indices, target.InFlight)
		}
	}
	sort.Ints(indices)
	forward := make([]model.WriteOp, 0, len(indices))
	for _, idx := range indices {
		if undone[idx] || idx < 0 || idx >= len(plan.Ops) {
			continue
		}
		forward = append(forward, plan.Ops[idx])
	}
	if len(forward) == 0 {
		return nil, errf(codes.PlanStale, "事务 %s 没有需要补偿的操作；用 recover keep 保留现状", txnID)
	}
	synthetic := &model.Checkpoint{
		ID: txnID, Forward: forward, Payload: plan.Payload,
	}
	inverse, err := e.inverseOps(synthetic)
	if err != nil {
		return nil, err
	}
	p := &model.Plan{
		ID: util.Stamp(time.Now()) + "-" + util.ShortID(), Kind: "recovery",
		CreatedAt: util.Now(), Summary: "恢复事务 " + txnID,
		Ops: inverse,
		Payload: map[string]string{
			"txn": txnID, "origin": target.Plan, "action": "recovery",
		},
	}
	if err := e.savePlan(p); err != nil {
		return nil, err
	}
	return p, nil
}

// RecoveryApply executes a recovery plan. It does not touch the ledger: the
// crashed transaction never committed one.
func (e *Engine) RecoveryApply(planID string) (*RecoveryApplyOut, error) {
	out := &RecoveryApplyOut{}
	plan, _, err := e.planForApply(planID, "recovery", out)
	if err != nil {
		return nil, err
	}
	if plan == nil {
		return out, nil
	}
	if err := e.clearDeadLock(); err != nil {
		return nil, err
	}
	lock, err := e.Store.AcquireLock("recover.apply " + planID)
	if err != nil {
		return nil, err
	}
	defer lock.Release()

	t, err := e.beginTxn("recovery", planID, len(plan.Ops))
	if err != nil {
		return nil, err
	}
	done, execErr := wop.ExecuteTracked(plan.Ops, e.log, func(i, total int, op model.WriteOp, phase string) {
		t.Op(i, op, phase)
	})
	if execErr != nil {
		return nil, e.failTxn(t, done, "recover.execute", execErr)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		return nil, e.failTxn(t, done, "recover.loadLedger", err)
	}
	lh, _ := util.HashJSON(l)
	cpID := util.CheckpointID()
	_ = os.MkdirAll(filepath.Join(e.Store.BackupsDir, cpID), 0o755)
	cp := model.Checkpoint{
		ID: cpID, At: util.Now(), Summary: "崩溃恢复 " + plan.Payload["txn"],
		Forward: plan.Ops, PostState: model.PostState{LedgerHash: lh},
		Payload: map[string]string{
			"action": "recovery", "txn": plan.Payload["txn"],
			"origin": plan.Payload["origin"],
		},
	}
	if err := e.Store.SaveCheckpoint(&cp); err != nil {
		return nil, e.failTxn(t, done, "recover.saveCheckpoint", err)
	}
	origin := plan.Payload["txn"]
	e.warnLog(txnEvent{Event: "txn.recovered", Txn: origin, By: planID, At: util.Now()})
	t.Done(cpID)
	out.RecoveredTxn, out.Checkpoint = origin, cpID
	out.Ops, out.Verified = len(plan.Ops), true
	e.finishApply(planID, out, nil)
	e.audit(txnEvent{Event: "recover.apply", Txn: origin, Checkpoint: cpID})
	return out, nil
}

// RecoveryKeep explicitly accepts the on-disk state and clears a dead lock.
func (e *Engine) RecoveryKeep(txnID string) (*RecoveryKeepOut, error) {
	st, err := e.RecoveryStatus()
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range st.Pending {
		if p.ID == txnID {
			found = true
		}
	}
	if !found {
		if st.Count > 0 || e.Store.LockHeld() {
			return nil, errf(codes.PlanStale, "事务 %s 没有待处理状态", txnID)
		}
		// A killed process can leave lock metadata with no pending transaction.
		// There is nothing to keep, but the stale metadata still has to go.
		if err := e.clearDeadLock(); err != nil {
			return nil, err
		}
		return &RecoveryKeepOut{KeptTxn: txnID, LockCleared: true, Note: "no pending transaction"}, nil
	}
	// txn.keep is what clears the pending marker, so it has to land: reporting
	// "kept" while the line is missing would leave doctor blocking forever.
	if err := e.writeTxnEvent(txnEvent{Event: "txn.keep", Txn: txnID, Reason: "user chose to keep current state", At: util.Now()}); err != nil {
		return nil, err
	}
	if err := e.clearDeadLock(); err != nil {
		return nil, err
	}
	return &RecoveryKeepOut{KeptTxn: txnID, LockCleared: true}, nil
}
