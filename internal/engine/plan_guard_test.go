package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/model"
)

// errCode extracts the business code so tests assert on the contract, not text.
func errCode(err error) string {
	if err == nil {
		return ""
	}
	if be, ok := err.(*BizError); ok {
		return string(be.Code)
	}
	msg := err.Error()
	if i := strings.IndexByte(msg, ':'); i > 0 && strings.HasPrefix(msg, "E_") {
		return msg[:i]
	}
	return msg
}

// Every apply entry point takes a plan id. Empty must be a usage error, not a
// stale plan: the CLI reads the exit code to decide whether to retry.
func TestApplyRequiresPlanID(t *testing.T) {
	e, _ := testEngine(t)
	calls := map[string]func(string) error{
		"skill":      func(id string) error { _, err := e.SkillApply(id); return err },
		"bind":       func(id string) error { _, _, err := e.BindApply(id); return err },
		"unbind":     func(id string) error { _, err := e.UnbindApply(id); return err },
		"batch":      func(id string) error { _, err := e.BatchApply(id); return err },
		"repo.move":  func(id string) error { _, _, err := e.RepoMoveApply(id, false); return err },
		"recovery":   func(id string) error { _, err := e.RecoveryApply(id); return err },
		"checkpoint": func(id string) error { _, err := e.CheckpointApply(id); return err },
		"cancel":     func(id string) error { _, err := e.PlanCancel(id); return err },
	}
	for name, call := range calls {
		for _, id := range []string{"", "   ", "../meta"} {
			if got := errCode(call(id)); got != "E_USAGE" {
				t.Fatalf("%s(%q) = %q, want E_USAGE", name, id, got)
			}
		}
	}
}

// A mistyped tool id used to produce an empty report with ok:true, which reads
// exactly like "everything is fine".
func TestVerifyRejectsUnknownTool(t *testing.T) {
	e, _ := testEngine(t)
	if _, err := e.Verify("workbudy"); errCode(err) != "E_UNSUPPORTED_TOOL" {
		t.Fatalf("want E_UNSUPPORTED_TOOL, got %v", err)
	}
	// No tool filter still works and reports the real ledger.
	res, err := e.Verify("")
	if err != nil {
		t.Fatalf("unfiltered verify: %v", err)
	}
	if _, ok := res["entries"]; !ok {
		t.Fatalf("result has no entries: %v", res)
	}
}

// A tool whose adapter is gone but which still has projections must stay
// verifiable, otherwise drift in that tool would become invisible.
func TestVerifyKeepsLegacyLedgerTool(t *testing.T) {
	e, _ := testEngine(t)
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	l.Entries = append(l.Entries, model.Entry{
		ID: "ghost-demo", Skill: "demo", Tool: "ghosttool",
		Path: filepath.Join(t.TempDir(), "gone"), Target: "/nowhere", ContentHash: "deadbeef",
	})
	if err := e.Store.SaveLedger(l); err != nil {
		t.Fatal(err)
	}
	res, err := e.Verify("ghosttool")
	if err != nil {
		t.Fatalf("legacy tool must remain verifiable: %v", err)
	}
	if res["total"] != 1 {
		t.Fatalf("expected the ledger entry to be checked, got %v", res["total"])
	}
}

// --- git source precheck -----------------------------------------------------

// runGit executes git in dir with a fixed identity, failing the test on error.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	base := []string{"-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "init.defaultBranch=main"}
	cmd := exec.Command("git", append(base, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// gitFixture builds a local repository and returns its path. The test skips
// when git is unavailable, since the whole check is about git.
func gitFixture(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := filepath.Join(t.TempDir(), "upstream")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: demo\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-qm", "init")
	runGit(t, dir, "branch", "feature")
	return dir
}

// The plan used to promise a clone no matter what the URL was; the failure
// only appeared at apply time. Planning must be honest about it.
func TestSkillGitPlanValidatesSource(t *testing.T) {
	e, _ := testEngine(t)
	upstream := gitFixture(t)

	plain := filepath.Join(t.TempDir(), "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	before := planCount(t, e)

	cases := []struct {
		name string
		url  string
		ref  string
		want string
	}{
		{"plain folder", plain, "", "E_GIT_SOURCE"},
		{"wrong branch", upstream, "no-such-branch", "E_GIT_REF_NOT_FOUND"},
	}
	for _, c := range cases {
		if _, err := e.SkillGitPlan(c.url, "planned", c.ref); errCode(err) != c.want {
			t.Fatalf("%s: want %s, got %v", c.name, c.want, err)
		}
		if got := planCount(t, e); got != before {
			t.Fatalf("%s: a rejected plan was still written (%d -> %d)", c.name, before, got)
		}
	}

	// The happy path still produces a plan, including a tag/branch ref.
	p, err := e.SkillGitPlan(upstream, "planned", "feature")
	if err != nil {
		t.Fatalf("valid repo: %v", err)
	}
	if p.Payload["ref"] != "feature" {
		t.Fatalf("ref lost: %+v", p.Payload)
	}
	if got := planCount(t, e); got != before+1 {
		t.Fatalf("accepted plan not saved: %d -> %d", before, got)
	}
}

func planCount(t *testing.T, e *Engine) int {
	t.Helper()
	entries, err := os.ReadDir(e.Store.PlansDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0
		}
		t.Fatal(err)
	}
	n := 0
	for _, en := range entries {
		if strings.HasSuffix(en.Name(), ".json") {
			n++
		}
	}
	return n
}
