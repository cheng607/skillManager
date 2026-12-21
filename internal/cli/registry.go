// Command registry: one entry per command, holding how it is addressed, what it
// runs, and what --help says about it.
//
// The table exists because a command used to live in five places at once — a
// branch of the dispatch switch, a key in the help map, a line in the root page,
// a case in the adapter sub-switch, a line in docs/cli.md — and adding one meant
// remembering all five. Here the handler and its documentation are the same
// entry, group pages are generated from the entries below, and `help commands`
// prints the table itself, so a script can enumerate what the binary really has
// instead of trusting a copy.
package cli

import (
	"fmt"
	"strings"

	"skillm/internal/codes"
	"skillm/internal/engine"
	"skillm/internal/model"
)

// call is one resolved invocation: the registered path that matched, the
// positional arguments after it, and the parsed flags.
type call struct {
	path  []string
	rest  []string
	flags map[string]string
}

// name is the last path element — the word that decides behaviour for the few
// commands that share a handler (`skill enable` / `skill disable`,
// `tool adapter show` / `test`).
func (c call) name() string { return c.path[len(c.path)-1] }

// group is the first path element: the word `--plan` hints and group pages are
// keyed by.
func (c call) group() string { return c.path[0] }

func (c call) flag(name string) string { return c.flags[name] }

// on reports a boolean flag. Flags are strings on the way in because the same
// parser serves both `--yes` and `--path X`.
func (c call) on(name string) bool { return c.flags[name] == "true" }

// need returns the positional arguments, or the usage error to raise when there
// are fewer than n. usage is the same line the help page shows, so the error a
// user hits and the documentation they read cannot disagree.
func (c call) need(n int, usage string) ([]string, error) {
	if len(c.rest) < n {
		return nil, &engine.BizError{Code: codes.Usage, Msg: usage}
	}
	return c.rest, nil
}

// handler is the body of one command. The result is `any` because each command
// has its own typed shape (see out.go); planID is non-empty only for plan-only
// commands, and warnings ride along on the envelope rather than the result.
type handler func(*engine.Engine, call) (any, string, []model.Warning, error)

// command is one row of the table.
//
//	syn  — the one-line usage. Group pages are built by stacking these, and it
//	       is the first line of the command's own page.
//	text — the prose under it. Optional; without it the page is syn + exit
//	       codes, which is already better than falling back to the group page.
//	planHint — only on `apply`: what to run instead when --plan is missing.
type command struct {
	path     []string
	syn      string
	text     string
	planHint string
	// noUI keeps a command out of the local web shell (cmd/skillmui). The shell
	// validates argv against this table rather than keeping its own copy, so a
	// newly registered command is reachable from the UI without a second edit;
	// only the ones that can move or delete the whole repository are withheld,
	// and they say so here instead of in a list on the other side of the repo.
	noUI bool
	run  handler
}

// key is the space-joined path, the form users type and the form help lookups
// receive.
func (c *command) key() string { return strings.Join(c.path, " ") }

// registry is the whole command surface, in the order `help commands` prints it.
// Adding a command means adding a row here and writing its handler in
// handlers.go — there is no second list to update.
var registry = []command{
	// ---- 仓库 ----
	{
		path: []string{"repo", "init"},
		syn:  "skillm repo init --path <目录> [--force] [--dry-run]",
		text: `把目录初始化为 skill 仓库：写 .skillm/repo.json、meta.json，并把 config.json
指向它。目录里已有的 skill 文件夹会被接管，内容不动。

--path 必须显式给出（或用 --here 表明"就用当前目录"），避免在工作目录里
误建仓库。--force 重建已存在的仓库元数据。`,
		run: repoInit,
	},
	{
		path: []string{"repo", "info"},
		syn:  "skillm repo info",
		run:  repoInfo,
	},
	{
		path: []string{"repo", "move"},
		syn:  "skillm repo move --to <新路径> [--yes]",
		text: `把仓库整体迁到另一个位置：链接按新位置重建，旧仓默认保留。
--delete-old 只在 apply 阶段生效（旧仓归档而非删除）。`,
		// 整个仓库搬家：路径、链接、账本一起动，只留给人从命令行发起。
		noUI: true,
		run:  repoMove,
	},
	{
		path:     []string{"repo", "apply"},
		syn:      "skillm repo apply --plan <id> [--delete-old]",
		planHint: "repo move --to E:/skills 先出计划（--yes 可一步完成）",
		noUI:     true, // repo move 的计划只该由 CLI 执行
		run:      repoApply,
	},

	// ---- skill ----
	{
		path: []string{"skill", "list"},
		syn:  "skillm skill list [--group <组名|未分组|ungrouped>] [--state on|off] [--q <关键词>]",
		text: `列表来自磁盘（存在性）与 meta.json（元数据）的并集。
  --group  只看某个分组；未分组 或 ungrouped 只看没有分组的
  --state  on 只看启用中，off 只看已停用
  --q      在 id、description、tags 里做不区分大小写的匹配
输出带 count（过滤后）与 total（过滤前）。`,
		run: skillList,
	},
	{
		path: []string{"skill", "show"},
		syn:  "skillm skill show <id>",
		text: `返回 meta、frontmatter（顶层标量，块标量已折叠成正文）、frontmatterTree
（保留嵌套结构）、文件树、内容指纹与当前投影。`,
		run: skillShow,
	},
	{
		path: []string{"skill", "add"},
		syn:  "skillm skill add <文件夹|git-url> [--as NAME] [--move] [--replace] [--git] [--ref REF] [--yes]",
		text: `文件夹：默认「复制」进仓库，源目录原样保留；--move 是「收编」，源目录被移进仓库。
--move 的源在某个工具的技能目录里时，同一事务会就地建回投影，那个工具不必再被手动接一次。
--replace：仓库已有同名 skill 时，让工具目录里的这份接管；旧版移进备份区（不删），路径写在预演摘要里。
--git：浅克隆（--depth 1），--ref 可指定分支或标签。
--yes：预演后立即执行。`,
		run: skillAdd,
	},
	{
		path: []string{"skill", "new"},
		syn:  "skillm skill new <name> [--desc TEXT] [--dry-run]",
		text: `新建一个带合法 frontmatter 的 skill 目录。`,
		run:  skillNew,
	},
	{
		path: []string{"skill", "remove"},
		syn:  "skillm skill remove <id> [--yes]",
		text: `把 skill 目录挪进备份区（可回滚），仍被接入时先 unbind。`,
		run:  skillRemove,
	},
	{
		path: []string{"skill", "enable"},
		syn:  "skillm skill enable <id> [--dry-run]",
		text: `启用并把停用时断开的投影全部重建（重建后读回校验）。工具已删除时跳过并保留
在 pausedTools 里，下次启用再试。`,
		run: skillEnable,
	},
	{
		path: []string{"skill", "disable"},
		syn:  "skillm skill disable <id> [--dry-run]",
		text: `停用并断开所有投影，工具目录里不再有链接；被断开的工具记进 pausedTools。`,
		run:  skillDisable,
	},
	{
		path: []string{"skill", "set-group"},
		syn:  "skillm skill set-group <id> <组名|null>",
		run:  skillSetGroup,
	},
	{
		path: []string{"skill", "upstream"},
		syn:  "skillm skill upstream <id>",
		text: `比较本地 commit 与远端（按 ref 查 refs/heads 与 refs/tags）。只比较，不拉取。`,
		run:  skillUpstream,
	},
	{
		path:     []string{"skill", "apply"},
		syn:      "skillm skill apply --plan <id>",
		planHint: "skill add <路径> --yes 一步完成；或先 skill add 出计划",
		run:      skillApply,
	},

	// ---- 分组 ----
	{
		path: []string{"group", "list"},
		syn:  "skillm group list",
		run:  groupList,
	},
	{
		path: []string{"group", "create"},
		syn:  "skillm group create <name> [--color C]",
		run:  groupCreate,
	},
	{
		path: []string{"group", "rename"},
		syn:  "skillm group rename <old> <new> [--color C]",
		run:  groupRename,
	},
	{
		path: []string{"group", "delete"},
		syn:  "skillm group delete <name>",
		run:  groupDelete,
	},
	{
		path: []string{"group", "reorder"},
		syn:  "skillm group reorder <a,b,c>",
		run:  groupReorder,
	},

	// ---- 工具 ----
	{
		path: []string{"tool", "list"},
		syn:  "skillm tool list",
		text: `列内置工具、适配器工具与被隐藏的工具，含绑定数、是否可编辑、探测到的目录。`,
		run:  toolList,
	},
	{
		path: []string{"tool", "detect"},
		syn:  "skillm tool detect",
		text: `重新探测每个工具的候选目录，与 tool list 同一份结果，只是强制重扫。`,
		run:  toolDetect,
	},
	{
		path: []string{"tool", "scan"},
		syn:  "skillm tool scan [--tool T]",
		text: `扫描工具目录里已有的 skill，列出可接管（仓库里还没有）的条目。`,
		run:  toolScan,
	},
	{
		path: []string{"tool", "discover"},
		syn:  "skillm tool discover",
		text: `在全盘候选位置找尚未登记的工具，输出可保存的适配器草案。`,
		run:  toolDiscover,
	},
	{
		path: []string{"intake", "scan"},
		syn:  "skillm intake scan",
		text: `只读：把所有已探测工具目录里不属于本仓库的 skill 合并成一行一个，标出判定
（new 未入库 / diff 同名不同版 / same 内容相同 / managed 已纳管 / blocked 不可纳入）
与来源工具。界面的「刷新」按钮跑的就是这条——下载来的 skill 落在工具目录里，
仓库不知道它们，刷新负责把它们找出来，但不动任何文件。`,
		run: intakeScan,
	},
	{
		path: []string{"intake", "plan"},
		syn:  "skillm intake plan --paths <目录,目录,...> [--replace] [--yes]",
		text: `把选中的工具目录条目纳入仓库：每条各生成一个 skill.add 子计划（移进仓库、
仓库同名先归档、在原工具目录就地建回投影），这里聚合成一个可预演的计划。
每条各有自己的备份与检查点，可以单独回退。

--replace：仓库已有同名时让工具目录这份接管（旧版整份移入备份区），
这就是「用下载来的新版更新仓库」的唯一可回退实现。`,
		run: intakePlan,
	},
	{
		path:     []string{"intake", "apply"},
		syn:      "skillm intake apply --plan <id>",
		planHint: "intake plan --paths <目录> 先出计划",
		text: `按顺序执行 intake 计划里的子计划。中途失败时，已完成的保留，同一个 plan id
可以重跑剩下的条目；失败那条停在原地，不会把前面的成功一起回滚。`,
		run: intakeApply,
	},
	{
		path: []string{"tool", "adapter", "list"},
		syn:  "skillm tool adapter list",
		run:  adapterList,
	},
	{
		path: []string{"tool", "adapter", "show"},
		syn:  "skillm tool adapter show <id>          查看适配器定义（只读）",
		run:  adapterShow,
	},
	{
		path: []string{"tool", "adapter", "test"},
		syn:  "skillm tool adapter test <id>          重新探测候选目录并解释命中原因",
		run:  adapterTest,
	},
	{
		path: []string{"tool", "adapter", "save"},
		syn:  "skillm tool adapter save --file <json> | --b64 <base64>",
		text: `适配器是数据不是代码：一段 JSON 描述探测目录、接线方式与回读校验。
桌面端写不了文件，所以同时接受 base64 载荷。`,
		run: adapterSave,
	},
	{
		path: []string{"tool", "adapter", "remove"},
		syn:  "skillm tool adapter remove <id>        断开该工具全部投影并移除（内置写 tombstone，可 restore）",
		run:  adapterRemove,
	},
	{
		path: []string{"tool", "adapter", "restore"},
		syn:  "skillm tool adapter restore <id>       恢复被移除的内置工具",
		run:  adapterRestore,
	},

	// ---- 接入 ----
	{
		path: []string{"bind", "plan"},
		syn:  "skillm bind plan --skill <id> --tool <tool> [--yes] [--dry-run]",
		text: `预演接线。目标目录已被非本仓库内容占用时直接拒绝（E_PRECHECK_FAILED），
不会给出一个 apply 必然失败的计划。`,
		run: bindPlan,
	},
	{
		path:     []string{"bind", "apply"},
		syn:      "skillm bind apply --plan <id>",
		planHint: "bind plan --skill S --tool T（--yes 可一步完成）",
		run:      bindApply,
	},
	{
		path: []string{"unbind", "plan"},
		syn:  "skillm unbind plan --skill <id> --tool <tool> [--yes]",
		run:  unbindPlan,
	},
	{
		path:     []string{"unbind", "apply"},
		syn:      "skillm unbind apply --plan <id>",
		planHint: "unbind plan --skill S --tool T（--yes 可一步完成）",
		run:      unbindApply,
	},
	{
		path: []string{"batch", "plan"},
		syn:  "skillm batch plan --skills a,b,c --tool <tool> --op bind|unbind|remove [--yes]",
		text: `批量子计划串行执行，遇第一个失败即停；失败的计划保留可重试。`,
		run:  batchPlan,
	},
	{
		path:     []string{"batch", "apply"},
		syn:      "skillm batch apply --plan <id>",
		planHint: "batch plan --skills a,b --tool T --op bind（--yes 可一步完成）",
		run:      batchApply,
	},
	{
		path: []string{"effective"},
		syn:  "skillm effective [--tool <tool>]",
		text: `列出每个工具此刻真正会加载什么。目录里有、链接还通、SKILL.md 能解析的才算生效；
断链、缺 SKILL.md、frontmatter 不合法归为「读不到」；不是仓库内容的目录或链接归为
「外部条目」——会加载，但 skillm 不管它。

notLoaded 回答另一半问题：仓库里启用着、但这个工具读不到的是什么，以及账本说已接入、
工具目录里却找不到的投影。

只读，不要求仓库已初始化。适配器没有优先级模型，所以本视图不猜「同名谁遮蔽谁」：
只扫描适配器声明的那一个生效目录，其余候选目录列在 dirs 里并注明「未扫描」。`,
		run: effective,
	},
	{
		path: []string{"matrix"},
		syn:  "skillm matrix",
		text: `把生效视图折成一张 skill × 工具的表：行是 skill，列是适配器，格是它在这个工具里的
状态（生效、读不到、外部、未接入、停用、未知）。

这不是第二次扫描：数据全部来自 effective，两个视图不会互相打架。仓库里没有、只在某个
工具目录里存在的 skill 也会占一行——那正是要暴露的重复。未探测到的工具仍然占一列，
因为「这个 skill 没在那个工具里」本身就是答案。

只读，不要求仓库已初始化。`,
		run: matrix,
	},
	{
		path: []string{"verify"},
		syn:  "skillm verify [--tool <tool>]",
		text: `逐条核对账本：链接是否存在、指向是否正确、内容指纹是否一致。只读，不要求仓库已初始化；
空核对范围带 repoReady/notice 说明原因，不报 E_REPO_MISSING。漂移不改退出码，
看 bad 与 entries[].status；仓库健康请用 doctor。`,
		run: verify,
	},
	{
		path: []string{"doctor"},
		syn:  "skillm doctor",
		text: `交叉核对 meta、目录、账本、每个工具目录与 frontmatter，输出 checks（逐条）
与 warnings（按类聚合）。`,
		run: doctor,
	},

	// ---- 检查点与恢复 ----
	{
		path: []string{"checkpoint", "list"},
		syn:  "skillm checkpoint list",
		run:  checkpointList,
	},
	{
		path: []string{"checkpoint", "show"},
		syn:  "skillm checkpoint show <id>",
		run:  checkpointShow,
	},
	{
		path: []string{"checkpoint", "diff"},
		syn:  "skillm checkpoint diff <id>",
		run:  checkpointDiff,
	},
	{
		path: []string{"checkpoint", "restore"},
		syn:  "skillm checkpoint restore <id> [--yes]",
		text: `生成回滚计划；迁移类检查点拒绝直接恢复，会引导反向迁移。`,
		run:  checkpointRestore,
	},
	{
		path:     []string{"checkpoint", "apply"},
		syn:      "skillm checkpoint apply --plan <id>",
		planHint: "checkpoint restore <checkpointId> 先按检查点生成计划",
		run:      checkpointApply,
	},
	{
		path: []string{"recover", "status"},
		syn:  "skillm recover status",
		run:  recoverStatus,
	},
	{
		path: []string{"recover", "plan"},
		syn:  "skillm recover plan <txnId> [--yes]      回滚未完成事务",
		run:  recoverPlan,
	},
	{
		path:     []string{"recover", "apply"},
		syn:      "skillm recover apply --plan <id>",
		planHint: "recover plan <txnId> 先把待恢复事务转成回滚计划",
		run:      recoverApply,
	},
	{
		path: []string{"recover", "keep"},
		syn:  "skillm recover keep <txnId>              保留现状并清掉失效锁",
		run:  recoverKeep,
	},

	// ---- 计划 ----
	{
		path: []string{"plan", "list"},
		syn:  "skillm plan list",
		run:  planList,
	},
	{
		path: []string{"plan", "cancel"},
		syn:  "skillm plan cancel --plan <id>",
		run:  planCancel,
	},
}

// byPath indexes the table. Var initialization order is dependency order, so
// this runs after registry is built.
var byPath = indexCommands(registry)

func indexCommands(list []command) map[string]*command {
	m := make(map[string]*command, len(list))
	for i := range list {
		m[list[i].key()] = &list[i]
	}
	return m
}

// Paths lists every registered command path, in table order. Callers that need
// to enumerate the command surface (the web shell, `help commands`, e2e) read
// it here instead of keeping a copy that drifts.
func Paths() [][]string {
	out := make([][]string, 0, len(registry))
	for i := range registry {
		out = append(out, append([]string{}, registry[i].path...))
	}
	return out
}

// UIAllowed reports whether the local web shell (cmd/skillmui) may run argv.
//
// The shell used to carry its own group/subcommand whitelist, which meant a
// command added to the table was invisible to the UI until someone remembered
// to edit a map in another package. Here the answer comes from the same table
// dispatch uses, so "registered" and "reachable from the UI" cannot drift; the
// exceptions are the noUI rows and they are visible where the command is
// declared. Resolution is by longest prefix, exactly like dispatch, so the
// shell cannot reach a path the CLI does not have.
func UIAllowed(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("argv is required")
	}
	// `version` is answered before the engine is constructed — it has to work
	// when the machine state is missing or corrupt, which is exactly when
	// someone asks which build they are running — so it has no registry row.
	// It only reads, and the shell has always been allowed to ask.
	if argv[0] == "version" {
		return nil
	}
	cmd, _, err := resolve(argv)
	if err != nil {
		return fmt.Errorf("command not allowed")
	}
	if cmd.noUI {
		return fmt.Errorf("command not allowed from the web shell")
	}
	return nil
}

// resolve finds the longest registered prefix of args. Longest, not exact: the
// first word after a command is usually a positional (`skill show deck`), and a
// prefix match keeps that working without every handler having to re-split.
func resolve(args []string) (*command, []string, error) {
	for n := len(args); n >= 1; n-- {
		key := strings.Join(args[:n], " ")
		if cmd, ok := byPath[key]; ok {
			return cmd, args[n:], nil
		}
		// Only when the whole input is a container (`tool adapter`) is "missing
		// subcommand" the right diagnosis. `skill lst` has a subcommand — a wrong
		// one — and should be reported as an unknown command.
		if n == len(args) {
			if kids := childrenOf(key); len(kids) > 0 {
				names := make([]string, 0, len(kids))
				for _, k := range kids {
					names = append(names, k.path[len(k.path)-1])
				}
				return nil, nil, &engine.BizError{
					Code: codes.Usage,
					Msg:  fmt.Sprintf("%s 缺少子命令：%s", key, strings.Join(names, "|")),
				}
			}
		}
	}
	return nil, nil, unknownCommand(args)
}

// unknownCommand keeps the message the switch used to print: at most two words,
// so a mistyped positional does not end up in the error.
func unknownCommand(args []string) error {
	n := min(len(args), 2)
	return &engine.BizError{
		Code: codes.Usage,
		Msg:  "unknown command: " + strings.Join(args[:n], " "),
	}
}

// childrenOf lists the registered commands directly under key, in table order so
// the generated group pages read the same way on every run.
func childrenOf(key string) []*command {
	var out []*command
	prefix := key + " "
	for i := range registry {
		c := &registry[i]
		if strings.HasPrefix(c.key(), prefix) && !strings.Contains(c.key()[len(prefix):], " ") {
			out = append(out, c)
		}
	}
	return out
}

// planRequired reports whether this command needs --plan, and the hint to show
// when it is missing. Every `apply` does; the hint comes from the table so a new
// apply cannot ship without saying what to run instead.
func (c *command) planRequired() bool { return c.name() == "apply" }

func (c *command) name() string { return c.path[len(c.path)-1] }
