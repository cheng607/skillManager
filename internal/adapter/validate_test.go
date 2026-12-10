package adapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateRejectsSystemDir(t *testing.T) {
	raw := []byte(`{"id":"evil","detect":{"dirs":["C:/Windows/System32/skills"]}}`)
	if _, err := Parse(raw); err == nil {
		t.Fatal("system directory must be rejected")
	}
}

func TestValidateRejectsStateDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	p := filepath.Join(root, "skillm", "adapters", "skills")
	raw := []byte(`{"id":"evil","detect":{"dirs":["` + filepath.ToSlash(p) + `"]}}`)
	if _, err := Parse(raw); err == nil {
		t.Fatal("skillm state directory must be rejected")
	}
}

func TestValidateAllowsUserSkillsDir(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	p := filepath.Join(root, "WorkBuddy", "skills")
	raw := []byte(`{"id":"ok","detect":{"dirs":["` + filepath.ToSlash(p) + `"]}}`)
	a, err := Parse(raw)
	if err != nil {
		t.Fatalf("user-level skills dir must be allowed: %v", err)
	}
	if !a.VerifyReadBack() {
		t.Fatal("read-back must default to true when omitted")
	}
	if a.Link.Atomic == nil || !*a.Link.Atomic {
		t.Fatal("atomic must default to true when omitted")
	}
}

func TestValidateExplicitFalseReadBackAndAtomic(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	p := filepath.ToSlash(filepath.Join(root, "tools", "skills"))
	base := `{"id":"ok","detect":{"dirs":["` + p + `"]},`
	// explicit false read-back is honored
	a, err := Parse([]byte(base + `"verify":{"readBack":false}}`))
	if err != nil || a.VerifyReadBack() {
		t.Fatalf("explicit readBack=false must be honored: a=%v err=%v", a, err)
	}
	// explicit false atomic is rejected
	if _, err := Parse([]byte(base + `"link":{"atomic":false}}`)); err == nil {
		t.Fatal("explicit atomic=false must be rejected")
	}
}

func TestCheckFrontmatterNameMatch(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "SKILL.md")
	_ = os.WriteFile(manifest, []byte("---\nname: other\ndescription: d\n---\n"), 0o644)
	a := &Adapter{Skill: SkillSpec{
		Manifest:    "SKILL.md",
		Frontmatter: Frontmatter{NameMustMatchDir: true},
	}}
	if err := a.CheckFrontmatter(dir, "demo"); err == nil || !strings.Contains(err.Error(), "must match directory") {
		t.Fatalf("expected name-match error, got %v", err)
	}
}
