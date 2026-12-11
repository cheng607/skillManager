package cli

import (
	"strings"
	"testing"

	"skillm/internal/engine"
)

// Every usage key must resolve to its own text. A key like "skill  add" (double
// space) or "checkpoint  restore" would silently never match, so `--help` would
// fall back to the parent group and the command would look undocumented.
func TestUsageKeysResolveToThemselves(t *testing.T) {
	for key := range usage {
		t.Run(key, func(t *testing.T) {
			if got := lookupUsage(strings.Fields(key)); got != usage[key] {
				t.Fatalf("lookupUsage(%q) 没有命中自己的条目", key)
			}
		})
	}
}

// Root help is the only page a user sees without knowing any command name, so a
// group that exists in `usage` but is missing from rootUsage is effectively
// undiscoverable.
func TestEveryUsageGroupIsListedInRootUsage(t *testing.T) {
	for key := range usage {
		group := strings.Fields(key)[0]
		if group == "exits" {
			continue // exits 是 help 的子话题，不出现在命令组里
		}
		t.Run(group, func(t *testing.T) {
			if !strings.Contains(rootUsage, "\n  "+group+" ") {
				t.Fatalf("命令组 %q 在 rootUsage 里找不到", group)
			}
		})
	}
}

// And the other direction: a group advertised on the root page must have its own
// help entry, otherwise `skillm <group> --help` silently answers with the root
// page instead of the group's subcommands.
func TestEveryRootUsageGroupHasAnEntry(t *testing.T) {
	groups := rootUsageGroups(t)
	if len(groups) == 0 {
		t.Fatal("没能从 rootUsage 里解析出命令组")
	}
	for _, g := range groups {
		t.Run(g, func(t *testing.T) {
			if _, ok := usage[g]; !ok {
				t.Fatalf("rootUsage 里列了 %q，但 usage 里没有它的说明", g)
			}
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
		{"精确两级", []string{"repo", "init"}, usage["repo init"]},
		{"多余参数仍命中命令", []string{"skill", "add", "D:/x"}, usage["skill add"]},
		{"只有组时落到组说明", []string{"skill"}, usage["skill"]},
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
