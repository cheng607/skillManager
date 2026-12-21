package version

import (
	"encoding/json"
	"os"
	"regexp"
	"runtime"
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

	// 平台各自的构建副本：Windows 是 installer.nsi 的兜底值，macOS 是
	// Info.plist 模板渲染后的 CFBundleShortVersionString。两者都不能手抄
	// 第四份版本号——VERSION 文件是唯一源，这里只证明构建时派生正确。
	switch runtime.GOOS {
	case "windows":
		assertNSIVersion(t, want)
	case "darwin":
		assertPlistTemplateVersion(t, want)
	default:
		// Linux 等只做交叉编译，不产出安装包，两个平台副本都不检查。
	}
}

func assertNSIVersion(t *testing.T, want string) {
	t.Helper()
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

// assertPlistTemplateVersion renders the template the way build.sh does
// (sed s/@VERSION@/<VERSION>/g) and checks the rendered plist, not a committed
// copy. A hand-edited plist with a literal version would be invisible here,
// which is exactly why the template carries a placeholder instead.
func assertPlistTemplateVersion(t *testing.T, want string) {
	t.Helper()
	tpl, err := os.ReadFile("../../tools/mac/Info.plist.template")
	if err != nil {
		t.Fatalf("读取 Info.plist.template: %v", err)
	}
	rendered := strings.ReplaceAll(string(tpl), "@VERSION@", want)
	if strings.Contains(rendered, "@VERSION@") {
		t.Fatal("模板渲染后仍有未替换的 @VERSION@ 占位符")
	}
	// plist 是 XML，不是 JSON；这里只提取两个 version 字段，用正则比
	// 引入 plist 依赖更轻，也避免为一条一致性检查加第三方包。
	short := regexp.MustCompile(`(?s)<key>CFBundleShortVersionString</key>\s*<string>([^<]+)</string>`).FindStringSubmatch(rendered)
	build := regexp.MustCompile(`(?s)<key>CFBundleVersion</key>\s*<string>([^<]+)</string>`).FindStringSubmatch(rendered)
	if short == nil || build == nil {
		t.Fatal("Info.plist 模板缺少 CFBundleShortVersionString / CFBundleVersion")
	}
	if short[1] != want {
		t.Errorf("Info.plist CFBundleShortVersionString=%q，应为 %q", short[1], want)
	}
	if build[1] != want {
		t.Errorf("Info.plist CFBundleVersion=%q，应为 %q", build[1], want)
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
