package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"skillm/internal/codes"
	"skillm/internal/engine"
	"skillm/internal/model"
	"skillm/internal/version"
)

// runCLI calls the in-process entry point the way the desktop shell does, with
// machine state redirected to a per-test temp dir: no test may read or write the
// developer's real %LOCALAPPDATA%\skillm.
func runCLI(t *testing.T, argv ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var out, errb bytes.Buffer
	code = Run(argv, Options{Out: &out, Err: &errb})
	return code, out.String(), errb.String()
}

// decodeResult enforces the stdout contract: exactly one JSON object, nothing
// else. Progress belongs on stderr.
func decodeResult(t *testing.T, stdout string) map[string]any {
	t.Helper()
	body := strings.TrimSpace(stdout)
	if body == "" {
		t.Fatal("stdout 为空，应有一条 JSON 结果")
	}
	if n := strings.Count(body, "\n"); n != 0 {
		t.Fatalf("stdout 应该只有一行，实际有 %d 个换行：%q", n, body)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("stdout 不是合法 JSON：%v：%q", err, body)
	}
	return m
}

func errorCode(t *testing.T, result map[string]any) string {
	t.Helper()
	e, ok := result["error"].(map[string]any)
	if !ok {
		t.Fatalf("结果里没有 error 对象：%v", result)
	}
	code, _ := e["code"].(string)
	return code
}

func TestParseArgs(t *testing.T) {
	cases := []struct {
		name      string
		argv      []string
		wantPos   []string
		wantFlags map[string]string
		wantErr   string
	}{
		{name: "空参数", wantFlags: map[string]string{}},
		{name: "只有子命令", argv: []string{"skill", "list"},
			wantPos: []string{"skill", "list"}, wantFlags: map[string]string{}},
		{name: "flag 可以写在子命令前", argv: []string{"--q", "abc", "skill", "list"},
			wantPos: []string{"skill", "list"}, wantFlags: map[string]string{"--q": "abc"}},
		{name: "flag 可以写在子命令后", argv: []string{"skill", "list", "--state=on"},
			wantPos: []string{"skill", "list"}, wantFlags: map[string]string{"--state": "on"}},
		{name: "布尔 flag", argv: []string{"--yes", "skill", "remove", "x"},
			wantPos: []string{"skill", "remove", "x"}, wantFlags: map[string]string{"--yes": "true"}},
		{name: "-h 等价 --help", argv: []string{"-h"}, wantFlags: map[string]string{"--help": "true"}},
		{name: "重复 flag 后者生效", argv: []string{"--q", "a", "--q", "b"},
			wantFlags: map[string]string{"--q": "b"}},
		{name: "未知 flag", argv: []string{"--nope"}, wantErr: "unknown flag --nope"},
		{name: "布尔 flag 不接受取值", argv: []string{"--force=1"}, wantErr: "takes no value"},
		{name: "取值 flag 缺少值", argv: []string{"skill", "add", "--as"}, wantErr: "needs a value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			pos, flags, err := parseArgs(c.argv)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("期望错误包含 %q，实际 err=%v", c.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("不该报错：%v", err)
			}
			if len(pos) != len(c.wantPos) {
				t.Fatalf("位置参数 %v，期望 %v", pos, c.wantPos)
			}
			for i := range pos {
				if pos[i] != c.wantPos[i] {
					t.Fatalf("位置参数 %v，期望 %v", pos, c.wantPos)
				}
			}
			if !maps.Equal(flags, c.wantFlags) {
				t.Fatalf("flag %v，期望 %v", flags, c.wantFlags)
			}
		})
	}
}

func TestErrorInfo(t *testing.T) {
	be := &engine.BizError{Code: "E_PRECHECK_FAILED", Msg: "目标被占用", Path: "D:/x", Hint: "先移走它"}
	cases := []struct {
		name            string
		err             error
		code            codes.Code
		msg, path, hint string
	}{
		{name: "BizError 原样带出", err: be,
			code: "E_PRECHECK_FAILED", msg: "目标被占用", path: "D:/x", hint: "先移走它"},
		{name: "被 %w 包装后仍保留错误码", err: fmt.Errorf("bind 阶段失败: %w", be),
			code: "E_PRECHECK_FAILED", msg: "目标被占用", path: "D:/x", hint: "先移走它"},
		{name: "普通 error 的 E_ 前缀拆进 code", err: errors.New("E_GIT_SOURCE: ref 不存在"),
			code: "E_GIT_SOURCE", msg: "ref 不存在"},
		{name: "没有前缀按 E_INTERNAL", err: errors.New("disk full"),
			code: "E_INTERNAL", msg: "disk full"},
		{name: "只有 E_ 没有冒号不当成错误码", err: errors.New("E_WEIRD"),
			code: "E_INTERNAL", msg: "E_WEIRD"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := errorInfo(c.err)
			if got.Code != c.code || got.Msg != c.msg || got.Path != c.path || got.Hint != c.hint {
				t.Fatalf("得到 %+v，期望 code=%s msg=%q path=%q hint=%q",
					got, c.code, c.msg, c.path, c.hint)
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	t.Run("默认给人读", func(t *testing.T) {
		code, out, _ := runCLI(t, "version")
		if code != engine.ExitOK {
			t.Fatalf("退出码 %d，期望 0", code)
		}
		if got := strings.TrimSpace(out); !strings.HasPrefix(got, "skillm "+version.Version) {
			t.Fatalf("输出 %q 里没有版本号 %q", got, version.Version)
		}
	})

	t.Run("--json 结构化", func(t *testing.T) {
		code, out, _ := runCLI(t, "version", "--json")
		if code != engine.ExitOK {
			t.Fatalf("退出码 %d，期望 0", code)
		}
		res := decodeResult(t, out)
		if ok, _ := res["ok"].(bool); !ok {
			t.Fatalf("ok 不为 true：%v", res)
		}
		data, _ := res["data"].(map[string]any)
		if data["version"] != version.Version {
			t.Fatalf("data.version=%v，期望 %q", data["version"], version.Version)
		}
		if data["os"] != runtime.GOOS || data["arch"] != runtime.GOARCH {
			t.Fatalf("os/arch 不对：%v/%v", data["os"], data["arch"])
		}
		for _, k := range []string{"version", "commit", "builtAt", "go"} {
			if _, ok := data[k]; !ok {
				t.Fatalf("缺少字段 %q：%v", k, data)
			}
		}
	})

	t.Run("--version 等价子命令", func(t *testing.T) {
		code, out, _ := runCLI(t, "--version")
		if code != engine.ExitOK || !strings.Contains(out, version.Version) {
			t.Fatalf("退出码 %d，输出 %q", code, out)
		}
	})
}

// version 必须答在 store 打开之前：仓库没初始化、config 坏掉、甚至机器状态目录
// 都不存在时，用户仍然要能问出自己在跑哪个版本。
func TestRunVersionNeedsNoMachineState(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "does-not-exist")
	t.Setenv("LOCALAPPDATA", dir)
	var out, errb bytes.Buffer
	if code := Run([]string{"version"}, Options{Out: &out, Err: &errb}); code != engine.ExitOK {
		t.Fatalf("退出码 %d，期望 0：%s", code, errb.String())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("version 不该创建机器状态目录 %s", dir)
	}
}

func TestRunUsageErrors(t *testing.T) {
	cases := []struct {
		name    string
		argv    []string
		wantMsg string
	}{
		{name: "完全没有参数", argv: nil, wantMsg: "缺少命令"},
		{name: "未知命令组", argv: []string{"nope"}, wantMsg: "unknown command: nope"},
		{name: "子命令拼错", argv: []string{"skill", "lst"}, wantMsg: "unknown command: skill lst"},
		{name: "三级命令缺子命令", argv: []string{"tool", "adapter"}, wantMsg: "tool adapter 缺少子命令"},
		{name: "命令组缺子命令", argv: []string{"skill"}, wantMsg: "skill 缺少子命令"},
		{name: "apply 少 --plan", argv: []string{"skill", "apply"}, wantMsg: "需要 --plan"},
		{name: "apply 的 --plan 为空", argv: []string{"repo", "apply", "--plan="}, wantMsg: "需要 --plan"},
		{name: "未知 flag 走用法错误", argv: []string{"skill", "add", "--nope"}, wantMsg: "unknown flag"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, _ := runCLI(t, c.argv...)
			if code != engine.ExitUsage {
				t.Fatalf("退出码 %d，期望 %d", code, engine.ExitUsage)
			}
			res := decodeResult(t, out)
			if ok, _ := res["ok"].(bool); ok {
				t.Fatalf("失败结果里 ok 不该是 true：%v", res)
			}
			if got := errorCode(t, res); got != "E_USAGE" {
				t.Fatalf("错误码 %q，期望 E_USAGE", got)
			}
			msg, _ := res["error"].(map[string]any)["msg"].(string)
			if !strings.Contains(msg, c.wantMsg) {
				t.Fatalf("错误信息 %q 不含 %q", msg, c.wantMsg)
			}
		})
	}
}

// 没有仓库时 doctor 必须明确报 E_REPO_MISSING（界面据此给初始化引导），
// 而不是返回一份"0 个问题、一切正常"的空报告。
func TestRunDoctorWithoutRepository(t *testing.T) {
	code, out, _ := runCLI(t, "doctor")
	if code != engine.ExitFailure {
		t.Fatalf("退出码 %d，期望 %d", code, engine.ExitFailure)
	}
	res := decodeResult(t, out)
	if got := errorCode(t, res); got != "E_REPO_MISSING" {
		t.Fatalf("错误码 %q，期望 E_REPO_MISSING", got)
	}
}

// verify 与 doctor 分工：verify 只读账本做对账，仓库没初始化时核对范围为空，
// 这是成功而不是 E_REPO_MISSING —— 但结果里必须带上原因，不能让 total:0
// 被脚本读成"仓库健康"。
func TestRunVerifyWithoutRepositoryIsSuccess(t *testing.T) {
	code, out, _ := runCLI(t, "verify")
	if code != engine.ExitOK {
		t.Fatalf("退出码 %d，期望 %d", code, engine.ExitOK)
	}
	res := decodeResult(t, out)
	if ok, _ := res["ok"].(bool); !ok {
		t.Fatalf("verify 应是成功结果：%v", res)
	}
	data, _ := res["data"].(map[string]any)
	if ready, _ := data["repoReady"].(bool); ready {
		t.Fatalf("没有仓库却报了 repoReady=true：%v", data)
	}
	if total, _ := data["total"].(float64); total != 0 {
		t.Fatalf("空账本的 total 应为 0，实际 %v", data["total"])
	}
	if notice, _ := data["notice"].(string); notice == "" {
		t.Fatalf("空核对范围必须说明原因：%v", data)
	}
}

// effective 与 verify 同类：只读、不要求仓库已初始化。没有仓库时仍要给出
// repoReady=false 与一句说明，否则 tools 里的空计数会被脚本读成"工具里什么都没有"。
func TestRunEffectiveWithoutRepositoryIsSuccess(t *testing.T) {
	code, out, _ := runCLI(t, "effective")
	if code != engine.ExitOK {
		t.Fatalf("退出码 %d，期望 %d", code, engine.ExitOK)
	}
	res := decodeResult(t, out)
	if ok, _ := res["ok"].(bool); !ok {
		t.Fatalf("effective 应是成功结果：%v", res)
	}
	data, _ := res["data"].(map[string]any)
	if ready, _ := data["repoReady"].(bool); ready {
		t.Fatalf("没有仓库却报了 repoReady=true：%v", data)
	}
	if notice, _ := data["notice"].(string); notice == "" {
		t.Fatalf("没有仓库时必须说明原因：%v", data)
	}
	if tools, ok := data["tools"].([]any); !ok || len(tools) == 0 {
		t.Fatalf("tools 应列出每个适配器：%v", data["tools"])
	}
}

// 有漂移也走成功路径：退出码表示"核对做完了"，漂移只体现在 bad 与 status 上。
// 若这里改成非 0，CI 脚本会把"报告有漂移"和"命令没跑成"混为一谈。
func TestRunVerifyDriftKeepsExitZero(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	e, err := engine.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SaveLedger(&model.Ledger{Schema: 1, Entries: []model.Entry{{
		ID: "drift-demo", Skill: "demo", Tool: "workbuddy",
		Path: filepath.Join(t.TempDir(), "gone"), Target: "/nowhere", ContentHash: "deadbeef",
	}}}); err != nil {
		t.Fatal(err)
	}

	var out, errb bytes.Buffer
	code := Run([]string{"verify"}, Options{Out: &out, Err: &errb})
	if code != engine.ExitOK {
		t.Fatalf("退出码 %d，期望 %d（漂移不是失败）：%s", code, engine.ExitOK, out.String())
	}
	data, _ := decodeResult(t, out.String())["data"].(map[string]any)
	if bad, _ := data["bad"].(float64); bad != 1 {
		t.Fatalf("bad 应为 1，实际 %v", data["bad"])
	}
}

// 桌面壳把 Emit 直接转发给窗口，命令行把同样的事件写成 NDJSON 到 stderr；
// 两条路必须是同一份事件流，否则界面的进度条会和 CLI 的行为对不上。
func TestRunEventsMirrorEmit(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	var out, errb bytes.Buffer
	var events []model.Event
	code := Run([]string{"doctor"}, Options{
		Out:  &out,
		Err:  &errb,
		Emit: func(ev model.Event) { events = append(events, ev) },
	})
	if code != engine.ExitFailure {
		t.Fatalf("退出码 %d，期望 %d", code, engine.ExitFailure)
	}

	lines := strings.Split(strings.TrimSpace(errb.String()), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("stderr 没有事件")
	}
	if len(lines) != len(events) {
		t.Fatalf("stderr %d 行，Emit 收到 %d 个事件", len(lines), len(events))
	}
	for i, line := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("第 %d 行不是 NDJSON：%v：%q", i+1, err, line)
		}
		if _, ok := ev["event"]; !ok {
			t.Fatalf("第 %d 行没有 event 字段：%q", i+1, line)
		}
		// 只比对身份字段：JSON 解码会把数字变成 float64，直接比 map 会假失败。
		if ev["event"] != events[i].Event || ev["taskId"] != events[i].TaskID {
			t.Fatalf("第 %d 行与 Emit 的事件不是同一个：%v vs %v", i+1, ev, events[i])
		}
	}
}

func TestRunHelpIsTextByDefault(t *testing.T) {
	code, out, _ := runCLI(t, "help")
	if code != engine.ExitOK {
		t.Fatalf("退出码 %d，期望 0", code)
	}
	if strings.HasPrefix(strings.TrimSpace(out), "{") {
		t.Fatalf("默认应该是给人读的帮助文本，实际是 JSON：%q", out)
	}
	if !strings.Contains(out, "命令组") {
		t.Fatalf("帮助文本里没有命令组：%q", out)
	}

	// 壳会给每个调用追加 --json，此时必须是结构化结果。
	code, out, _ = runCLI(t, "help", "--json")
	if code != engine.ExitOK {
		t.Fatalf("退出码 %d，期望 0", code)
	}
	res := decodeResult(t, out)
	data, _ := res["data"].(map[string]any)
	usageLines, _ := data["usage"].([]any)
	if len(usageLines) == 0 {
		t.Fatalf("data.usage 为空：%v", res)
	}
	if exits, _ := data["exitCodes"].([]any); len(exits) != len(engine.ExitCodeTable()) {
		t.Fatalf("data.exitCodes 有 %d 条，期望 %d 条", len(exits), len(engine.ExitCodeTable()))
	}
}

// `help codes` 必须是登记表本身的投影，而不是另抄一份文案：条数、码与退出码
// 都要和 internal/codes 对得上，否则页面会在无人察觉时变成过期快照。
func TestRunHelpCodesRendersRegistry(t *testing.T) {
	t.Run("默认给人读", func(t *testing.T) {
		code, out, _ := runCLI(t, "help", "codes")
		if code != engine.ExitOK {
			t.Fatalf("退出码 %d，期望 0", code)
		}
		for _, want := range []string{"E_USAGE", "E_PLAN_STALE", "W_META_GHOST", "含义：", "处置："} {
			if !strings.Contains(out, want) {
				t.Fatalf("help codes 缺少 %q", want)
			}
		}
	})

	t.Run("--json 与登记表一致", func(t *testing.T) {
		code, out, _ := runCLI(t, "help", "codes", "--json")
		if code != engine.ExitOK {
			t.Fatalf("退出码 %d，期望 0", code)
		}
		data, _ := decodeResult(t, out)["data"].(map[string]any)
		list, _ := data["codes"].([]any)
		if len(list) != len(codes.All()) {
			t.Fatalf("返回 %d 个码，登记表有 %d 个", len(list), len(codes.All()))
		}
		seen := map[string]bool{}
		for _, item := range list {
			m, _ := item.(map[string]any)
			c, _ := m["code"].(string)
			seen[c] = true
			info, ok := codes.Lookup(codes.Code(c))
			if !ok {
				t.Fatalf("返回了未登记的码 %q", c)
			}
			if exit, _ := m["exit"].(float64); int(exit) != info.Exit {
				t.Fatalf("%s 的退出码 %v，登记表是 %d", c, m["exit"], info.Exit)
			}
			if desc, _ := m["desc"].(string); desc != info.Desc {
				t.Fatalf("%s 的含义与登记表不一致", c)
			}
		}
		if len(seen) != len(codes.All()) {
			t.Fatalf("去重后只有 %d 个码，登记表有 %d 个", len(seen), len(codes.All()))
		}
	})
}

// A panic must not escape the command layer: the desktop shell links this
// package into its own process, so an unrecovered panic would close the window
// and the web shell would only see a dead child. The contract after a panic is
// the same as any other failure — one JSON line on stdout, exit 1, stack on
// stderr where events normally go.
func TestPanicBecomesAnErrorEnvelope(t *testing.T) {
	var out, errb bytes.Buffer
	code := runBuffered(Options{Out: &out, Err: &errb}, func(Options) int {
		panic("boom")
	})
	if code != engine.ExitFailure {
		t.Fatalf("退出码 %d，期望 %d", code, engine.ExitFailure)
	}
	res := decodeResult(t, out.String())
	if ok, _ := res["ok"].(bool); ok {
		t.Fatalf("panic 后不该报 ok:true：%v", res)
	}
	if got := errorCode(t, res); got != string(codes.Internal) {
		t.Fatalf("错误码 %q，期望 %q", got, codes.Internal)
	}
	msg, _ := res["error"].(map[string]any)["msg"].(string)
	if !strings.Contains(msg, "boom") {
		t.Fatalf("错误信息应带上 panic 值，实际 %q", msg)
	}
	if !strings.Contains(errb.String(), "panic: boom") || !strings.Contains(errb.String(), "goroutine") {
		t.Fatalf("stderr 应包含 panic 值与栈，实际 %q", errb.String())
	}
}

// A panic that happens after the command already wrote its result must not
// leave two lines behind: stdout is what every shell parses as one JSON object.
func TestPanicAfterResultLeavesOneLine(t *testing.T) {
	var out, errb bytes.Buffer
	code := runBuffered(Options{Out: &out, Err: &errb}, func(o Options) int {
		fmt.Fprintln(o.Out, `{"ok":true,"data":{"half":"written"}}`)
		panic("boom after emit")
	})
	if code != engine.ExitFailure {
		t.Fatalf("退出码 %d，期望 %d", code, engine.ExitFailure)
	}
	res := decodeResult(t, out.String())
	if got := errorCode(t, res); got != string(codes.Internal) {
		t.Fatalf("错误码 %q，期望 %q", got, codes.Internal)
	}
	if strings.Contains(out.String(), "half") {
		t.Fatalf("panic 前的半截结果应被丢弃，实际 %q", out.String())
	}
}

// A command that returns normally must keep its own exit code and output: the
// guard wraps every call, so a bug there would rewrite the result of all 48
// commands.
func TestPanicGuardKeepsNormalResults(t *testing.T) {
	var out, errb bytes.Buffer
	code := runBuffered(Options{Out: &out, Err: &errb}, func(o Options) int {
		fmt.Fprintln(o.Out, `{"ok":true,"data":{"kept":1}}`)
		return 7
	})
	if code != 7 {
		t.Fatalf("退出码 %d，期望 7", code)
	}
	if !strings.Contains(out.String(), `"kept"`) {
		t.Fatalf("正常结果不该被丢弃，实际 %q", out.String())
	}
	if errb.Len() != 0 {
		t.Fatalf("正常返回不该往 stderr 写东西：%q", errb.String())
	}
}
