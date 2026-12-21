// Package codes is the single registry of failure and warning codes.
//
// Every E_/W_ code that can reach a user, a script or the UI is declared here
// once, with what it means, what to do about it and which process exit status
// it maps to. Call sites use the constants (compile-checked); the wire values
// stay the same strings the CLI, the docs and the shells already branch on.
//
// Two invariants are enforced by tests in this package:
//   - no production file may raise a code that is not registered here;
//   - docs/技术方案.md §8 must list exactly the registered codes.
//
// Adding a code is therefore a two-line change plus a doc row, and forgetting
// the doc row turns the build red instead of shipping a silent gap.
package codes

import "fmt"

// Code is a stable, machine-readable identifier. It is the value that appears
// in JSON as "code", in error text as the "E_X: msg" prefix, and in exit-code
// mapping.
type Code string

// Exit statuses are part of the public CLI contract: scripts and the desktop
// shells branch on them, so they are defined once, next to the codes that
// choose them.
const (
	ExitOK         = 0 // success
	ExitFailure    = 1 // business failure; the state is unchanged or unchanged by design
	ExitUsage      = 2 // bad arguments, unknown flag or command
	ExitNeedsHuman = 3 // state drift, conflict or unfinished transaction: a human must decide
)

// Failure codes. Grouped by the stage where they surface.
const (
	// Input and usage: the command itself is wrong.
	Usage Code = "E_USAGE"

	// Machine state and environment: nothing to do with the repository content.
	Internal     Code = "E_INTERNAL" // unexpected internal failure (a bug)
	State        Code = "E_STATE"    // config/state dir unusable
	Core         Code = "E_CORE"     // preview shell could not talk to the core
	Forbidden    Code = "E_FORBIDDEN"
	RepoMissing  Code = "E_REPO_MISSING"
	RepoMismatch Code = "E_REPO_MISMATCH"
	Locked       Code = "E_LOCKED"

	// Plan and transaction: the disk, ledger and plan disagree.
	PlanStale       Code = "E_PLAN_STALE"
	PrecheckFailed  Code = "E_PRECHECK_FAILED"
	VerifyFailed    Code = "E_VERIFY_FAILED"
	RecoveryPending Code = "E_RECOVERY_PENDING"
	BatchItem       Code = "E_BATCH_ITEM"
	// PlanPlatformMismatch is a plan written on the other OS: its link ops
	// carry a kind (junction/symlink) this machine cannot execute. Replaying
	// it would run mklink on macOS or ln on Windows, so it is refused before
	// any op executes.
	PlanPlatformMismatch Code = "E_PLAN_PLATFORM_MISMATCH"

	// Projections and paths: one entry drifted or is occupied.
	LinkFailed   Code = "E_LINK_FAILED"
	LinkMissing  Code = "E_LINK_MISSING"
	LinkDrift    Code = "E_LINK_DRIFT"
	LinkOccupied Code = "E_LINK_OCCUPIED"
	PathMissing  Code = "E_PATH_MISSING"
	PathOccupied Code = "E_PATH_OCCUPIED"
	FileDrift    Code = "E_FILE_DRIFT"
	LedgerDrift  Code = "E_LEDGER_DRIFT"
	NotInLedger  Code = "E_NOT_IN_LEDGER"

	// Skills, repository content and backups.
	NotFound      Code = "E_NOT_FOUND"
	Frontmatter   Code = "E_FRONTMATTER"
	UnsupportedOp Code = "E_UNSUPPORTED_OP"
	Unsupported   Code = "E_UNSUPPORTED"
	Insufficient  Code = "E_INSUFFICIENT_SPACE"
	BackupFailed  Code = "E_BACKUP_FAILED"
	NoBackup      Code = "E_NO_BACKUP"

	// Tools and adapters.
	UnsupportedTool     Code = "E_UNSUPPORTED_TOOL"
	UnsupportedLocation Code = "E_UNSUPPORTED_LOCATION"
	AdapterInvalid      Code = "E_ADAPTER_INVALID"
	ToolNotDetected     Code = "E_TOOL_NOT_DETECTED"

	// External commands and sources.
	GitSource      Code = "E_GIT_SOURCE"
	GitRefNotFound Code = "E_GIT_REF_NOT_FOUND"
	GitMissing     Code = "E_GIT_MISSING"
	GitCloneFailed Code = "E_GIT_CLONE_FAILED"
)

// Warning codes never change the exit status: they describe hygiene problems
// that doctor reports and the UI shows as a hint. They exist here so that the
// "E_ blocks, W_ advises" split is enforced rather than remembered.
const (
	WMetaGhost       Code = "W_META_GHOST"
	WSkillNoManifest Code = "W_SKILL_NO_MANIFEST"
	WFrontmatter     Code = "W_FRONTMATTER"
	WOrphanDir       Code = "W_ORPHAN_DIR"
	WLedgerOrphan    Code = "W_LEDGER_ORPHAN"
	WForeignEntry    Code = "W_FOREIGN_ENTRY"
	WUntrackedLink   Code = "W_UNTRACKED_LINK"
	WDrift           Code = "W_DRIFT"
	WStaleLock       Code = "W_STALE_LOCK"
	WLogCorrupt      Code = "W_LOG_CORRUPT"
	WSyncFolder      Code = "W_SYNC_FOLDER"
	WDiskUnknown     Code = "W_DISK_UNKNOWN"
	WRecoveryPending Code = "W_RECOVERY_PENDING"
	// Adapter trust: shipped adapters may be written from a vendor's docs rather
	// than a real install, and a tool that skips a symlinked manifest loads
	// nothing while every check says the link is fine. Both are warnings, not
	// failures: the write is legal, the outcome is not guaranteed.
	WAdapterUnverified Code = "W_ADAPTER_UNVERIFIED"
	WManifestIsLink    Code = "W_MANIFEST_IS_LINK"
	// WLinkKindMismatch is a ledger entry recorded on the other OS. The repo
	// was moved between systems; its projections need rebuilding, but the
	// ledger is the only proof of ownership, so doctor only advises and never
	// rewrites the kind on its own.
	WLinkKindMismatch Code = "W_LINK_KIND_MISMATCH"
)

// Info is one row of the registry. Desc says when a user sees the code; Fix is
// the next step offered by the UI and the docs; Exit is the process status the
// code maps to (0 for W_ codes, which are not failures).
type Info struct {
	Code Code
	Desc string
	Fix  string
	Exit int
}

// all is the registry, in the order shown by `skillm help codes` and by the
// error-code table in the docs.
var all = []Info{
	{Usage, "命令或参数不成立：未知命令/flag、缺参数、非法取值", "按提示修正命令后重试", ExitUsage},

	{State, "机器级状态不可用：config.json 损坏、状态目录不可写", "检查状态目录权限（Windows: %LOCALAPPDATA%/skillm；macOS: ~/Library/Application Support/skillm）；或重建 config.json", ExitFailure},
	{Internal, "未预期的内部错误（含被兜住的 panic），通常意味着代码缺陷", "记录 taskId 提 issue；栈在 stderr；先用 doctor 看状态", ExitFailure},
	{Core, "预览壳无法与核心进程通信（启动失败或输出非 JSON）", "重开窗口；用 CLI 复核同一条命令", ExitFailure},
	{Forbidden, "预览壳拒绝了请求：来源、令牌或方法不合法", "从界面发起，或带本进程令牌调用", ExitFailure},
	{RepoMissing, "仓库未初始化、已移动或路径失效", "repo init 初始化，或 repo move 迁移", ExitFailure},
	{RepoMismatch, "账本或条目属于另一个仓库", "提示「账本属于另一个仓库」，禁止 apply", ExitNeedsHuman},
	{Locked, "另一个实例持有写锁", "等它写完；确认进程已死后用 recover 清锁", ExitNeedsHuman},

	{PlanStale, "计划已消费，或与当前状态不符（外部改动）", "重新预演", ExitNeedsHuman},
	{PlanPlatformMismatch, "计划来自另一种操作系统：里面的链接类型本机无法执行", "在本机重新预演；不要重放旧计划", ExitNeedsHuman},
	{PrecheckFailed, "执行前复核失败：目标已存在或被外部改动", "重新预演并核对磁盘", ExitNeedsHuman},
	{VerifyFailed, "回读与计划不一致；能补偿的已自动回滚", "展示差异，人工确认后重试", ExitNeedsHuman},
	{RecoveryPending, "存在未完成的写事务，所有 apply 被阻断", "recover status，再选择回滚或保留", ExitNeedsHuman},
	{BatchItem, "批量预演中单项失败，具体原因见 msg", "修掉列出的冲突项后重跑", ExitFailure},

	{LinkFailed, "建链失败：权限不足、跨盘、目标被占", "列出原因与建议（换本地盘、提权）", ExitFailure},
	{LinkMissing, "账本或检查点里的链接已不存在", "恢复链接，或解除该条登记", ExitNeedsHuman},
	{LinkDrift, "链接指向与账本/检查点记录不一致", "先 verify 确认，再 unbind/bind 或恢复检查点", ExitNeedsHuman},
	{LinkOccupied, "目标位置已有别的链接", "先断开新链接", ExitNeedsHuman},
	{PathMissing, "检查点里的源目录或副本已不存在", "从备份恢复，或放弃该检查点", ExitNeedsHuman},
	{PathOccupied, "已删除的路径又出现（检查点恢复冲突）", "人工确认保留哪一个", ExitNeedsHuman},
	{FileDrift, "文件内容与检查点/账本记录不一致", "确认改动来源后再恢复", ExitNeedsHuman},
	{LedgerDrift, "账本自检查点之后发生了变化", "重新体检，放弃过期检查点", ExitNeedsHuman},
	{NotInLedger, "要操作的目标不在账本里（外部条目）", "拒绝改动；确需纳管先登记", ExitFailure},

	{NotFound, "目标不存在：skill、分组、检查点或适配器", "用对应的 list 命令确认 ID", ExitFailure},
	{Frontmatter, "SKILL.md 缺失，或 frontmatter 不合法", "补 name/description，修正块结构", ExitFailure},
	{UnsupportedOp, "该操作或该检查点不支持（无法逆操作）", "手工恢复", ExitFailure},
	{Unsupported, "对象类型不支持该操作，例如对非 git 来源执行 upstream", "换用适用的命令", ExitFailure},
	{Insufficient, "目标盘空间不足", "清理空间或换盘", ExitFailure},
	{BackupFailed, "备份失败，已中止（尚未写盘）", "检查磁盘权限与空间", ExitFailure},
	{NoBackup, "回滚需要备份，但备份不存在", "人工恢复该文件", ExitNeedsHuman},

	{UnsupportedTool, "工具未知、已被移除，或不支持链接模式", "说明原因，不提供「强行接入」", ExitFailure},
	{UnsupportedLocation, "位置无法承载 junction（UNC/网络盘）", "换本地盘", ExitNeedsHuman},
	{AdapterInvalid, "适配器定义不合法：JSON、字段或 ID 不合规", "按提示修 JSON 后重新保存", ExitFailure},
	{ToolNotDetected, "工具已定义，但技能目录探测不到", "先安装/启动该工具，或手填目录", ExitFailure},

	{GitSource, "git 源不可用：地址不对、无法访问、访问超时或空仓库", "确认地址可访问且不是空仓库；超时多为网络问题", ExitFailure},
	{GitRefNotFound, "远端没有指定的分支或标签", "先 ls-remote 确认引用名", ExitFailure},
	{GitMissing, "PATH 里没有 git 可执行文件", "安装 git 或加入 PATH", ExitFailure},
	{GitCloneFailed, "克隆失败：URL/ref 非法、网络中断，或在 2 分钟内未完成", "修地址或网络后重试；超大仓库先在本地 git clone，再用「放入仓库」导入", ExitFailure},

	{WLinkKindMismatch, "账本里的投影类型与本机不符（仓库搬到了另一套系统）", "断开后重新接入，重建本机投影；doctor 不会自动改账本", ExitOK},
	{WMetaGhost, "meta 里登记了 skill，仓库里没有对应目录", "把目录放回仓库，或删除该元数据", ExitOK},
	{WSkillNoManifest, "skill 目录里没有 SKILL.md，工具读不到它", "补 SKILL.md", ExitOK},
	{WFrontmatter, "frontmatter 不合法（缺 name/description 或块未闭合）", "修正 frontmatter", ExitOK},
	{WOrphanDir, "仓库里有目录但 meta 没有登记", "用「放入仓库」重新导入，或移出仓库", ExitOK},
	{WLedgerOrphan, "账本条目指向的 skill 已不在 meta 里", "verify 后解除该登记", ExitOK},
	{WForeignEntry, "工具目录里有不属于本仓库的条目", "不自动处理：用「刷新仓库」（intake scan）纳入，或保持外部条目", ExitOK},
	{WUntrackedLink, "链接指向本仓库却没有账本记录", "重新 bind 纳管，或保持外部链接", ExitOK},
	{WDrift, "有投影发生漂移", "运行 verify 查看明细", ExitOK},
	{WStaleLock, "锁的持有进程已死", "recover status 清理", ExitOK},
	{WLogCorrupt, "审计日志有不可读的行，恢复视图可能不完整", "检查 logs 目录", ExitOK},
	{WSyncFolder, "目标盘看起来是同步目录，junction 可能不可靠", "换非同步目录", ExitOK},
	{WDiskUnknown, "无法读取目标盘剩余空间", "手工确认空间是否足够", ExitOK},
	{WRecoveryPending, "有未完成的写事务，apply 会被阻断", "recover status", ExitOK},
	{WAdapterUnverified, "内置适配器的规则未经真实安装验证（verified.adapter=false）", "接入后确认工具真的加载了它；不要把「已链接」当成「已生效」", ExitOK},
	{WManifestIsLink, "目标工具会跳过 symlink 形式的 manifest，而该 skill 的 manifest 本身就是链接", "把 SKILL.md 换成真实文件；本版本只支持链接部署，copy 部署未实现", ExitOK},
}

var index = func() map[Code]Info {
	m := make(map[Code]Info, len(all))
	for _, i := range all {
		m[i.Code] = i
	}
	return m
}()

// All returns the registry in display order. Callers must not mutate it.
func All() []Info { return all }

// Lookup reports the registry entry for a code. Unknown codes (raised by a
// third party wrapping skillm, or by a newer version) are not registered.
func Lookup(c Code) (Info, bool) {
	i, ok := index[c]
	return i, ok
}

// Known reports whether c is registered.
func Known(c Code) bool {
	_, ok := index[c]
	return ok
}

// IsWarning reports whether c is advisory (W_) rather than a failure (E_).
func (c Code) IsWarning() bool { return len(c) > 2 && c[:2] == "W_" }

// Errorf raises a plain error carrying one registered code as its prefix. Lower
// layers (store, adapter, wop) cannot import engine, so this is how they join
// the same registry while still letting errorInfo split the code off the text.
func Errorf(c Code, format string, args ...any) error {
	return fmt.Errorf(string(c)+": "+format, args...)
}
