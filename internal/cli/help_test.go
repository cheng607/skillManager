package cli

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"skillm/internal/codes"
	"skillm/internal/engine"
)

// Two rows with the same path would silently shadow each other: byPath keeps the
// last one, so one command's help would describe the other's behaviour.
func TestRegistryKeysAreUnique(t *testing.T) {
	if len(byPath) != len(registry) {
		t.Fatalf("登记表有 %d 条，索引只有 %d 个键——有重复路径", len(registry), len(byPath))
	}
	for i := range registry {
		c := &registry[i]
		if len(c.path) == 0 {
			t.Fatalf("第 %d 条没有路径", i)
		}
		if c.run == nil {
			t.Fatalf("%s 没有 handler", c.key())
		}
	}
}

// A command without a synopsis has no group page entry and no first line on its
// own page, which is how a command becomes invisible in `--help`.
func TestEveryCommandHasASynopsis(t *testing.T) {
	for i := range registry {
		c := &registry[i]
		t.Run(c.key(), func(t *testing.T) {
			if strings.TrimSpace(c.syn) == "" {
				t.Fatal("syn 为空")
			}
			if strings.Contains(c.syn, "\n") {
				t.Fatalf("syn 应该是单行：%q", c.syn)
			}
			// text 只写补充说明。若它又抄了一遍 syn，页面上会出现两遍用法。
			if strings.HasPrefix(strings.TrimSpace(c.text), "skillm ") {
				t.Fatal("text 不应以 skillm 开头（那是 syn 的位置）")
			}
		})
	}
}

// The page a user gets for `<command> --help` must be that command's own page,
// not the group's — otherwise the synopsis never shows up anywhere.
func TestEveryCommandResolvesToItsOwnPage(t *testing.T) {
	for i := range registry {
		c := &registry[i]
		t.Run(c.key(), func(t *testing.T) {
			got := lookupUsage(c.path)
			if got != commandPage(c) {
				t.Fatalf("lookupUsage(%v) 没有命中自己的页", c.path)
			}
			if !strings.Contains(got, c.syn) {
				t.Fatalf("页面上找不到 syn %q", c.syn)
			}
		})
	}
}

// Every `apply` refuses to run without --plan. The hint is what the user gets
// instead, so a new apply cannot ship without saying what to run next.
func TestEveryApplyHasAPlanHint(t *testing.T) {
	for i := range registry {
		c := &registry[i]
		if !c.planRequired() {
			continue
		}
		if strings.TrimSpace(c.planHint) == "" {
			t.Fatalf("%s 是 apply 但没有 planHint", c.key())
		}
	}
}

// Root help is the only page a user sees without knowing any command name, so a
// group missing from it is effectively undiscoverable.
func TestEveryRegistryGroupIsListedInRootUsage(t *testing.T) {
	seen := map[string]bool{}
	for i := range registry {
		g := registry[i].path[0]
		if seen[g] {
			continue
		}
		seen[g] = true
		t.Run(g, func(t *testing.T) {
			if !strings.Contains(rootUsage, "\n  "+g+" ") {
				t.Fatalf("命令组 %q 在 rootUsage 里找不到", g)
			}
		})
	}
}

// And the other direction: a name advertised on the root page must lead
// somewhere — a group with children, a single-word command, or a static page.
func TestEveryRootUsageNameResolves(t *testing.T) {
	for _, g := range rootUsageGroups(t) {
		t.Run(g, func(t *testing.T) {
			if _, ok := byPath[g]; ok {
				return
			}
			if len(childrenOf(g)) > 0 {
				return
			}
			if _, ok := staticPages[g]; ok {
				return
			}
			t.Fatalf("rootUsage 里列了 %q，但它既不是命令也不是命令组", g)
		})
	}
}

// rootUsageGroups reads the 命令组 block: lines of the form "  name  ..." between
// the 命令组 and 全局 flag headings.
func rootUsageGroups(t *testing.T) []string {
	t.Helper()
	start := strings.Index(rootUsage, "命令组\n")
	end := strings.Index(rootUsage, "全局 flag")
	if start < 0 || end < 0 || end < start {
		t.Fatal("rootUsage 的章节结构与预期不符（找不到 命令组 / 全局 flag）")
	}
	var out []string
	for _, line := range strings.Split(rootUsage[start:end], "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "-") || fields[0] == "命令组" {
			continue
		}
		out = append(out, fields[0])
	}
	return out
}

func TestLookupUsageFallsBackToTheLongestPrefix(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"精确两级", []string{"repo", "init"}, commandPage(byPath["repo init"])},
		{"多余参数仍命中命令", []string{"skill", "add", "D:/x"}, commandPage(byPath["skill add"])},
		{"三级命令", []string{"tool", "adapter", "show", "workbuddy"}, commandPage(byPath["tool adapter show"])},
		{"只有组时落到组说明", []string{"skill"}, groupPage("skill", childrenOf("skill"))},
		{"三级组落到组说明", []string{"tool", "adapter"}, groupPage("tool adapter", childrenOf("tool adapter"))},
		{"单级命令", []string{"doctor"}, commandPage(byPath["doctor"])},
		{"静态页", []string{"exits"}, staticPages["exits"]},
		{"未知命令落到总帮助", []string{"nope"}, rootUsage},
		{"空参数落到总帮助", nil, rootUsage},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := lookupUsage(c.args); got != c.want {
				t.Fatalf("lookupUsage(%v) 不是预期的条目", c.args)
			}
		})
	}
}

// Group pages are generated, so this is the only thing that keeps them from
// listing a child that does not exist: every child must be in its group page.
func TestGroupPagesListEveryChild(t *testing.T) {
	for _, g := range rootUsageGroups(t) {
		kids := childrenOf(g)
		if len(kids) == 0 {
			continue
		}
		page := groupPage(g, kids)
		for _, k := range kids {
			if !strings.Contains(page, k.syn) {
				t.Fatalf("%s 的组页里缺少子命令 %s", g, k.key())
			}
		}
	}
}

// `help commands` is the page scripts read to enumerate the CLI. It must be the
// table, not a summary of it.
func TestCommandsPageListsEveryCommand(t *testing.T) {
	page := commandsPage()
	for i := range registry {
		c := &registry[i]
		if !strings.Contains(page, c.key()) {
			t.Fatalf("help commands 里缺少 %s", c.key())
		}
	}
	if !strings.Contains(page, "共 "+strconv.Itoa(len(registry))+" 条") {
		t.Fatalf("help commands 的条数与登记表不一致")
	}
}

// resolve must prefer the longest registered path, and must name the available
// subcommands when handed a container — "unknown command: tool adapter" would
// leave the user to guess.
func TestResolve(t *testing.T) {
	t.Run("最长前缀", func(t *testing.T) {
		cmd, rest, err := resolve([]string{"skill", "add", "D:/x"})
		if err != nil {
			t.Fatal(err)
		}
		if cmd.key() != "skill add" || len(rest) != 1 || rest[0] != "D:/x" {
			t.Fatalf("解析成 %q rest=%v", cmd.key(), rest)
		}
	})
	t.Run("容器报缺少子命令", func(t *testing.T) {
		_, _, err := resolve([]string{"tool", "adapter"})
		be := asBizError(t, err)
		if be.Code != codes.Usage {
			t.Fatalf("code=%s", be.Code)
		}
		for _, want := range []string{"list", "show", "save", "restore"} {
			if !strings.Contains(be.Msg, want) {
				t.Fatalf("提示里没列出 %s：%s", want, be.Msg)
			}
		}
	})
	t.Run("未知命令", func(t *testing.T) {
		_, _, err := resolve([]string{"skill", "lst", "x", "y"})
		be := asBizError(t, err)
		if !strings.Contains(be.Msg, "unknown command: skill lst") {
			t.Fatalf("msg=%s", be.Msg)
		}
	})
}

func asBizError(t *testing.T, err error) *engine.BizError {
	t.Helper()
	if err == nil {
		t.Fatal("期望报错")
	}
	be, ok := err.(*engine.BizError)
	if !ok {
		t.Fatalf("期望 BizError，实际 %T：%v", err, err)
	}
	return be
}

// The exit-code table is the contract scripts branch on; every help page must
// carry it, including the fallback page for a command that does not exist.
func TestHelpTextAlwaysCarriesTheExitCodeTable(t *testing.T) {
	for _, path := range [][]string{nil, {"repo"}, {"skill", "add"}, {"nope", "at", "all"}} {
		text := helpText(path)
		for _, line := range engine.ExitCodeTable() {
			if !strings.Contains(text, line) {
				t.Fatalf("helpText(%v) 缺少退出码行 %q", path, line)
			}
		}
	}
}

// `help commands --json` is what scripts and the web shell read to enumerate the
// CLI, so it must be the table: every path present, and every path dispatchable.
func TestHelpCommandsJSONMatchesTheRegistry(t *testing.T) {
	code, out, _ := runCLI(t, "help", "commands", "--json")
	if code != engine.ExitOK {
		t.Fatalf("退出码 %d", code)
	}
	var got struct {
		Data struct {
			Commands []struct {
				Path []string `json:"path"`
				Syn  string   `json:"syn"`
				Plan bool     `json:"plan"`
			} `json:"commands"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &got); err != nil {
		t.Fatalf("不是合法 JSON：%v", err)
	}
	if len(got.Data.Commands) != len(registry) {
		t.Fatalf("列出 %d 条，登记表有 %d 条", len(got.Data.Commands), len(registry))
	}
	for i, row := range got.Data.Commands {
		want := &registry[i]
		if strings.Join(row.Path, " ") != want.key() {
			t.Fatalf("第 %d 条是 %v，期望 %v", i, row.Path, want.path)
		}
		if row.Syn != want.syn {
			t.Fatalf("%s 的 syn 与登记表不一致", want.key())
		}
		if row.Plan != want.planRequired() {
			t.Fatalf("%s 的 plan 标记不一致", want.key())
		}
		// 列表里的每条都必须能被 dispatch 解析出来，否则页面在说谎。
		if _, _, err := resolve(row.Path); err != nil {
			t.Fatalf("%v 解析失败：%v", row.Path, err)
		}
	}
}
