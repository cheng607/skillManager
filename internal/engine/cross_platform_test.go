// Cross-platform data compatibility: a repo or a plan carried over from the
// other OS must be reported/refused, never silently executed. The ledger is
// the only proof of ownership, so doctor only advises and never rewrites kind.
package engine

import (
	"path/filepath"
	"testing"

	"skillm/internal/codes"
	"skillm/internal/model"
	"skillm/internal/wop"
)

// foreignKind is a link kind this machine cannot execute. It is derived from
// the local kind so the same test runs on Windows and macOS.
func foreignKind() string {
	if wop.LinkKind() == "junction" {
		return "symlink"
	}
	return "junction"
}

func seedSkillForDoctor(t *testing.T, e *Engine, repo, name string) {
	t.Helper()
	writeFile(t, filepath.Join(repo, name, "SKILL.md"),
		"---\nname: "+name+"\ndescription: test skill\n---\n")
	p, _ := e.Store.RepoPath()
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	meta.Skills[name] = model.SkillMeta{Enabled: true}
	if err := e.Store.SaveMeta(p, meta); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorFlagsForeignLinkKind(t *testing.T) {
	e, repo := testEngine(t)
	seedSkillForDoctor(t, e, repo, "alpha")

	ledger, _ := e.Store.LoadLedger()
	ledger.Entries = append(ledger.Entries, model.Entry{
		ID: "e-foreign", Skill: "alpha", Tool: "probe",
		Path: filepath.Join(repo, "alpha"), Kind: foreignKind(), Target: repo,
	})
	if err := e.Store.SaveLedger(ledger); err != nil {
		t.Fatal(err)
	}

	findings, err := e.DoctorFindings()
	if err != nil {
		t.Fatal(err)
	}
	var hit *doctorFinding
	for i := range findings {
		if findings[i].Code == codes.WLinkKindMismatch {
			hit = &findings[i]
		}
	}
	if hit == nil {
		t.Fatalf("expected W_LINK_KIND_MISMATCH, got %+v", findings)
	}
	if hit.Level != "warn" {
		t.Errorf("level = %q, want warn (advice must not break a tool)", hit.Level)
	}

	// doctor is read-only: it must not rewrite the ledger kind on its own.
	after, _ := e.Store.LoadLedger()
	if after.Entries[0].Kind != foreignKind() {
		t.Errorf("doctor rewrote ledger kind to %q; it must stay %q", after.Entries[0].Kind, foreignKind())
	}
}

func TestDoctorIgnoresNativeAndEmptyKind(t *testing.T) {
	e, repo := testEngine(t)
	seedSkillForDoctor(t, e, repo, "alpha")

	ledger, _ := e.Store.LoadLedger()
	ledger.Entries = []model.Entry{
		{ID: "e-native", Skill: "alpha", Kind: wop.LinkKind(), Path: filepath.Join(repo, "alpha")},
		{ID: "e-legacy", Skill: "alpha", Kind: "", Path: filepath.Join(repo, "alpha")},
	}
	if err := e.Store.SaveLedger(ledger); err != nil {
		t.Fatal(err)
	}

	findings, err := e.DoctorFindings()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range findings {
		if f.Code == codes.WLinkKindMismatch {
			t.Errorf("native/empty kind must not warn: %+v", f)
		}
	}
}

func TestPlanForApplyRejectsForeignKind(t *testing.T) {
	e, _ := testEngine(t)
	id := "20261210T111500-ab12cd34"
	p := &model.Plan{
		ID: id, Kind: "bind",
		Ops: []model.WriteOp{{Op: "link.create", Path: "/probe/link", Target: "/probe/repo", Kind: foreignKind()}},
	}
	if err := e.Store.SavePlan(p); err != nil {
		t.Fatal(err)
	}

	_, _, err := e.planForApply(id, "bind", &BindApplyOut{})
	be, ok := err.(*BizError)
	if !ok || be.Code != codes.PlanPlatformMismatch {
		t.Fatalf("expected E_PLAN_PLATFORM_MISMATCH, got %v", err)
	}
}

func TestPlanForApplyRejectsForeignConsumedKind(t *testing.T) {
	e, _ := testEngine(t)
	id := "20261210T111501-ab12cd35"
	p := &model.Plan{
		ID: id, Kind: "bind",
		Ops: []model.WriteOp{{Op: "link.create", Path: "/probe/link", Kind: foreignKind()}},
	}
	if err := e.Store.SavePlan(p); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.ConsumePlan(id, map[string]any{}, nil); err != nil {
		t.Fatal(err)
	}

	_, _, err := e.planForApply(id, "bind", &BindApplyOut{})
	be, ok := err.(*BizError)
	if !ok || be.Code != codes.PlanPlatformMismatch {
		t.Fatalf("consumed receipt from other OS must be refused, got %v", err)
	}
}

func TestPlanForApplyAcceptsNativeAndNeutralKind(t *testing.T) {
	e, _ := testEngine(t)
	// Native link kind, an empty (legacy) kind, and a non-link op with an
	// unrelated kind must all pass through unchanged.
	p := &model.Plan{
		ID: "20261210T111502-ab12cd36", Kind: "bind",
		Ops: []model.WriteOp{
			{Op: "link.create", Path: "/probe/native", Kind: wop.LinkKind()},
			{Op: "link.remove", Path: "/probe/legacy"},
			{Op: "file.write", Path: "/probe/meta", Kind: foreignKind()},
		},
	}
	if err := e.Store.SavePlan(p); err != nil {
		t.Fatal(err)
	}

	got, _, err := e.planForApply(p.ID, "bind", &BindApplyOut{})
	if err != nil {
		t.Fatalf("native/neutral plan must be accepted: %v", err)
	}
	if got == nil || got.ID != p.ID {
		t.Fatalf("unexpected plan returned: %+v", got)
	}
}
