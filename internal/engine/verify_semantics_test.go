package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"skillm/internal/model"
)

// verify 是「账本 vs 磁盘」的逐条对账，不是体检：仓库未初始化时核对范围为空，
// 这是成功而不是 E_REPO_MISSING —— 但空范围必须自带原因，否则 total:0 会被读成
// 「一切正常」。
func TestVerifyWithoutRepositoryExplainsEmptyScope(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	e, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}

	res, err := e.Verify("")
	if err != nil {
		t.Fatalf("未初始化仓库时 verify 不该失败：%v", err)
	}
	if ready, _ := res["repoReady"].(bool); ready {
		t.Fatalf("没有仓库却报了 repoReady=true：%v", res)
	}
	if res["total"] != 0 {
		t.Fatalf("空账本的 total 应为 0，实际 %v", res["total"])
	}
	notice, _ := res["notice"].(string)
	if !strings.Contains(notice, "doctor") {
		t.Fatalf("空核对范围的 notice 应指向 doctor，实际 %q", notice)
	}

	// 只读契约：读一遍不能顺手把 config.json / ledger.json 写出来。
	for _, p := range []string{e.Store.ConfigPath, e.Store.LedgerPath} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("verify 不该创建 %s（err=%v）", filepath.Base(p), err)
		}
	}
}

// 正常仓库里账本为空是「还没接入过任何东西」，不是异常：不带 notice。
func TestVerifyReadyRepositoryWithEmptyLedgerHasNoNotice(t *testing.T) {
	e, _ := testEngine(t)

	res, err := e.Verify("")
	if err != nil {
		t.Fatal(err)
	}
	if ready, _ := res["repoReady"].(bool); !ready {
		t.Fatalf("已初始化仓库却报了 repoReady=false：%v", res)
	}
	if _, has := res["notice"]; has {
		t.Fatalf("仓库正常时不该有 notice：%v", res["notice"])
	}
	if res["total"] != 0 || res["bad"] != 0 {
		t.Fatalf("空账本应为 total=0 bad=0，实际 %v/%v", res["total"], res["bad"])
	}
}

// 仓库搬走或配置丢失后，账本仍然在机器状态里，verify 要继续核对它——
// 只是必须说清这些结论只反映磁盘现状。
func TestVerifyStillReadsLedgerWhenRepositoryUnreachable(t *testing.T) {
	e, _ := testEngine(t)
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	l.Entries = append(l.Entries, model.Entry{
		ID: "gone-demo", Skill: "demo", Tool: "workbuddy",
		Path: filepath.Join(t.TempDir(), "gone"), Target: "/nowhere", ContentHash: "deadbeef",
	})
	if err := e.Store.SaveLedger(l); err != nil {
		t.Fatal(err)
	}
	// 清掉仓库路径，模拟配置损坏/仓库搬迁。
	if err := e.Store.SaveConfig(&model.Config{Schema: 1}); err != nil {
		t.Fatal(err)
	}

	res, err := e.Verify("")
	if err != nil {
		t.Fatalf("仓库不可达时 verify 仍应给出报告：%v", err)
	}
	if ready, _ := res["repoReady"].(bool); ready {
		t.Fatal("仓库不可达却报了 repoReady=true")
	}
	if res["total"] != 1 || res["bad"] != 1 {
		t.Fatalf("应核对 1 条且判为漂移，实际 total=%v bad=%v", res["total"], res["bad"])
	}
	notice, _ := res["notice"].(string)
	if !strings.Contains(notice, "1 条") {
		t.Fatalf("notice 应说明仍核对了 1 条，实际 %q", notice)
	}
}

// 漂移不改变成功/失败：verify 报告状态，退出码只表示「核对有没有做完」。
func TestVerifyReportsDriftWithoutError(t *testing.T) {
	e, _ := testEngine(t)
	l, err := e.Store.LoadLedger()
	if err != nil {
		t.Fatal(err)
	}
	l.Entries = append(l.Entries, model.Entry{
		ID: "drift-demo", Skill: "demo", Tool: "workbuddy",
		Path: filepath.Join(t.TempDir(), "gone"), Target: "/nowhere", ContentHash: "deadbeef",
	})
	if err := e.Store.SaveLedger(l); err != nil {
		t.Fatal(err)
	}

	res, err := e.Verify("")
	if err != nil {
		t.Fatalf("有漂移不等于命令失败：%v", err)
	}
	if res["bad"] != 1 {
		t.Fatalf("bad 应为 1，实际 %v", res["bad"])
	}
	entries, _ := res["entries"].([]map[string]any)
	if len(entries) != 1 || entries[0]["status"] != "missing" {
		t.Fatalf("漂移条目应为 missing：%v", res["entries"])
	}
}
