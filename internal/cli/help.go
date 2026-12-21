// Help text is data, not code paths: command pages come from the registry, so a
// command cannot be added without a page, and a page cannot describe a command
// the binary does not have. Only the pages that exist without a store — help,
// version, exits — are written by hand below.
package cli

import (
	"fmt"
	"strings"

	"skillm/internal/engine"
)

const rootUsage = `skillm — 一份内容，多个工具共用

用法
  skillm <命令组> <子命令> [参数] [--flags]
  skillm <命令组> <子命令> --help        查看该命令的说明

命令组
  repo        init|info|move|apply            仓库初始化与迁移
  skill       list|show|add|new|remove|apply|enable|disable|set-group|upstream
  group       list|create|rename|delete|reorder
  tool        list|detect|scan|discover|adapter
  intake      scan|plan|apply                 刷新：把工具目录里没入库的 skill 收进仓库
  bind        plan|apply                      把 skill 接到工具的目录
  unbind      plan|apply
  batch       plan|apply                      批量接入/断开/移除
  effective   [--tool T]                      生效视图：工具此刻会加载什么、为什么没加载
  matrix                                      矩阵：skill × 工具，一屏看完全部接入
  verify      [--tool T]                      校验账本与磁盘
  doctor                                      体检：漂移、孤儿、外部条目、frontmatter
  checkpoint  list|show|diff|restore|apply
  recover     status|plan|apply|keep          崩溃后的恢复
  plan        list|cancel
  version                                     版本、提交号与构建时间
  help        [命令] | exits | codes | commands  帮助、退出码、错误码与命令表

全局 flag
  --json       输出 JSON 结果（help 与 version 默认给人读）
  --dry-run    只做预检并列出将执行的 WriteOp，不写盘、不落计划
  --yes        生成计划后立即执行（一次性完成 plan+apply）
  --help       显示帮助
  --force      覆盖已有仓库元数据（repo init）
  --here       用当前目录作为仓库路径（repo init）

所有写盘命令都是 plan → apply 两段：plan 只读，apply 必须带 --plan <id>。
退出码见 skillm help exits，错误码与处置见 skillm help codes，全部命令见
skillm help commands。`

// staticPages are the pages that must answer before the store is opened: `help`
// and `version` are handled in run() ahead of engine.New, `exits` is a subtopic
// of help. Everything else is generated from the registry.
var staticPages = map[string]string{
	"help": `skillm help [命令...]
  skillm help exits      查看退出码语义
  skillm help codes      查看错误码、处置与退出码
  skillm help commands   列出全部命令（含单行用法）

不带参数时打印总帮助。`,

	"version": `skillm version

打印版本号、提交号与构建时间。版本号来自仓库根的 VERSION 文件，由 build.sh
在链接时注入；直接用 go build 出的二进制会显示 dev。`,

	"exits": `退出码
  0  成功
  1  业务失败（参数合法但操作不成立，状态未变）
  2  用法错误（未知命令/flag、缺参数）
  3  需要人工干预：状态漂移、目标被占用、回读校验失败、有待恢复事务`,
}

// commandPage is one command's page: the synopsis line, then whatever prose the
// registry carries. Commands with no prose still get a page, which beats falling
// back to the group page and looking undocumented.
func commandPage(cmd *command) string {
	if cmd.text == "" {
		return cmd.syn
	}
	return cmd.syn + "\n\n" + cmd.text
}

// groupPage stacks the synopsis of every child. Generated rather than written
// out, so a new subcommand appears in its group page the moment it is
// registered — the hand-written lists this replaced were wrong within a week.
func groupPage(key string, kids []*command) string {
	var b strings.Builder
	b.WriteString(key + " 子命令\n")
	for _, k := range kids {
		b.WriteString("  " + k.syn + "\n")
	}
	fmt.Fprintf(&b, "\n单个命令的说明用 skillm %s <子命令> --help。", key)
	return b.String()
}

// commandsPage prints the registry itself, one line per command. This is the
// page scripts can read instead of grepping the source: `skillm help commands`
// cannot list a command the binary does not have.
func commandsPage() string {
	width := 0
	for i := range registry {
		width = max(width, len(registry[i].key()))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "全部命令（共 %d 条；由 internal/cli/registry.go 的登记表生成）\n", len(registry))
	for i := range registry {
		c := &registry[i]
		fmt.Fprintf(&b, "\n  %-*s  %s", width, c.key(), c.syn)
	}
	return b.String()
}

// lookupUsage resolves the longest matching path: a command page first, then a
// group page, then the hand-written pages, then the root page.
func lookupUsage(args []string) string {
	if len(args) > 0 && args[0] == "commands" {
		return commandsPage()
	}
	for n := len(args); n >= 1; n-- {
		key := strings.Join(args[:n], " ")
		if cmd, ok := byPath[key]; ok {
			return commandPage(cmd)
		}
		if kids := childrenOf(key); len(kids) > 0 {
			return groupPage(key, kids)
		}
	}
	if len(args) > 0 {
		if text, ok := staticPages[args[0]]; ok {
			return text
		}
	}
	return rootUsage
}

// helpText is the whole help page for a command path: usage, then the exit
// code contract, so `--help` answers both "how do I call this" and "what does a
// non-zero exit mean".
func helpText(args []string) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(lookupUsage(args), "\n"))
	b.WriteString("\n\n退出码\n")
	for _, line := range engine.ExitCodeTable() {
		b.WriteString("  " + line + "\n")
	}
	return b.String()
}
