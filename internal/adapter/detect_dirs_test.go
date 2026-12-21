package adapter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// dirsDarwin exists only because one file ships to both systems. The decision
// has to be made in exactly one place, so it is tested as a pure function and
// the readers are tested through Candidates.

func TestDirsForPicksPlatformList(t *testing.T) {
	win := []string{"%USERPROFILE%/.tool/skills"}
	mac := []string{"%USERPROFILE%/.tool-mac/skills"}
	cases := []struct {
		name   string
		goos   string
		dirs   []string
		darwin []string
		want   []string
	}{
		{"darwin without override", "darwin", win, nil, win},
		{"darwin with override", "darwin", win, mac, mac},
		{"windows ignores override", "windows", win, mac, win},
		{"linux ignores override", "linux", win, mac, win},
		{"empty override on darwin", "darwin", win, []string{}, win},
	}
	for _, c := range cases {
		got := dirsFor(c.goos, c.dirs, c.darwin)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: dirsFor = %v, want %v", c.name, got, c.want)
		}
	}
}

// Both lists survive Parse: the adapter is edited and saved as JSON, so
// normalizing dirs := dirsDarwin at load time would silently drop the other
// platform's list the first time a user saves the file on a Mac.
func TestParseKeepsBothDirLists(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	win := filepath.ToSlash(filepath.Join(root, "tool", "skills"))
	mac := filepath.ToSlash(filepath.Join(root, "tool-mac", "skills"))
	raw := []byte(`{"id":"two","detect":{"dirs":["` + win + `"],"dirsDarwin":["` + mac + `"]}}`)

	a, err := Parse(raw)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(a.Detect.Dirs) != 1 || a.Detect.Dirs[0] != win {
		t.Errorf("dirs must be kept verbatim, got %v", a.Detect.Dirs)
	}
	if len(a.Detect.DirsDarwin) != 1 || a.Detect.DirsDarwin[0] != mac {
		t.Errorf("dirsDarwin must be kept verbatim, got %v", a.Detect.DirsDarwin)
	}
	want := win
	if runtime.GOOS == "darwin" {
		want = mac
	}
	if got := a.Dirs(); len(got) != 1 || got[0] != want {
		t.Errorf("Dirs() = %v, want [%s]", got, want)
	}
}

// The macOS list is where links will be created on a Mac, so it gets the same
// structural checks as dirs — including on a Windows host, where an obviously
// broken file should not be saveable just because the bug only bites later.
func TestValidateRejectsBadDirsDarwin(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	ok := filepath.ToSlash(filepath.Join(root, "tool", "skills"))
	// A variable that is not defined is the only case where the tail can climb:
	// once it resolves, util.Abs cleans ".." away and the result is an ordinary
	// absolute path. That is the same rule detect.dirs already lives by.
	const unset = "SKILLM_TEST_UNSET_VAR_9F3"
	os.Unsetenv(unset)
	bad := []struct {
		name string
		json string
		want string
	}{
		{"climbs out of root", `"dirsDarwin":["%` + unset + `%/../../etc/skills"]`, "climb out"},
		{"newline", `"dirsDarwin":["%USERPROFILE%/.x\n/skills"]`, "newline"},
		{"present but empty", `"dirsDarwin":["","  "]`, "drop the key"},
	}
	for _, c := range bad {
		raw := []byte(`{"id":"bad","detect":{"dirs":["` + ok + `"],` + c.json + `}}`)
		_, err := Parse(raw)
		if err == nil {
			t.Errorf("%s: 必须拒绝", c.name)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: 错误应提到 %q，实际：%v", c.name, c.want, err)
		}
		if !strings.Contains(err.Error(), "dirsDarwin") {
			t.Errorf("%s: 错误应指明是 dirsDarwin，实际：%v", c.name, err)
		}
	}
}

// Candidates is what Probe and the UI actually read; if it bypassed Dirs() the
// override would compile, validate, and then be ignored at runtime.
func TestCandidatesFollowPlatformDirs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	winDir := filepath.Join(root, "tool", "skills")
	macDir := filepath.Join(root, "tool-mac", "skills")
	for _, d := range []string{winDir, macDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	raw := []byte(`{"id":"two","detect":{"dirs":["` + filepath.ToSlash(winDir) +
		`"],"dirsDarwin":["` + filepath.ToSlash(macDir) + `"]}}`)
	a, err := Parse(raw)
	if err != nil {
		t.Fatal(err)
	}

	want := winDir
	if runtime.GOOS == "darwin" {
		want = macDir
	}
	cands := a.Candidates()
	if len(cands) != 1 {
		t.Fatalf("Candidates 应只列出当前平台那一份，实际 %d 条：%v", len(cands), cands)
	}
	if filepath.ToSlash(cands[0].Dir) != filepath.ToSlash(want) {
		t.Fatalf("Candidates[0] = %q, want %q", cands[0].Dir, want)
	}
}
