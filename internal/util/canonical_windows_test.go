//go:build windows

package util

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// substDir maps target onto a free drive letter and returns "X:". subst needs no
// elevation, which is why it shows up in real user setups ("我把仓库放在 X: 盘").
func substDir(t *testing.T, target string) (string, bool) {
	t.Helper()
	for c := 'Q'; c <= 'Z'; c++ {
		drive := string(c) + ":"
		if _, err := os.Stat(drive + `\`); err == nil {
			continue
		}
		if err := exec.Command("subst", drive, target).Run(); err != nil {
			continue
		}
		t.Cleanup(func() { _ = exec.Command("subst", drive, "/d").Run() })
		return drive, true
	}
	return "", false
}

// One directory, one spelling: junction, 8.3 short name, subst drive and letter
// case are all the same directory and must produce the same key.
func TestCanonicalCollapsesAliases(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	link := filepath.Join(dir, "home", ".tool")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	makeJunction(t, link, target)
	if err := os.MkdirAll(filepath.Join(target, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Each pair is one directory written two ways; both sides must land on the
	// same canonical string.
	pairs := []struct{ name, a, b string }{
		{"目录本身", target, target},
		{"junction 别名", link, target},
		{"经 junction 的子目录", filepath.Join(link, "skills"), filepath.Join(target, "skills")},
		{"字母大小写", strings.ToUpper(target), target},
	}
	if s := shortPath(target); s != "" && !strings.EqualFold(s, target) {
		pairs = append(pairs,
			struct{ name, a, b string }{"8.3 短名", s, target},
			struct{ name, a, b string }{"8.3 短名下的子目录", filepath.Join(s, "skills"), filepath.Join(target, "skills")})
	}
	if drive, ok := substDir(t, dir); ok {
		pairs = append(pairs, struct{ name, a, b string }{"subst 盘", drive + `\real`, target})
	}

	for _, c := range pairs {
		t.Run(c.name, func(t *testing.T) {
			ga, okA := Canonical(c.a)
			gb, okB := Canonical(c.b)
			if !okA || !okB {
				t.Fatalf("Canonical 报告路径不存在：%q ok=%v，%q ok=%v", c.a, okA, c.b, okB)
			}
			if ga != gb {
				t.Fatalf("Canonical(%q) = %q，Canonical(%q) = %q：同一个目录只能有一个写法",
					c.a, ga, c.b, gb)
			}
		})
	}
}

// A ledger entry outlives the folder it names. Canonical must still canonicalise
// the part that exists, keep the missing tail verbatim, and say so via ok=false
// so callers never mistake the result for an identity key.
func TestCanonicalMissingTail(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	if err := os.MkdirAll(real, 0o755); err != nil {
		t.Fatal(err)
	}
	realCanon, ok := Canonical(real)
	if !ok {
		t.Fatalf("Canonical(%q) 报告路径不存在", real)
	}

	missing := filepath.Join(real, "gone", "deeper")
	got, exact := Canonical(missing)
	if exact {
		t.Fatalf("Canonical(%q) 报告 exact = true，但这一段并不存在", missing)
	}
	if want := realCanon + "/gone/deeper"; !strings.EqualFold(got, want) {
		t.Fatalf("Canonical(%q) = %q，期望 %q：存在的前缀要规范化，缺失的尾部原样保留", missing, got, want)
	}

	if _, ok := Canonical(""); ok {
		t.Error("空路径不能给出可用的身份键")
	}
}

// Callers include the drive root ("covers everything on C:"), and the API
// returns it with a trailing separator; the result must stay usable.
func TestCanonicalDriveRoot(t *testing.T) {
	vol := filepath.VolumeName(t.TempDir())
	got, ok := Canonical(vol + `\`)
	if !ok {
		t.Fatalf("Canonical(%q) 报告路径不存在", vol+`\`)
	}
	if want := vol + "/"; !strings.EqualFold(got, want) {
		t.Fatalf("Canonical(%q) = %q，期望 %q", vol+`\`, got, want)
	}
}

// The API answers with the \\?\ form, which must never leak into messages the
// user reads, and an input that already carries the prefix must come back plain.
func TestCanonicalStripsDevicePrefix(t *testing.T) {
	dir := t.TempDir()
	got, ok := Canonical(`\\?\` + dir)
	if !ok {
		t.Fatalf("Canonical(%q) 报告路径不存在", `\\?\`+dir)
	}
	want, _ := Canonical(dir)
	if !strings.EqualFold(got, want) {
		t.Fatalf("Canonical(%q) = %q，期望 %q", `\\?\`+dir, got, want)
	}
	if strings.HasPrefix(got, `\\?\`) {
		t.Fatalf("返回值带设备前缀：%q", got)
	}
}

func TestTrimDevicePrefix(t *testing.T) {
	cases := map[string]string{
		`\\?\C:\a\b`:          `C:\a\b`,
		`\\?\UNC\srv\share\a`: `\\srv\share\a`,
		`\??\D:\x`:            `D:\x`,
		`C:\plain`:            `C:\plain`,
		`\\srv\share\a`:       `\\srv\share\a`,
	}
	for in, want := range cases {
		if got := trimDevicePrefix(in); got != want {
			t.Errorf("trimDevicePrefix(%q) = %q，期望 %q", in, got, want)
		}
	}
}
