package adapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skillm/internal/util"
)

// prepare creates an isolated HOME/APPDATA/LOCALAPPDATA so discovery sees only
// what a test put there, and clears the tool-specific overrides that would
// otherwise point at the real machine.
func prepare(t *testing.T) (home, local string) {
	t.Helper()
	base := t.TempDir()
	home = filepath.Join(base, "home")
	appdata := filepath.Join(base, "appdata")
	local = filepath.Join(base, "local")
	for _, d := range []string{home, appdata, local} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", appdata)
	t.Setenv("LOCALAPPDATA", local)
	for _, k := range []string{"CODEX_HOME", "PI_CODING_AGENT_DIR", "CLAUDE_CONFIG_DIR"} {
		if v, ok := os.LookupEnv(k); ok {
			os.Unsetenv(k)
			key, val := k, v
			t.Cleanup(func() { os.Setenv(key, val) })
		}
	}
	return home, local
}

func writeAdapter(t *testing.T, local, id, name string, dirs ...string) {
	t.Helper()
	dir := filepath.Join(local, "skillm", "adapters")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	quoted := make([]string, 0, len(dirs))
	for _, d := range dirs {
		quoted = append(quoted, `"`+strings.ReplaceAll(d, `\`, `\\`)+`"`)
	}
	body := `{"id":"` + id + `","name":"` + name + `","version":1,` +
		`"detect":{"dirs":[` + strings.Join(quoted, ",") + `],"marker":"SKILL.md"},` +
		`"link":{"preferred":"junction"}}`
	if err := os.WriteFile(filepath.Join(dir, id+".json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// skillsDir creates a skills directory holding one skill.
func skillsDir(t *testing.T, dir string) string {
	t.Helper()
	skill := filepath.Join(dir, "demo")
	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: demo\ndescription: d\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func junction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
		return
	}
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput()
	if err != nil {
		t.Skipf("mklink /J failed: %v (%s)", err, out)
	}
	t.Cleanup(func() { os.Remove(link) })
}

// A tool may keep skills in several places; the index has to know all existing
// candidates, not just the one Probe picked.
func TestIndexRegistersEveryExistingCandidate(t *testing.T) {
	home, local := prepare(t)
	first := skillsDir(t, filepath.Join(home, ".alpha", "skills"))
	second := skillsDir(t, filepath.Join(home, ".alpha2", "skills"))
	writeAdapter(t, local, "alpha", "Alpha", first, second)

	ix := BuildIndex()
	if a, _ := ix.ByID("alpha"); a == nil || !util.SameDir(a.SkillsDir, first) {
		t.Fatalf("active dir = %v, want %q", a, first)
	}
	a, how := ix.Lookup(second)
	if a == nil || a.ID != "alpha" {
		t.Fatalf("Lookup(second candidate) = %v, want alpha", a)
	}
	if how != "path" {
		t.Errorf("matchedBy = %q, want path", how)
	}
	if a, _ := ix.Lookup(filepath.Join(home, "nowhere")); a != nil {
		t.Errorf("Lookup of an unrelated dir matched %s", a.ID)
	}
}

// A directory reached through a junction is the directory the adapter already
// points at, so it must not show up as a second, unconfigured tool.
func TestIndexMatchesThroughJunction(t *testing.T) {
	home, local := prepare(t)
	target := skillsDir(t, filepath.Join(home, ".tool", "real"))
	link := filepath.Join(home, ".tool", "linked")
	junction(t, link, target)
	writeAdapter(t, local, "alpha", "Alpha", target)

	ix := BuildIndex()
	a, how := ix.Lookup(link)
	if a == nil || a.ID != "alpha" {
		t.Fatalf("Lookup through junction/child = %v, want alpha", a)
	}
	if how != "path" && how != "fileid" {
		t.Errorf("matchedBy = %q, want path or fileid", how)
	}

	found := Discover(ix)
	for _, d := range found {
		if d.Configured && !util.SameDir(d.ActiveDir, target) {
			t.Errorf("row %s configured on an unrelated dir %q", d.ID, d.ActiveDir)
		}
	}
}

// Same tool name, different physical directory: keep it connectable, but say so
// instead of silently merging it into the configured tool.
func TestDiscoverFlagsSecondCopyAsConflict(t *testing.T) {
	home, local := prepare(t)
	first := skillsDir(t, filepath.Join(t.TempDir(), "elsewhere"))
	second := skillsDir(t, filepath.Join(home, ".foo", "skills"))
	writeAdapter(t, local, "foo", "Foo", first)

	ix := BuildIndex()
	rows := DiscoverAll(ix)

	var conflict, configured *Discovery
	for i := range rows {
		switch rows[i].ID {
		case "foo":
			configured = &rows[i]
		case "foo-2":
			conflict = &rows[i]
		}
	}
	if configured == nil || !configured.Configured {
		t.Fatalf("missing configured row for foo: %+v", rows)
	}
	if conflict == nil {
		t.Fatalf("second copy was merged away: %+v", rows)
	}
	if !conflict.Conflict {
		t.Errorf("foo-2 should be marked as a conflict")
	}
	if !util.SameDir(conflict.ActiveDir, second) {
		t.Errorf("foo-2 active dir = %q, want %q", conflict.ActiveDir, second)
	}
	if conflict.Configured {
		t.Errorf("foo-2 must stay connectable, not configured")
	}
}

// An adapter whose directory is outside the scan roots still has to reach the UI.
func TestDiscoverAllKeepsAdaptersOutsideScanRoots(t *testing.T) {
	_, local := prepare(t)
	outside := skillsDir(t, filepath.Join(t.TempDir(), "elsewhere", "skills"))
	writeAdapter(t, local, "remote", "Remote", outside)

	rows := DiscoverAll(BuildIndex())
	var d *Discovery
	for i := range rows {
		if rows[i].ID == "remote" {
			d = &rows[i]
		}
	}
	if d == nil {
		t.Fatalf("remote missing from rows: %+v", rows)
	}
	if !d.Configured || d.Source != "adapter" {
		t.Fatalf("row = %+v, want a configured adapter row", *d)
	}
	if d.SkillCount != 1 {
		t.Errorf("skillCount = %d, want 1", d.SkillCount)
	}
}
