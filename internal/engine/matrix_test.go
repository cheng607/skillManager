package engine

import (
	"path/filepath"
	"testing"
)

// matrixCell finds the cell for one skill in one tool column.
func matrixCell(t *testing.T, out *MatrixOut, skill, tool string) (string, bool) {
	t.Helper()
	ci := -1
	for i, c := range out.Tools {
		if c.ID == tool {
			ci = i
			break
		}
	}
	if ci < 0 {
		t.Fatalf("tool %q missing from columns", tool)
	}
	for _, r := range out.Rows {
		if r.Skill != skill {
			continue
		}
		if len(r.Cells) != len(out.Tools) {
			t.Fatalf("row %q has %d cells for %d columns", skill, len(r.Cells), len(out.Tools))
		}
		return r.Cells[ci], true
	}
	return "", false
}

// The matrix has to answer three questions at once: what is bound, what is only
// in a tool directory, and what the repo has that this tool never got.
func TestMatrixFoldsEffectiveIntoRowsAndColumns(t *testing.T) {
	e, _ := testEngine(t)
	skillsDir := t.TempDir()
	writeFakeAdapter(t, "fake", skillsDir)
	for _, name := range []string{"demo", "other"} {
		if _, err := e.SkillNew(name, "when to use it"); err != nil {
			t.Fatal(err)
		}
	}
	p, _, err := e.BindPlan("demo", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.BindApply(p.ID); err != nil {
		t.Fatal(err)
	}
	// A skill that exists only inside the tool directory: the duplicate the
	// matrix is supposed to expose.
	foreign := filepath.Join(skillsDir, "outside")
	writeSkillDir(t, foreign, "outside", "lives only here")

	out, err := e.Matrix()
	if err != nil {
		t.Fatal(err)
	}
	if !out.RepoReady {
		t.Fatal("repo should be readable")
	}
	if len(out.Tools) < 2 {
		t.Fatalf("matrix should have more than the fake column, got %d", len(out.Tools))
	}

	if got, ok := matrixCell(t, out, "demo", "fake"); !ok || got != cellEffective {
		t.Fatalf("demo/fake = %q (found %v), want effective", got, ok)
	}
	if got, ok := matrixCell(t, out, "other", "fake"); !ok || got != cellMissing {
		t.Fatalf("other/fake = %q (found %v), want missing", got, ok)
	}
	if got, ok := matrixCell(t, out, "outside", "fake"); !ok || got != cellForeign {
		t.Fatalf("outside/fake = %q (found %v), want foreign", got, ok)
	}

	// A row that only exists in a tool directory must not claim to be a repo
	// skill: Enabled is a repository fact.
	for _, r := range out.Rows {
		if r.Skill == "outside" && (r.InRepo || r.Enabled) {
			t.Fatalf("foreign row claims repo membership: %+v", r)
		}
	}
	// Columns that could not be probed still exist, so "not there" stays visible.
	found := false
	for _, c := range out.Tools {
		if !c.Detected {
			found = true
		}
	}
	if !found {
		t.Log("every adapter on this machine is detected; unknown-column case untested")
	}
}

func TestMatrixDisabledSkillIsNotATodo(t *testing.T) {
	e, _ := testEngine(t)
	skillsDir := t.TempDir()
	writeFakeAdapter(t, "fake", skillsDir)
	if _, err := e.SkillNew("parked", "not loaded anywhere"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SkillEnable("parked", false); err != nil {
		t.Fatal(err)
	}
	out, err := e.Matrix()
	if err != nil {
		t.Fatal(err)
	}
	got, ok := matrixCell(t, out, "parked", "fake")
	if !ok {
		t.Fatal("disabled repo skill should still have a row")
	}
	if got != cellDisabled {
		t.Fatalf("parked/fake = %q, want disabled", got)
	}
}
