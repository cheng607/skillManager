package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/model"
	"skillm/internal/util"
	"skillm/internal/wop"
)

// A projection the user deleted by hand (Explorer, a cleanup script, another
// tool) used to be a permanent dead end: bind called the empty path "occupied
// by a foreign entry", unbind called it "externally replaced", skill disable
// planned a removal whose precheck could never pass, and repo move refused the
// same way — so the ledger row could never be cleared or healed. These tests
// pin the three states apart: missing (repair), replaced (refuse), healthy
// (idempotent).

// bindProbe binds skill "demo" to a throwaway adapter and returns the engine,
// the projection path and the skill directory.
func bindProbe(t *testing.T) (*Engine, string, string) {
	t.Helper()
	e, repo := testEngine(t)
	skill := filepath.Join(repo, "demo")
	writeFile(t, filepath.Join(skill, "SKILL.md"), "---\nname: demo\ndescription: d\n---\n# demo\n")
	// Register the skill the way `skill add` would: enable/disable reads meta.
	meta, err := e.Store.LoadMeta(repo)
	if err != nil {
		t.Fatal(err)
	}
	meta.Skills["demo"] = model.SkillMeta{Enabled: true}
	if err := e.Store.SaveMeta(repo, meta); err != nil {
		t.Fatal(err)
	}

	toolDir := filepath.Join(t.TempDir(), "probe-tool")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{
		"id": "probe", "name": "Probe", "version": 1,
		"detect":    map[string]any{"dirs": []string{toolDir}, "resolve": "none", "marker": "SKILL.md"},
		"skillsDir": "",
		"link":      map[string]any{"preferred": "junction", "fallback": []string{}, "entryKind": "dir", "atomic": true},
		"skill": map[string]any{
			"manifest":    "SKILL.md",
			"frontmatter": map[string]any{"required": []string{"name", "description"}, "optional": []string{}, "nameMustMatchDir": true},
			"ignore":      []string{},
		},
		"verify":  map[string]any{"readBack": true, "requireParsableFrontmatter": true},
		"disable": map[string]any{"mode": "unlink"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.AdapterSave(raw); err != nil {
		t.Fatalf("adapter save: %v", err)
	}
	p, _, err := e.BindPlan("demo", "probe")
	if err != nil {
		t.Fatalf("bind plan: %v", err)
	}
	if _, _, err := e.BindApply(p.ID); err != nil {
		t.Fatalf("bind apply: %v", err)
	}
	link := filepath.Join(toolDir, "demo")
	if !wop.IsJunction(link) {
		t.Fatal("fixture did not create a junction")
	}
	return e, link, skill
}

// ledgerIDs is the set of entry ids currently in the ledger.
func ledgerIDs(t *testing.T, e *Engine) []string {
	t.Helper()
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(l.Entries))
	for _, en := range l.Entries {
		ids = append(ids, en.ID)
	}
	return ids
}

func TestUnbindWritesOffMissingProjection(t *testing.T) {
	e, link, _ := bindProbe(t)
	if err := wop.RemoveLink(link); err != nil {
		t.Fatalf("simulate a hand-deleted projection: %v", err)
	}

	plan, err := e.UnbindPlan("demo", "probe")
	if err != nil {
		t.Fatalf("unbind must not refuse a missing projection: %v", err)
	}
	if len(plan.Ops) != 0 {
		t.Fatalf("nothing to remove, yet the plan carries %d op(s): %+v", len(plan.Ops), plan.Ops)
	}
	if !strings.Contains(plan.Summary, "销账") {
		t.Fatalf("summary should say it is a write-off, got %q", plan.Summary)
	}
	if _, err := e.UnbindApply(plan.ID); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if ids := ledgerIDs(t, e); len(ids) != 0 {
		t.Fatalf("ledger row survived the write-off: %v", ids)
	}
	ver, err := e.Verify("")
	if err != nil {
		t.Fatal(err)
	}
	if ver.Total != 0 {
		t.Fatalf("verify still sees %d entr(ies)", ver.Total)
	}
}

func TestBindRepairsMissingProjection(t *testing.T) {
	e, link, _ := bindProbe(t)
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}

	plan, _, err := e.BindPlan("demo", "probe")
	if err != nil {
		t.Fatalf("bind must repair, not refuse: %v", err)
	}
	if len(plan.Ops) != 1 || plan.Ops[0].Op != "link.create" {
		t.Fatalf("repair plan should be a single link.create, got %+v", plan.Ops)
	}
	if !strings.Contains(plan.Summary, "重建") {
		t.Fatalf("summary should announce a repair, got %q", plan.Summary)
	}
	if _, _, err := e.BindApply(plan.ID); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !wop.IsJunction(link) {
		t.Fatal("junction was not re-created")
	}
	// Repair rewrites the row, it must not append a second one.
	if ids := ledgerIDs(t, e); len(ids) != 1 {
		t.Fatalf("ledger should hold exactly one row, got %v", ids)
	}
	ver, err := e.Verify("")
	if err != nil {
		t.Fatal(err)
	}
	if ver.Total != 1 || ver.OK != 1 || ver.Bad != 0 {
		t.Fatalf("verify after repair: %+v", ver)
	}
}

func TestSkillDisableToleratesMissingProjection(t *testing.T) {
	e, link, _ := bindProbe(t)
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}
	res, err := e.SkillEnable("demo", false)
	if err != nil {
		t.Fatalf("disable must not fail on a missing projection: %v", err)
	}
	if res.Enabled {
		t.Fatal("result still says enabled")
	}
	if ids := ledgerIDs(t, e); len(ids) != 0 {
		t.Fatalf("ledger row survived disable: %v", ids)
	}
}

func TestRepoMoveToleratesMissingProjection(t *testing.T) {
	e, link, _ := bindProbe(t)
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}
	repo, err := e.Store.RepoPath()
	if err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(filepath.Dir(repo), "repo-moved")
	plan, _, err := e.RepoMovePlan(to)
	if err != nil {
		t.Fatalf("repo move must not be blocked by a missing projection: %v", err)
	}
	for _, op := range plan.Ops {
		if op.Op == "link.remove" && util.SamePath(op.Path, link) {
			t.Fatalf("planned a removal for a projection that is already gone: %+v", op)
		}
	}
	if _, _, err := e.RepoMoveApply(plan.ID, false); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !wop.IsJunction(link) {
		t.Fatal("projection was not rebuilt against the new repository")
	}
}

// A junction pointing somewhere else (repository moved by hand, link re-created
// by another tool) is the same dead end with a link still in place. The path is
// ours per the ledger, so both bind and unbind may act on it.
func TestBindRepointsRetargetedJunction(t *testing.T) {
	e, link, _ := bindProbe(t)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}
	if err := wop.CreateJunction(link, elsewhere); err != nil {
		t.Fatal(err)
	}

	plan, _, err := e.BindPlan("demo", "probe")
	if err != nil {
		t.Fatalf("a retargeted junction should be repairable: %v", err)
	}
	if len(plan.Ops) != 2 || plan.Ops[0].Op != "link.remove" || plan.Ops[1].Op != "link.create" {
		t.Fatalf("expected remove+create, got %+v", plan.Ops)
	}
	if !strings.Contains(plan.Summary, "曾指向别处") {
		t.Fatalf("summary should say why it is being rebuilt, got %q", plan.Summary)
	}
	if _, _, err := e.BindApply(plan.ID); err != nil {
		t.Fatalf("apply: %v", err)
	}
	got, err := wop.ReadTarget(link)
	if err != nil {
		t.Fatal(err)
	}
	repo, _ := e.Store.RepoPath()
	if !util.SamePath(got, filepath.Join(repo, "demo")) {
		t.Fatalf("link still points at %q", got)
	}
	if ids := ledgerIDs(t, e); len(ids) != 1 {
		t.Fatalf("repair must not duplicate the ledger row: %v", ids)
	}
}

func TestUnbindRemovesRetargetedJunction(t *testing.T) {
	e, link, _ := bindProbe(t)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}
	if err := wop.CreateJunction(link, elsewhere); err != nil {
		t.Fatal(err)
	}

	plan, err := e.UnbindPlan("demo", "probe")
	if err != nil {
		t.Fatalf("unbind must be able to clear a retargeted row: %v", err)
	}
	if len(plan.Ops) != 1 || plan.Ops[0].Op != "link.remove" {
		t.Fatalf("expected a single removal, got %+v", plan.Ops)
	}
	// The op records the target it actually had, so a rollback can restore it.
	if !util.SamePath(plan.Ops[0].Target, elsewhere) {
		t.Fatalf("op target should be the real one (%q), got %q", elsewhere, plan.Ops[0].Target)
	}
	if _, err := e.UnbindApply(plan.ID); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if wop.IsJunction(link) {
		t.Fatal("link survived unbind")
	}
	if ids := ledgerIDs(t, e); len(ids) != 0 {
		t.Fatalf("ledger row survived: %v", ids)
	}
}

func TestSkillDisableRemovesRetargetedJunction(t *testing.T) {
	e, link, _ := bindProbe(t)
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.MkdirAll(elsewhere, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}
	if err := wop.CreateJunction(link, elsewhere); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SkillEnable("demo", false); err != nil {
		t.Fatalf("disable must clear a retargeted projection: %v", err)
	}
	if wop.IsJunction(link) {
		t.Fatal("link survived disable")
	}
	if ids := ledgerIDs(t, e); len(ids) != 0 {
		t.Fatalf("ledger row survived: %v", ids)
	}
}

// The repair path must not swallow the case it was never meant to cover: a real
// directory sitting where the projection belongs is still a conflict.
func TestBindStillRefusesForeignEntry(t *testing.T) {
	e, link, _ := bindProbe(t)
	if err := wop.RemoveLink(link); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(link, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(link, "SKILL.md"), "---\nname: demo\ndescription: someone else\n---\n")

	if _, _, err := e.BindPlan("demo", "probe"); err == nil {
		t.Fatal("a foreign directory at the projection path must still be refused")
	} else if be, ok := err.(*BizError); !ok || be.Code != "E_PRECHECK_FAILED" {
		t.Fatalf("expected E_PRECHECK_FAILED, got %v", err)
	}

	if _, err := e.UnbindPlan("demo", "probe"); err == nil {
		t.Fatal("unbind must not delete a directory it does not own")
	} else if be, ok := err.(*BizError); !ok || be.Hint == "" {
		t.Fatalf("refusal needs a hint telling the user what to do, got %v", err)
	}
}
