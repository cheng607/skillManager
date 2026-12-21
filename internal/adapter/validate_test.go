package adapter

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestValidateRejectsSystemDir(t *testing.T) {
	dirs := []string{"C:/Windows/System32/skills"}
	if runtime.GOOS != "windows" {
		// macOS has no drive letters; the OS-owned roots are the equivalent.
		dirs = []string{"/System/Library/skills", "/Library/Application Support/skills"}
	}
	for _, dir := range dirs {
		t.Run(dir, func(t *testing.T) {
			raw := []byte(`{"id":"evil","detect":{"dirs":["` + dir + `"]}}`)
			if _, err := Parse(raw); err == nil {
				t.Fatal("system directory must be rejected")
			}
		})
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

// The v2 fields exist so an adapter can describe tools that do not fit "one
// global skills dir". Each one gets a rejection test because a schema that
// accepts anything describes nothing.
func TestValidateLinkModes(t *testing.T) {
	base := `{"id":"m","detect":{"dirs":["C:/Users/x/.tool/skills"]},%s}`
	if _, err := Parse([]byte(fmt.Sprintf(base, `"link":{"preferred":"copy"}`))); err != nil {
		t.Fatalf("copy must be accepted as a declared mode: %v", err)
	}
	if _, err := Parse([]byte(fmt.Sprintf(base, `"link":{"preferred":"hardlink"}`))); err == nil {
		t.Fatal("unknown link mode must be rejected")
	}
}

func TestValidateProjectDirsStayInsideRoot(t *testing.T) {
	base := `{"id":"p","detect":{"dirs":["C:/Users/x/.tool/skills"],"projectDirs":["%s"]}}`
	for _, bad := range []string{"../escape", "/abs/path", "C:/abs", "%COMPUTED%/x"} {
		if _, err := Parse([]byte(fmt.Sprintf(base, bad))); err == nil {
			t.Fatalf("projectDirs must reject %q", bad)
		}
	}
	for _, ok := range []string{".tool/skills", "sub/dir/skills"} {
		if _, err := Parse([]byte(fmt.Sprintf(base, ok))); err != nil {
			t.Fatalf("projectDirs must accept %q: %v", ok, err)
		}
	}
}

func TestValidateScanAndScope(t *testing.T) {
	base := `{"id":"s","detect":{"dirs":["C:/Users/x/.tool/skills"]}%s}`
	if _, err := Parse([]byte(fmt.Sprintf(base, `,"scan":{"maxDepth":0}`))); err != nil {
		t.Fatalf("maxDepth 0 must default to 1: %v", err)
	}
	if _, err := Parse([]byte(fmt.Sprintf(base, `,"scan":{"maxDepth":9}`))); err == nil {
		t.Fatal("maxDepth above the limit must be rejected")
	}
	if _, err := Parse([]byte(fmt.Sprintf(base, `,"scan":{"nestedSkill":"maybe"}`))); err == nil {
		t.Fatal("nestedSkill must be independent or resource")
	}
	if _, err := Parse([]byte(fmt.Sprintf(base, `,"scope":{"precedence":["user","team"]}`))); err == nil {
		t.Fatal("unknown scope in precedence must be rejected")
	}
	// Claude Code really inverts the default, so a valid inversion must survive.
	a, err := Parse([]byte(fmt.Sprintf(base, `,"scope":{"precedence":["enterprise","user","project"]}`)))
	if err != nil {
		t.Fatalf("personal-over-project precedence must be accepted: %v", err)
	}
	if a.Scope.Precedence[1] != "user" {
		t.Fatalf("precedence order must be preserved, got %v", a.Scope.Precedence)
	}
	if a.Scan.MaxDepth != 1 || a.Scan.DedupeKey != "path" {
		t.Fatalf("scan defaults not applied: %+v", a.Scan)
	}
}

func TestValidateDisableConfigNeedsTarget(t *testing.T) {
	base := `{"id":"d","detect":{"dirs":["C:/Users/x/.tool/skills"]},"disable":%s}`
	if _, err := Parse([]byte(fmt.Sprintf(base, `{"mode":"config"}`))); err == nil {
		t.Fatal("disable.mode=config without file/format/key must be rejected")
	}
	ok := `{"mode":"config","file":"C:/Users/x/.tool/config.toml","format":"toml","key":"[[skills.config]] path=... enabled=false"}`
	if _, err := Parse([]byte(fmt.Sprintf(base, ok))); err != nil {
		t.Fatalf("complete config disable must be accepted: %v", err)
	}
	if _, err := Parse([]byte(fmt.Sprintf(base, `{"mode":"unsupported"}`))); err != nil {
		t.Fatalf("unsupported is a legitimate answer: %v", err)
	}
}

func TestValidateVerifiedToolIsADate(t *testing.T) {
	base := `{"id":"v","detect":{"dirs":["C:/Users/x/.tool/skills"]},"verified":%s}`
	if _, err := Parse([]byte(fmt.Sprintf(base, `{"adapter":true,"tool":"2026-12-11"}`))); err != nil {
		t.Fatalf("a date must be accepted: %v", err)
	}
	if _, err := Parse([]byte(fmt.Sprintf(base, `{"adapter":true,"tool":"tested"}`))); err == nil {
		t.Fatal("a free-form 'tested' claim must be rejected")
	}
}

// Every built-in adapter is a shipped contract: if one of them stops parsing,
// `tool list` silently loses a column everywhere. Eleven files are written by
// hand from a matrix, so this is the cheapest place to catch a typo.
func TestBuiltinAdaptersAreValid(t *testing.T) {
	// Isolate LOCALAPPDATA: a custom adapter installed on the developer's machine
	// shadows the built-in of the same id, so without this the test would check
	// whatever override happens to be lying around instead of what ships.
	prepare(t)
	ids := All()
	if len(ids) < 11 {
		t.Fatalf("built-in adapters = %d, want at least 11", len(ids))
	}
	for _, id := range ids {
		a, err := Load(id)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		if a.Name == "" || a.Name == a.ID {
			t.Errorf("%s: name is empty or an id", id)
		}
		// A built-in must never carry a machine path: the same JSON ships to
		// every user, and a D:/... left in it would point at one dev's disk.
		for _, d := range a.Detect.Dirs {
			if !strings.HasPrefix(d, "%") {
				t.Errorf("%s: detect.dirs %q must start with a %%VAR%% template", id, d)
			}
		}
		for _, d := range a.Detect.SharedDirs {
			if !strings.HasPrefix(d, "%") {
				t.Errorf("%s: detect.sharedDirs %q must start with a %%VAR%% template", id, d)
			}
		}
		for _, d := range a.Detect.ProjectDirs {
			if !validProjectDir(d) {
				t.Errorf("%s: projectDirs %q escapes the project root", id, d)
			}
		}
		if a.Verified.Note == "" {
			t.Errorf("%s: verified.note is empty; say what was and was not tested", id)
		}
	}
}
