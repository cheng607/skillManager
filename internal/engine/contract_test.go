// Contract tests for the CLI-facing surface: documented flags, exit codes and
// the preview/one-shot modes. These are the promises README and 技术方案 make.
package engine

import (
	"os"
	"path/filepath"
	"testing"

	"skillm/internal/model"
)

func TestRepoInitRequiresExplicitPath(t *testing.T) {
	e, _ := testEngine(t)
	if _, err := e.RepoInit("", false); err == nil {
		t.Fatal("empty path must be refused: it used to initialize the working directory")
	} else if be, ok := err.(*BizError); !ok || be.Code != "E_USAGE" {
		t.Fatalf("expected E_USAGE, got %v", err)
	} else if be.Hint == "" {
		t.Fatal("refusal needs a hint pointing at --path / --here")
	}
}

func TestExitCodes(t *testing.T) {
	cases := map[string]int{
		"":                    ExitOK,
		"E_USAGE":             ExitUsage,
		"E_PLAN_STALE":        ExitNeedsHuman,
		"E_RECOVERY_PENDING":  ExitNeedsHuman,
		"E_PRECHECK_FAILED":   ExitNeedsHuman,
		"E_VERIFY_FAILED":     ExitNeedsHuman,
		"E_LEDGER_DRIFT":      ExitNeedsHuman,
		"E_NOT_FOUND":         ExitFailure,
		"E_FRONTMATTER":       ExitFailure,
		"E_UNSUPPORTED_OP":    ExitFailure,
		"E_LINK_OCCUPIED":     ExitNeedsHuman,
		"E_SOMETHING_DRIFTED": ExitNeedsHuman,
	}
	for code, want := range cases {
		if got := ExitCode(code); got != want {
			t.Errorf("ExitCode(%q) = %d, want %d", code, got, want)
		}
	}
}

func TestSkillListFilters(t *testing.T) {
	e, repo := testEngine(t)
	for _, name := range []string{"alpha", "beta", "gamma"} {
		writeFile(t, filepath.Join(repo, name, "SKILL.md"),
			"---\nname: "+name+"\ndescription: does "+name+" things\n---\n")
	}
	p, _ := e.Store.RepoPath()
	meta, err := e.Store.LoadMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	doc := "文档"
	meta.Skills["alpha"] = model.SkillMeta{Group: &doc, Tags: []string{"pdf"}, Enabled: true}
	meta.Skills["beta"] = model.SkillMeta{Enabled: false, Tags: []string{}}
	meta.Skills["gamma"] = model.SkillMeta{Enabled: true, Tags: []string{}}
	if err := e.Store.SaveMeta(p, meta); err != nil {
		t.Fatal(err)
	}

	all, err := e.SkillListFiltered(SkillListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if all.Count != 3 || all.Total != 3 {
		t.Fatalf("unfiltered count/total = %d/%d", all.Count, all.Total)
	}

	byGroup, _ := e.SkillListFiltered(SkillListFilter{Group: "文档"})
	if ids := idsOf(t, byGroup); len(ids) != 1 || ids[0] != "alpha" {
		t.Fatalf("group filter returned %v", ids)
	}

	ungrouped, _ := e.SkillListFiltered(SkillListFilter{Group: "未分组"})
	if ids := idsOf(t, ungrouped); len(ids) != 2 {
		t.Fatalf("ungrouped filter returned %v", ids)
	}

	off, _ := e.SkillListFiltered(SkillListFilter{State: "off"})
	if ids := idsOf(t, off); len(ids) != 1 || ids[0] != "beta" {
		t.Fatalf("state=off returned %v", ids)
	}

	on, _ := e.SkillListFiltered(SkillListFilter{State: "on"})
	if len(idsOf(t, on)) != 2 {
		t.Fatalf("state=on returned %v", idsOf(t, on))
	}

	q, _ := e.SkillListFiltered(SkillListFilter{Query: "PDF"})
	if ids := idsOf(t, q); len(ids) != 1 || ids[0] != "alpha" {
		t.Fatalf("query returned %v", ids)
	}
	// total stays the repo size so a UI can say "3 个中的 1 个".
	if q.Total != 3 {
		t.Fatalf("total = %d", q.Total)
	}

	none, _ := e.SkillListFiltered(SkillListFilter{State: "on", Query: "beta"})
	if ids := idsOf(t, none); len(ids) != 0 {
		t.Fatalf("combined filter returned %v", ids)
	}
}

func idsOf(t *testing.T, res *SkillListOut) []string {
	t.Helper()
	out := make([]string, 0, len(res.Skills))
	for _, it := range res.Skills {
		out = append(out, it.ID)
	}
	return out
}

// A dry-run must validate exactly like the real thing and touch nothing.
func TestDryRunWritesNothing(t *testing.T) {
	e, repo := testEngine(t)
	e.DryRun = true

	if _, err := e.SkillNew("ghost", "desc"); err != nil {
		t.Fatalf("dry-run must not fail on valid input: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, "ghost")); !os.IsNotExist(err) {
		t.Fatal("dry-run created a skill directory")
	}
	if e.Preview == nil || len(e.Preview.Ops) == 0 {
		t.Fatal("dry-run should expose the ops it would have run")
	}

	if _, err := e.GroupCreate("临时组", "#123456"); err != nil {
		t.Fatal(err)
	}
	groups, err := e.GroupList()
	if err != nil {
		t.Fatal(err)
	}
	if len(groups.Groups) != 0 {
		t.Fatal("dry-run wrote a group into meta.json")
	}

	// Validation still runs: a duplicate name is caught before any write.
	writeFile(t, filepath.Join(repo, "real", "SKILL.md"), "---\nname: real\ndescription: d\n---\n")
	if _, err := e.SkillNew("real", "d"); err == nil {
		t.Fatal("dry-run skipped the precheck")
	}
}

// --yes is one call: plan then apply, with the same guards and audit trail.
func TestPlanOutcomeYesApplies(t *testing.T) {
	e, repo := testEngine(t)
	toolDir := filepath.Join(t.TempDir(), "tool-skills")
	if err := os.MkdirAll(toolDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeToolAdapter(t, "t1", toolDir)
	writeFile(t, filepath.Join(repo, "demo", "SKILL.md"), "---\nname: demo\ndescription: d\n---\n")

	p, warns, err := e.BindPlan("demo", "t1")
	if err != nil {
		t.Fatal(err)
	}
	res, planID, _, err := e.PlanOutcome("bind", p,
		&PlanPreview{Summary: p.Summary, Ops: p.Ops}, warns, false, true, false)
	if err != nil {
		t.Fatalf("--yes apply failed: %v", err)
	}
	if planID != "" {
		t.Fatal("--yes should not hand back a plan to apply later")
	}
	out, ok := res.(*BindApplyOut)
	if !ok || !out.Applied || out.PlanID == "" {
		t.Fatalf("apply result = %#v", res)
	}
	link := filepath.Join(toolDir, "demo")
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == fi.Mode() {
		t.Fatalf("projection missing or not a junction: %v", err)
	}
}

// The block-scalar bug: description must be its text, not the indicator.
func TestBlockScalarSurvivesListAndShow(t *testing.T) {
	e, repo := testEngine(t)
	writeFile(t, filepath.Join(repo, "deck", "SKILL.md"),
		"---\nname: deck\ndescription: >-\n  Use this when the user\n  wants a slide deck.\n---\n")

	list, err := e.SkillList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Skills) != 1 {
		t.Fatalf("skills = %v", list.Skills)
	}
	if got := list.Skills[0].Description; got != "Use this when the user wants a slide deck." {
		t.Fatalf("list description = %q (block scalar was not folded)", got)
	}

	show, err := e.SkillShow("deck")
	if err != nil {
		t.Fatal(err)
	}
	if got := show.Frontmatter["description"]; got != "Use this when the user wants a slide deck." {
		t.Fatalf("show description = %q", got)
	}
	if len(show.Warnings) != 0 {
		t.Fatalf("warnings = %v", show.Warnings)
	}
}
