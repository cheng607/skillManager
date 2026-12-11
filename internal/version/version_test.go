package version

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

// The VERSION file is the only place a release number is edited by hand.
// Two other files still need the number at build time — wails.json for `wails
// build`, installer.nsi when makensis runs without -DVERSION — and both used to
// drift silently. This is the one test that fails when a copy is forgotten.
func TestVersionFileIsSingleSourceOfTruth(t *testing.T) {
	want := readVersionFile(t)
	if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(want) {
		t.Fatalf("VERSION 应为 x.y.z，实际 %q", want)
	}

	// When the test binary was linked with -X (build.sh app/cli), the injected
	// value must agree too. Plain `go test ./...` leaves it as "dev".
	if Version != "dev" && Version != want {
		t.Errorf("二进制里的版本是 %q，VERSION 文件是 %q", Version, want)
	}

	// wails.json → info.productVersion
	var w struct {
		Info struct {
			ProductVersion string `json:"productVersion"`
		} `json:"info"`
	}
	b, err := os.ReadFile("../../wails.json")
	if err != nil {
		t.Fatalf("读取 wails.json: %v", err)
	}
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatalf("解析 wails.json: %v", err)
	}
	if w.Info.ProductVersion != want {
		t.Errorf("wails.json productVersion=%q，应为 %q", w.Info.ProductVersion, want)
	}

	// installer.nsi → !define VERSION "x.y.z"（makensis 不带 -D 时的兜底值）
	nsi, err := os.ReadFile("../../tools/win/installer.nsi")
	if err != nil {
		t.Fatalf("读取 installer.nsi: %v", err)
	}
	m := regexp.MustCompile(`(?m)^\s*!define VERSION "([^"]+)"`).FindStringSubmatch(string(nsi))
	if m == nil {
		t.Fatal("installer.nsi 里找不到 !define VERSION \"…\"")
	}
	if m[1] != want {
		t.Errorf("installer.nsi VERSION=%q，应为 %q", m[1], want)
	}
}

func readVersionFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatalf("读取 VERSION: %v", err)
	}
	v := strings.TrimSpace(string(b))
	if v == "" {
		t.Fatal("VERSION 文件为空")
	}
	return v
}
