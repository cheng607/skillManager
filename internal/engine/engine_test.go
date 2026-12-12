package engine

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"skillm/internal/adapter"
	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// testEngine isolates every state file under t.TempDir via LOCALAPPDATA.
func testEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	e, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "repo")
	if _, err := e.RepoInit(repo, false); err != nil {
		t.Fatal(err)
	}
	return e, repo
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// --- plan generation -------------------------------------------------------

func TestSkillAddPlanCreatesMoveOp(t *testing.T) {
	e, repo := testEngine(t)
	src := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(src, "SKILL.md"), "---\nname: demo\n---\n# Demo\n")

	p, err := e.SkillAddPlan(src, "demo", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ops) != 1 || p.Ops[0].Op != "dir.move" {
		t.Fatalf("expected one dir.move op, got %+v", p.Ops)
	}
	want := filepath.Join(repo, "demo")
	if !util.SamePath(p.Payload["target"], want) {
		t.Fatalf("target = %q, want %q", p.Payload["target"], want)
	}
	if !p.Ops[0].Precheck.TargetNotExists {
		t.Fatal("plan must refuse to overwrite an existing target")
	}
}

func TestSkillAddPlanRefusesExistingName(t *testing.T) {
	e, repo := testEngine(t)
	writeFile(t, filepath.Join(repo, "taken", "SKILL.md"), "# taken")
	src := filepath.Join(t.TempDir(), "other")
	writeFile(t, filepath.Join(src, "SKILL.md"), "# other")
	if _, err := e.SkillAddPlan(src, "taken", true, false); err == nil {
		t.Fatal("expected a duplicate-name failure")
	}
}

func TestBatchPlanReportsConflictsWithoutAborting(t *testing.T) {
	e, _ := testEngine(t)
	writeFile(t, filepath.Join(e.mustRepoPath(), "ok", "SKILL.md"), "# ok")
	p, err := e.BatchPlan("ok,missing", "", "remove")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Ops) != 1 {
		t.Fatalf("expected only the valid item in the batch, got %d ops", len(p.Ops))
	}
	if p.Payload["conflicts"] == "" || p.Payload["conflicts"] == "[]" {
		t.Fatal("missing item should be reported as a conflict")
	}
}

// --- restore conflict detection -------------------------------------------

func TestCheckpointConflictsDetectLedgerDrift(t *testing.T) {
	e, _ := testEngine(t)
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	cp := &model.Checkpoint{ID: "x", PostState: model.PostState{LedgerHash: "stale"}}
	got := e.checkpointConflicts(cp, l)
	if len(got) == 0 || got[0].Code != "E_LEDGER_DRIFT" {
		t.Fatalf("expected E_LEDGER_DRIFT, got %+v", got)
	}
}

func TestCheckpointConflictsDetectMissingLink(t *testing.T) {
	e, _ := testEngine(t)
	l, _ := e.Store.LoadLedger()
	lh, _ := util.HashJSON(l)
	missing := filepath.Join(t.TempDir(), "gone")
	cp := &model.Checkpoint{
		ID: "x", PostState: model.PostState{LedgerHash: lh},
		Forward: []model.WriteOp{{Op: "link.create", Path: missing, Target: t.TempDir()}},
	}
	got := e.checkpointConflicts(cp, l)
	if len(got) == 0 || got[0].Code != "E_LINK_MISSING" {
		t.Fatalf("expected E_LINK_MISSING, got %+v", got)
	}
}

func TestCheckpointConflictsDetectFileDrift(t *testing.T) {
	e, _ := testEngine(t)
	l, _ := e.Store.LoadLedger()
	lh, _ := util.HashJSON(l)
	path := filepath.Join(t.TempDir(), "config.json")
	writeFile(t, path, "changed")
	cp := &model.Checkpoint{
		ID: "x", PostState: model.PostState{LedgerHash: lh},
		Forward: []model.WriteOp{{Op: "file.write", Path: path, Content: "original"}},
	}
	got := e.checkpointConflicts(cp, l)
	if len(got) == 0 || got[0].Code != "E_FILE_DRIFT" {
		t.Fatalf("expected E_FILE_DRIFT, got %+v", got)
	}
}

func TestInverseOpsReversesOrder(t *testing.T) {
	e, _ := testEngine(t)
	cp := &model.Checkpoint{ID: "x", Forward: []model.WriteOp{
		{Op: "link.create", Path: "/a", Target: "/b"},
		{Op: "dir.move", Path: "/c", Target: "/d"},
	}}
	inv, err := e.inverseOps(cp)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv) != 2 || inv[0].Op != "dir.move" || inv[1].Op != "link.remove" {
		t.Fatalf("wrong inverse sequence: %+v", inv)
	}
	if inv[0].Path != "/d" || inv[0].Target != "/c" {
		t.Fatalf("dir.move was not reversed: %+v", inv[0])
	}
}

// --- crash recovery --------------------------------------------------------

func TestRecoveryStatusReadsAuditLog(t *testing.T) {
	e, _ := testEngine(t)
	at := time.Now().Format(time.RFC3339)
	mustLog := func(ev txnEvent) {
		if err := e.Store.AppendLog(ev); err != nil {
			t.Fatalf("append audit line: %v", err)
		}
	}
	mustLog(txnEvent{Event: "txn.start", Txn: "t1", Kind: "bind", Plan: "p1", Total: 2, At: at})
	mustLog(txnEvent{Event: "txn.op", Txn: "t1", Index: 0, Phase: "done", Op: "link.create", At: at})
	mustLog(txnEvent{Event: "txn.op", Txn: "t1", Index: 1, Phase: "begin", Op: "link.create", At: at})

	st, err := e.RecoveryStatus()
	if err != nil {
		t.Fatal(err)
	}
	if st.Count != 1 {
		t.Fatalf("expected 1 pending transaction, got %d", st.Count)
	}
	p := st.Pending[0]
	if len(p.Done) != 1 || p.Done[0] != 0 || p.InFlight != 1 {
		t.Fatalf("wrong partial state: %+v", p)
	}

	mustLog(txnEvent{Event: "txn.keep", Txn: "t1", At: at})
	st, _ = e.RecoveryStatus()
	if st.Count != 0 {
		t.Fatalf("terminal event did not clear pending state: %d", st.Count)
	}
}

func TestGuardRecoveryBlocksWrites(t *testing.T) {
	e, _ := testEngine(t)
	if err := e.Store.AppendLog(map[string]any{
		"event": "txn.start", "txn": "t2", "kind": "bind", "plan": "p2",
		"total": 1, "at": time.Now().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("append audit line: %v", err)
	}
	err := e.guardRecovery()
	if err == nil {
		t.Fatal("expected pending recovery to block writes")
	}
	be, ok := err.(*BizError)
	if !ok || be.Code != "E_RECOVERY_PENDING" {
		t.Fatalf("wrong error: %v", err)
	}
}

// A failed commit must undo the applied ops and write a terminal event, or
// every later write is blocked by a phantom pending transaction.
func TestFailTxnRollsBackAndDoesNotBlockLaterWrites(t *testing.T) {
	e, _ := testEngine(t)
	dir := filepath.Join(t.TempDir(), "created")
	ops := []model.WriteOp{
		{Op: "mkdir", Path: dir},
		{Op: "file.write", Path: filepath.Join(dir, "x.txt"), Content: "x"},
	}
	done, err := wop.Execute(ops, func(string) {})
	if err != nil || len(done) != 2 {
		t.Fatalf("setup execute: done=%d err=%v", len(done), err)
	}
	tx, err := e.beginTxn("test", "commit-failure", len(ops))
	if err != nil {
		t.Fatalf("begin txn: %v", err)
	}
	got := e.failTxn(tx, done, "saveLedger", errors.New("disk full"))
	if got == nil || !strings.Contains(got.Error(), "disk full") {
		t.Fatalf("want original commit error, got %v", got)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("applied operations were not rolled back: %v", err)
	}
	st, _ := e.RecoveryStatus()
	if st.Count != 0 {
		t.Fatalf("failure left a phantom pending transaction: %v", st)
	}
}

func TestRepeatedApplyReplaysReceipt(t *testing.T) {
	e, repo := testEngine(t)
	src := filepath.Join(t.TempDir(), "demo")
	writeFile(t, filepath.Join(src, "SKILL.md"), "---\nname: demo\ndescription: d\n---\n# demo\n")
	p, err := e.SkillAddPlan(src, "demo", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SkillApply(p.ID); err != nil {
		t.Fatal(err)
	}
	second, err := e.SkillApply(p.ID)
	if err != nil {
		t.Fatalf("repeat apply should be idempotent: %v", err)
	}
	if replayed, ok := second.(*SkillAddOut); !ok || !replayed.AlreadyApplied {
		t.Fatalf("expected replay flag, got %+v", second)
	}
	if _, statErr := os.Stat(filepath.Join(repo, "demo", "SKILL.md")); statErr != nil {
		t.Fatalf("original apply result missing: %v", statErr)
	}
}

func TestGroupMutationIsAuditedAndCheckpointed(t *testing.T) {
	e, _ := testEngine(t)
	if _, err := e.GroupCreate("work", "#123456"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.GroupList(); err != nil {
		t.Fatal(err)
	}
	var found bool
	events, _ := e.readTxnEvents()
	for _, cp := range events {
		if strings.HasPrefix(cp.Txn, "20") && cp.Event == "txn.done" {
			found = true
		}
	}
	if !found {
		t.Fatal("group mutation did not finish an audited transaction")
	}
	ids, err := e.Store.CheckpointPaths()
	if err != nil || len(ids) == 0 {
		t.Fatalf("group mutation did not write a checkpoint: %v", err)
	}
}

func TestPlanCancelRemovesSubPlans(t *testing.T) {
	e, _ := testEngine(t)
	src := filepath.Join(t.TempDir(), "a")
	writeFile(t, filepath.Join(src, "SKILL.md"), "---\nname: a\ndescription: d\n---\n# a\n")
	addPlan, err := e.SkillAddPlan(src, "a", true, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.SkillApply(addPlan.ID); err != nil {
		t.Fatal(err)
	}
	// The test repo has no adapter named "verify"; use a real built-in tool.
	plan, err := e.BatchPlan("a", "workbuddy", "remove")
	if err != nil {
		t.Fatalf("batch plan: %v", err)
	}
	var subs []string
	if err := json.Unmarshal([]byte(plan.Payload["subPlans"]), &subs); err != nil || len(subs) == 0 {
		t.Fatalf("no sub plans: %v", err)
	}
	res, err := e.PlanCancel(plan.ID)
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 2 {
		t.Fatalf("expected parent + sub plan removed, got %+v", res)
	}
	for _, id := range append(subs, plan.ID) {
		if _, err := e.Store.LoadPlan(id); err == nil {
			t.Fatalf("plan %s survived cancel", id)
		}
	}
}

// A built-in adapter cannot be deleted from the binary, so removal hides it and
// must also disconnect its projections instead of leaving orphan junctions.
func TestBuiltinAdapterRemoveDisconnectsAndRestores(t *testing.T) {
	e, repo := testEngine(t)
	skill := filepath.Join(repo, "demo")
	writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: demo\ndescription: d\n---\n# demo\n")
	toolDir := filepath.Join(t.TempDir(), "workbuddy-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(toolDir, "demo")
	if err := wop.CreateJunction(linkPath, skill); err != nil {
		t.Fatalf("junction: %v", err)
	}
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	l.Entries = append(l.Entries, model.Entry{
		ID: "demo@workbuddy", Skill: "demo", Tool: "workbuddy",
		Path: linkPath, Kind: "junction", Target: skill,
	})
	if err := e.Store.SaveLedger(l); err != nil {
		t.Fatal(err)
	}

	res, err := e.AdapterRemove("workbuddy", false)
	if err != nil {
		t.Fatalf("remove builtin: %v", err)
	}
	if res.Kind != "builtin" || !res.Restorable || res.Projections != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	if wop.IsJunction(linkPath) {
		t.Fatal("projection survived adapter removal")
	}
	l2, _ := e.Store.LoadLedger()
	for _, en := range l2.Entries {
		if en.Tool == "workbuddy" {
			t.Fatalf("ledger entry survived removal: %s", en.ID)
		}
	}
	for _, id := range adapter.All() {
		if id == "workbuddy" {
			t.Fatal("hidden builtin must not be listed as a tool")
		}
	}
	hidden, err := e.AdapterList()
	if err != nil {
		t.Fatal(err)
	}
	if len(hidden.Hidden) != 1 {
		t.Fatalf("expected one hidden adapter, got %+v", hidden.Hidden)
	}

	if _, err := e.AdapterRestore("workbuddy"); err != nil {
		t.Fatalf("restore: %v", err)
	}
	var found bool
	for _, id := range adapter.All() {
		if id == "workbuddy" {
			found = true
		}
	}
	if !found {
		t.Fatal("restored builtin is still missing from the tool list")
	}
}

// GroupDelete returns members to 未分组 instead of losing them.
func TestGroupDeleteUngroupsMembers(t *testing.T) {
	e, repo := testEngine(t)
	writeFile(t, filepath.Join(repo, "a", "SKILL.md"), "---\nname: a\ndescription: d\n---\n# a\n")
	if _, err := e.GroupCreate("work", "#123456"); err != nil {
		t.Fatal(err)
	}
	// Register the skill in meta first: meta.json is the source of truth for
	// group membership, and a bare directory is only discovered by SkillList.
	p, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	meta.Skills["a"] = model.SkillMeta{Enabled: true}
	if err := e.Store.SaveMeta(p, meta); err != nil {
		t.Fatal(err)
	}
	grp := "work"
	if _, err := e.SkillSetGroup("a", &grp); err != nil {
		t.Fatal(err)
	}
	if _, err := e.GroupDelete("work"); err != nil {
		t.Fatal(err)
	}
	p, err = e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	meta, err = e.Store.LoadMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	if m := meta.Skills["a"]; m.Group != nil {
		t.Fatalf("member still grouped: %v", *m.Group)
	}
	if len(meta.Groups) != 0 {
		t.Fatalf("group survived delete: %+v", meta.Groups)
	}
}
