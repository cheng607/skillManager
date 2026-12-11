// Help text is data, not code paths: one map from command path to usage keeps
// `--help` and the README from drifting apart.
package cli

import (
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
  bind        plan|apply                      把 skill 接到工具的目录
  unbind      plan|apply
  batch       plan|apply                      批量接入/断开/移除
  verify      [--tool T]                      校验账本与磁盘
  doctor                                      体检：漂移、孤儿、外部条目、frontmatter
  checkpoint  list|show|diff|restore|apply
  recover     status|plan|apply|keep          崩溃后的恢复
  plan        list|cancel
  version                                     版本、提交号与构建时间
  help        [命令] | exits | codes          帮助、退出码与错误码

全局 flag
  --json       输出 JSON 结果（help 与 version 默认给人读）
  --dry-run    只做预检并列出将执行的 WriteOp，不写盘、不落计划
  --yes        生成计划后立即执行（一次性完成 plan+apply）
  --help       显示帮助
  --force      覆盖已有仓库元数据（repo init）
  --here       用当前目录作为仓库路径（repo init）

所有写盘命令都是 plan → apply 两段：plan 只读，apply 必须带 --plan <id>。
退出码见 skillm help exits，错误码与处置见 skillm help codes。`

var usage = map[string]string{
	"repo": `repo 子命令
  skillm repo init --path D:/skills [--force]
  skillm repo init --here                 在当前目录初始化（等价于 --path .）
  skillm repo info
  skillm repo move --to E:/skills
  skillm repo apply --plan <id> [--delete-old]`,

	"repo init": `skillm repo init --path <目录> [--force] [--dry-run]

把目录初始化为 skill 仓库：写 .skillm/repo.json、meta.json，并把 config.json
指向它。目录里已有的 skill 文件夹会被接管，内容不动。

--path 必须显式给出（或用 --here 表明"就用当前目录"），避免在工作目录里
误建仓库。--force 重建已存在的仓库元数据。`,

	"repo move": `skillm repo move --to <新路径> [--yes]

把仓库整体迁到另一个位置：链接按新位置重建，旧仓默认保留。
--delete-old 只在 apply 阶段生效（旧仓归档而非删除）。`,

	"skill list": `skillm skill list [--group <组名|未分组|ungrouped>] [--state on|off] [--q <关键词>]

列表来自磁盘（存在性）与 meta.json（元数据）的并集。
  --group  只看某个分组；未分组 或 ungrouped 只看没有分组的
  --state  on 只看启用中，off 只看已停用
  --q      在 id、description、tags 里做不区分大小写的匹配
输出带 count（过滤后）与 total（过滤前）。`,

	"skill show": `skillm skill show <id>

返回 meta、frontmatter（顶层标量，块标量已折叠成正文）、frontmatterTree
（保留嵌套结构）、文件树、内容指纹与当前投影。`,

	"skill add": `skillm skill add <文件夹|git-url> [--as NAME] [--move] [--git] [--ref REF] [--yes]

文件夹：默认「复制」进仓库，源目录原样保留；--move 是「收编」，源目录被移进仓库。
--git：浅克隆（--depth 1），--ref 可指定分支或标签。
--yes：预演后立即执行。`,

	"skill new": `skillm skill new <name> [--desc TEXT] [--dry-run]

新建一个带合法 frontmatter 的 skill 目录。`,

	"skill remove": `skillm skill remove <id> [--yes]

把 skill 目录挪进备份区（可回滚），仍被接入时先 unbind。`,

	"skill enable": `skillm skill enable <id> [--dry-run]

启用并把停用时断开的投影全部重建（重建后读回校验）。工具已删除时跳过并保留
在 pausedTools 里，下次启用再试。`,

	"skill disable": `skillm skill disable <id> [--dry-run]

停用并断开所有投影，工具目录里不再有链接；被断开的工具记进 pausedTools。`,

	"skill set-group": `skillm skill set-group <id> <组名|null>`,

	"skill upstream": `skillm skill upstream <id>

比较本地 commit 与远端（按 ref 查 refs/heads 与 refs/tags）。只比较，不拉取。`,

	"bind plan": `skillm bind plan --skill <id> --tool <tool> [--yes] [--dry-run]

预演接线。目标目录已被非本仓库内容占用时直接拒绝（E_PRECHECK_FAILED），
不会给出一个 apply 必然失败的计划。`,

	"unbind plan": `skillm unbind plan --skill <id> --tool <tool> [--yes]`,

	"batch plan": `skillm batch plan --skills a,b,c --tool <tool> --op bind|unbind|remove [--yes]

批量子计划串行执行，遇第一个失败即停；失败的计划保留可重试。`,

	"verify": `skillm verify [--tool <tool>]

逐条核对账本：链接是否存在、指向是否正确、内容指纹是否一致。只读，不要求仓库已初始化；
空核对范围带 repoReady/notice 说明原因，不报 E_REPO_MISSING。漂移不改退出码，
看 bad 与 entries[].status；仓库健康请用 doctor。`,

	"doctor": `skillm doctor

交叉核对 meta、目录、账本、每个工具目录与 frontmatter，输出 checks（逐条）
与 warnings（按类聚合）。`,

	"tool adapter": `skillm tool adapter <list|show|test|save|remove|restore>

  show <id>          查看适配器定义（只读）
  test <id>          重新探测候选目录并解释命中原因
  save --file <json> | --b64 <base64>
  remove <id>        断开该工具全部投影并移除（内置写 tombstone，可 restore）
  restore <id>       恢复被移除的内置工具`,

	"checkpoint restore": `skillm checkpoint restore <id> [--yes]

生成回滚计划；迁移类检查点拒绝直接恢复，会引导反向迁移。`,

	"recover": `skillm recover status
  skillm recover plan <txnId> [--yes]      回滚未完成事务
  skillm recover apply --plan <id>
  skillm recover keep <txnId>              保留现状并清掉失效锁`,

	"plan cancel": `skillm plan cancel --plan <id>`,

	// 组级说明：`skillm skill --help` 只到组这一层，没有这些条目就会掉回总帮助，
	// 等于问「skill 有哪些子命令」却答了一份全量命令表。
	"skill": `skill 子命令
  list|show|add|new|remove|apply|enable|disable|set-group|upstream

单个命令的说明用 skillm skill <子命令> --help。`,

	"group": `group 子命令
  list|create|rename|delete|reorder`,

	"tool": `tool 子命令
  list|detect|scan|discover|adapter`,

	"bind": `bind 子命令
  skillm bind plan --skill <id> --tool <id>
  skillm bind apply --plan <id>`,

	"unbind": `unbind 子命令
  skillm unbind plan --skill <id> --tool <id>
  skillm unbind apply --plan <id>`,

	"batch": `batch 子命令
  skillm batch plan --skills a,b,c --tool <id> --op bind|unbind|remove
  skillm batch apply --plan <id>`,

	"checkpoint": `checkpoint 子命令
  list|show <id>|diff <id>|restore <id>|apply --plan <id>`,

	"plan": `plan 子命令
  skillm plan list
  skillm plan cancel --plan <id>`,

	"version": `skillm version

打印版本号、提交号与构建时间。版本号来自仓库根的 VERSION 文件，由 build.sh
在链接时注入；直接用 go build 出的二进制会显示 dev。`,

	"help": `skillm help [命令...]
  skillm help exits      查看退出码语义`,

	"exits": `退出码
  0  成功
  1  业务失败（参数合法但操作不成立，状态未变）
  2  用法错误（未知命令/flag、缺参数）
  3  需要人工干预：状态漂移、目标被占用、回读校验失败、有待恢复事务`,
}

// lookupUsage resolves the longest matching path, so `skill add --help` shows
// the command-level text and `repo --help` falls back to the group.
func lookupUsage(args []string) string {
	for i := len(args); i >= 0; i-- {
		if text, ok := usage[strings.Join(args[:i], " ")]; ok {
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
