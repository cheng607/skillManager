package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// tools/mock 的固定数据是离线布局检查用的假响应，会被任何人 checkout 后跑起来，
// 所以里面的路径只能是占位值（C:/Users/you、D:/skills）。真实用户名或开发机的
// 数据盘目录一旦写进去，等于把某台机器的目录结构随仓库发布——而这份数据是从
// 真实输出里抓的，下次重新抓很容易又带回来，所以用测试钉住。
func TestMockFixturesUsePlaceholderPaths(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("tools", "mock", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("没找到 mock 数据：%v", err)
	}
	// 本机数据盘上的目录名是开发机独有的，不该出现在任何固定数据里。
	forbidden := []string{"WorkBuddyData"}
	// 当前账号名同样不该出现（CI 上是 runner，本机上是别的）。
	if home, err := os.UserHomeDir(); err == nil {
		if base := filepath.Base(home); base != "" && base != "you" {
			forbidden = append(forbidden, base)
		}
	}
	// C:/Users/<名字> 只允许 you 这个占位值。
	profile := regexp.MustCompile(`(?i)Users[\\/]([^\\/"\s]+)`)

	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		body := string(b)
		for _, bad := range forbidden {
			if strings.Contains(body, bad) {
				t.Errorf("%s 里出现了本机目录名 %q；请换成占位值", f, bad)
			}
		}
		for _, m := range profile.FindAllStringSubmatch(body, -1) {
			if !strings.EqualFold(m[1], "you") {
				t.Errorf("%s 里出现了真实用户名 %q；请换成 C:/Users/you", f, m[1])
			}
		}
	}
}
