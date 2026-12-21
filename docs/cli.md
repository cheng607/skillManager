# 命令行参考

桌面应用里能做的事，命令行都能做——两边调的是同一个 `internal/cli`（[技术方案.md](技术方案.md) 里的进程模型）。本文档给脚本、CI 和人手操作用，包含命令、过滤语义、退出码、事件流、存储布局与崩溃恢复流程。

`bin/cli/skillm.exe` 不是发行产物，需要时自己构建：

```bash
./build.sh cli                  # → bin/cli/skillm.exe
# 或者不落 bin，直接跑源码
go run ./cmd/skillm repo info
```

所有命令都支持 `--json`。默认输出 JSON，仅 `help` 与 `version` 例外——这两个默认给人读，加 `--json` 时仍返回结构化结果。`help codes` 属于 help，同样默认给人读，`--json` 返回 `{code, desc, fix, exit}` 列表；`help commands` 同理，`--json` 返回 `{path, syn, plan}` 列表（`plan` 为真表示该命令必须带 `--plan`）。写盘命令是 `plan → apply` 两段：`plan` 只读、不落盘，`apply` 必须带 `--plan <id>`。脚本里想一步到位就加 `--yes`（生成计划后立即执行），只想看会发生什么就加 `--dry-run`（跑同样的预检、列出 WriteOp，不写盘也不落计划）。

## 命令

```bash
# 版本与仓库
skillm version                             # 版本号、提交号、构建时间；--json 可用
skillm repo init --path D:/skills           # --path 必须显式；--here 表示"就用当前目录"
skillm repo info
skillm repo move --to E:/skills              # plan
skillm repo apply --plan <id> [--delete-old] # 不带 delete-old 则保留旧仓

# skill 与分组
skillm skill list [--group G] [--state on|off] [--q S]
skillm skill show <id>
skillm skill new <name> [--desc TEXT]
#   --desc 可含换行；写入 SKILL.md 时会按 YAML 规则转义（多行用 | 块，含结构字符用引号），
#   所以描述里出现 "---" 或 "name: ..." 也不会改写 frontmatter
skillm skill add <路径|URL> [--as NAME] [--move] [--replace] [--git] [--ref REF] [--yes]
#   文件夹：默认「复制」进仓库，源目录原样保留（仓库拿到内容快照）
#   --move 则是「收编」：源目录被移进仓库，之后只有一个位置
#   源正好在某个工具的技能目录里时，同一事务会就地建回投影（并在账本登记），
#   移走之后那个工具仍然读得到；建不了投影的三种情形（源是链接、工具要求 copy、
#   frontmatter 过不了该工具的规则）写进预演摘要，不会静默消失
#   --git 配合 --ref 可指定分支或标签（浅克隆 --depth 1 --branch REF）
#   远端探测 20s、克隆 2min 为上限：超时报 E_GIT_SOURCE / E_GIT_CLONE_FAILED，
#   不会一直挂着等；git 不会弹凭据框（GIT_TERMINAL_PROMPT=0）
#   --replace 只在「--move + 源在工具目录里」时有意义：仓库已有同名 skill 时让工具目录
#   里的这份接管，旧版整份移进 backups/<检查点>/replaced-<name>（不删），并生成检查点可恢复；
#   内容相同、源不在工具目录里、或仓库里的同名是链接时一律拒绝并说明原因
#   预演阶段会 ls-remote 校验：仓库打不开或分支/标签不存在直接失败（E_GIT_SOURCE / E_GIT_REF_NOT_FOUND），
#   不会先给出一份 apply 必然失败的计划
skillm skill apply --plan <id>
skillm skill remove <id>
skillm skill set-group <id> <组名|null>
skillm skill enable <id> | skillm skill disable <id>
skillm skill upstream <id>
skillm group list|create|rename|delete|reorder

# 工具与接入
skillm tool list|detect
skillm tool scan --tool workbuddy
#   收编前的清单：工具目录里每个 skill 一项；仓库已有同名时带逐文件差异
#   （added/removed/changed + 样例），差异用适配器声明的 ignore 清单算，与内容指纹同源

# 刷新仓库（下载/解压到工具目录的 skill 补票入库；界面的「刷新」按钮就是跑这三条）
skillm intake scan
#   只读：跨所有已探测工具目录合并，一行一个 skill，标出判定与来源工具
#   new（仓库没有）/ diff（同名不同版）/ same（内容相同）/ managed（已是投影）/ blocked（链接指向别处）
#   没装、没探测到的工具不算失败；真正读不到的目录列在 unreadable 里
skillm intake plan --paths "D:/tools/x/skills/a,D:/tools/x/skills/b" [--replace] [--yes]
#   每条各生成一个 skill.add 子计划（移进仓库、仓库同名先归档、就地建回投影、各自检查点），
#   聚合成一个 kind=intake 的计划供预演；--replace 让工具目录那份接管仓库同名版（旧版进备份区）
skillm intake apply --plan <id>
#   按顺序执行子计划；中途失败时已完成的保留，同一 plan id 可重跑剩下的条目，不回滚前面
skillm tool adapter list|show <id>|test <id>|save --file <json>|remove <id>|restore <id>
skillm bind plan --skill S --tool T
skillm bind apply --plan <id>
skillm unbind plan --skill S --tool T
skillm unbind apply --plan <id>
skillm effective [--tool T]
#   生效视图：工具目录里有什么、能不能读、哪些没接入；只读，不要求仓库已初始化
skillm matrix
#   skill × 工具：一屏看完全部接入与缺口；数据来自 effective，不另扫一遍
skillm verify [--tool T]
#   工具名拼错会直接报 E_UNSUPPORTED_TOOL（exit 1），不会返回「0 条链接，一切正常」
#   只读对账，不要求仓库已初始化；空核对范围靠 repoReady/notice 说明原因（见下节）

# 批量（每项仍保留自己的预演与检查点）
skillm batch plan --skills a,b,c --tool workbuddy --op bind|unbind|remove
skillm batch apply --plan <id>

# 体检、检查点、崩溃恢复
skillm doctor
skillm checkpoint list|show|diff <id>|restore <id>
skillm checkpoint apply --plan <id>
skillm recover status
skillm recover plan <txnId>
skillm recover apply --plan <id>
skillm recover keep <txnId>

# 帮助
skillm --help | skillm <命令> --help | skillm help exits | skillm help codes
skillm help commands          # 全部命令与单行用法（--json 返回结构化列表）
```

命令表是**生成的**，不是抄的：每条的用法与说明都来自 `internal/cli/registry.go` 的登记表，`skillm help commands` 打印的就是那张表本身。加一个命令只需在登记表加一行、在 `handlers.go` 写它的函数，`--help`、组页、`help commands`、预览壳（`cmd/skillmui`）的命令白名单与 e2e 的帮助页循环会同时跟上——预览壳的白名单也从这张表来，所以「CLI 有、界面没有」这种漂移不存在；只有标了 `noUI` 的（`repo move` / `repo apply`）不对外开放，理由写在它那一行旁边。

`skill list` 的过滤在合并磁盘与 meta 之后进行，`count` 是过滤后条数、`total` 是仓库总数：

```bash
skillm skill list --group 文档 --state on --q pdf
```

退出码（`0/1/2/3` 的映射定义在 `internal/codes` 的登记表里，`skillm help exits` 也会打印）：

| 码 | 含义 | 典型错误码 |
|---|---|---|
| 0 | 成功 | — |
| 1 | 业务失败，状态未变，改输入可重试 | `E_NOT_FOUND`、`E_FRONTMATTER`、`E_UNSUPPORTED_OP`、`E_UNSUPPORTED_TOOL`、`E_GIT_SOURCE`、`E_GIT_REF_NOT_FOUND` |
| 2 | 用法错误：未知命令/flag、缺参数、非法取值 | `E_USAGE` |
| 3 | 需要人工干预：磁盘/账本/计划不一致，原样重试无用 | `E_PLAN_STALE`、`E_RECOVERY_PENDING`、`E_PRECHECK_FAILED`、`E_VERIFY_FAILED`、`*_DRIFT`、`*_OCCUPIED`、`E_LOCKED` |

上面只列典型值。完整清单（每个码的含义、处置与退出码）用 `skillm help codes` 查，它与 [技术方案.md §8](技术方案.md#8-错误码) 同源于 `internal/codes`。

## effective：工具此刻会加载什么

`effective` 只做一件事：把「工具目录里现在有什么」翻译成「它会不会被加载、为什么」。界面上的「生效视图」就是它。

每个条目只有三种状态：

| 状态 | 判定 | 含义 |
|---|---|---|
| `effective` | 链接能解析到存在的目标；或真实目录里有 `SKILL.md`，且 frontmatter 过得了适配器的规则 | 工具会加载。`managed:true` 表示内容来自仓库，`false` 表示是外部条目或未纳管的链接 |
| `broken` | 断链、缺 `SKILL.md`、frontmatter 解析失败或缺必填字段 | 目录里有它，工具读不到 |
| `foreign` | 能读，但不是仓库的投影（外部目录、指向仓库之外的链接） | 会加载，但 skillm 不管它 |

`notLoaded` 回答另一半问题：账本说已接入、工具目录里却找不到的投影（链接被外部删了），以及仓库里启用着、但从没接入这个工具的 skill。**停用的 skill 不算缺口**——没有链接正是停用的结果。

三条硬约定：

1. **只读，不要求仓库已初始化。** 与 `verify` 同一套口径：没有仓库时 `repoReady:false` 加一句 `notice`，`entries` 照样列出工具目录里的实际内容，退出码 0。
2. **只报能证明的事。** 适配器只声明「按顺序探测候选目录，取第一个存在的」，没有优先级模型，所以本视图只扫描那一个生效目录；其余存在的候选目录放在 `dirs[]` 里，带 `note` 说明「未扫描」。**不猜同名遮蔽**——按工具的私有加载顺序猜，比不说更糟。
3. **不写盘。** 没有 plan、没有 apply、不产生检查点。界面上的「接入」按钮走的是普通的 `bind plan`。

一台还没初始化仓库的机器上，工具目录里只有一个指向别处的链接，输出是这样（为省篇幅删掉了 `name`、`dirs` 等字段）：

```json
{"ok":true,"data":{"tools":[{"tool":"workbuddy","status":"detected",
  "counts":{"visible":1,"effective":0,"broken":0,"foreign":1,"notLoaded":0},
  "entries":[{"skill":"cangjie-skill","status":"foreign","kind":"link-external",
    "target":"D:/WorkBuddyData/skills/cangjie-skill","managed":false,
    "reason":"指向仓库之外的链接：会加载，但不是仓库的内容"}],
  "notLoaded":[]}],"repoReady":false,
  "notice":"仓库不可用（未初始化、已移动或配置损坏）：只列出工具目录里实际存在的内容，无法说明哪些 skill 属于仓库。"}}
```

## matrix：一屏看完全部接入

`effective` 一次回答一个工具；`matrix` 把所有工具摆在一起：**行 = skill，列 = 适配器，格 = 状态**。它不是第二次扫描——数据全部来自 `effective`，所以两个视图不会对同一个目录给出两种说法。

格子只有七种取值：

| 格 | 含义 | 能否直接动手 |
|---|---|---|
| `effective` | 工具会加载，内容来自仓库 | — |
| `broken` | 目录里有，读不到（断链、缺 `SKILL.md`、frontmatter 不合法） | 断开重接 |
| `foreign` | 会加载，但不是仓库的内容 | 不处理 |
| `missing` | 仓库里启用着，没接进这个工具 | 点「接入」走 `bind plan` |
| `disabled` | 仓库里停用了——缺席正是结果，不是待办 | — |
| `untracked` | 账本说已接入，工具目录里却没有 | 重建投影 |
| `unknown` | 该工具未探测到，这一格无从判断 | 先配置路径 |

三条设计取舍：

1. **未安装的工具照样占一列。** 删掉这列等于替用户回答「这个 skill 不在那里也没关系」；留着，`unknown` 本身就是信息。
2. **只在工具目录里存在的 skill 也占一行。** 那正是要暴露的重复：同一个名字在仓库里没有、在某个工具里有一份独立副本。
3. **停用不是缺口。** 把 `disabled` 渲染成 `missing` 会得到一张永远清不完的待办表。

每列的 `verified`（我们的扫描/链接逻辑跑通）与 `toolTested`（真实工具加载过、带日期）是两个独立的字段，界面上不许合并：只有 `toolTested` 非空才能写「已实测」，只有 `verified` 写「未实测」，两个都没有写「未验证」。矩阵最容易犯的错是拿列数当完整度——十一个列头全部「已实测」的样子很好看，但那是在替十一个工具打包票。

```json
{"ok":true,"data":{
  "tools":[{"id":"codex","name":"Codex CLI","detected":true,"verified":true,"disableMode":"config"},
           {"id":"claude-code","name":"Claude Code","detected":false,"verified":false}],
  "rows":[{"skill":"cangjie-skill","group":"技术","enabled":true,"inRepo":true,
           "cells":["missing","unknown"]}]}}
```

## verify：读的是账本，不是体检

`verify` 逐条核对**账本里已有记录**的投影：链接是否存在、是否还是 junction、指向是否正确、内容指纹是否一致。它只读、幂等、不写盘，回答「每条已登记的接入现在是什么状态」，不回答「这个仓库是否健康」——后者是 `doctor` 的事（`doctor` 还会核对 meta、分组、工具目录里的外部条目与 frontmatter）。

由此有三条硬约定：

1. **不要求仓库已初始化。** 账本在机器状态目录里，仓库搬走或配置丢失后仍然能核对。没有仓库时核对范围为空，`total:0` 属于成功（exit 0），并带 `repoReady:false` 与 `notice` 说明原因；**不会报 `E_REPO_MISSING`**——「还没初始化」不是「坏仓库」，那是 `doctor` 才该拦的情况。
2. **退出码只表示核对有没有做完。** 0 = 完成（有没有漂移都是 0），1 = 无法完成（账本读不出、工具名未知），2 = 用法错误。漂移由 `bad` 与 `entries[].status`（`missing` / `replaced` / `retargeted` / `unreadable` / `contentChanged`）表达。脚本要卡「零漂移」请判断 `bad == 0`，不要看退出码。
3. **`--tool` 拼错直接失败。** 未知工具报 `E_UNSUPPORTED_TOOL`（exit 1），不会返回「0 条链接，一切正常」。

```json
{"ok":true,"data":{"entries":[],"total":0,"ok":0,"bad":0,"repoReady":false,
 "notice":"无法定位仓库（未初始化、已移动或配置损坏）：账本为空，本次没有可核对的记录。这不代表仓库健康，健康检查请用 skillm doctor。"}}
```

注意结果对象里的 `ok` 是**健康条数**，信封上的 `ok` 是**命令是否成功**——两个 `ok` 不同义，脚本判断请用 `data.bad`。

事件流示例（stderr 上逐行 NDJSON，stdout 始终只有一条结果 JSON）：

```
{"event":"progress","taskId":"…","step":1,"total":2,"phase":"done","op":"link.create","msg":"…"}
{"event":"result","taskId":"…","ok":true}
```

## 存储布局

- 仓库内 `D:/skills/.skillm/`：`repo.json`、`meta.json`（分组/标签/来源/commit）、`.gitignore` —— 可入 git。
- 机器级 `%LOCALAPPDATA%/skillm/`：`config.json`（仓库路径）、`ledger.json`（链接账本）、`plans/`（含 `plans/consumed/` 回执）、`checkpoints/`、`backups/`、`logs/`、`adapters/`（自定义适配器）、`lock` —— 不入 git。

指纹分两层：`contentHash` 排除 WorkBuddy 写入的 `BUILD_INFO.json`、`.DS_Store`、`Thumbs.db`、`.git`；raw hash 含全部。

## 写入协议与恢复

`plan` → 全局锁 → precheck 复核 → 备份 → 逐 op 执行（每步写审计日志与 progress 事件）→ 回读哈希/链接目标 → 写账本与检查点。任一步失败逆序补偿并写失败标记。

审计日志（`logs/<日期>.log`）不是可选装饰：恢复就是把它读回来重建未完成事务。因此它的失败按阶段区分——**写之前**的 `txn.start` 写不进去，命令直接以 `E_STATE` 中止，绝不开始动文件；**写之后**的审计行写不进去，命令仍报成功，只往 stderr 事件流里补一条提示，因为改动已经生效，报失败才是撒谎。

任何命令 panic 都会被命令层兜住：stdout 仍是那一条 `{"ok":false,"error":{"code":"E_INTERNAL",...}}`，退出码 1，栈打到 stderr。桌面壳因此不会因为一次操作崩掉窗口。

进程被杀会留下 `txn.start` 而无终止事件：`doctor` 在 warnings 里报 `W_RECOVERY_PENDING`，此后所有 `apply` 以 `E_RECOVERY_PENDING` 失败（退出码 3），必须显式选择：

- `recover plan <txnId>` → `recover apply --plan <id>`：回滚已完成的步骤；
- `recover keep <txnId>`：保留现状并清掉失效锁。

引擎**不自动决定**。检查点 `restore` 同时比对账本哈希与磁盘实际状态，迁移检查点拒绝直接恢复并引导反向迁移。

## 投影被外部删掉之后

账本里的一条记录，磁盘上的链接可能已经不是当初那条（资源管理器里删了、清理脚本扫了、有人手动把仓库搬了位置）。按 `verify` 报的状态分三种处置：

| 磁盘状态 | `verify` 报 | `bind` | `unbind` / `skill disable` |
|---|---|---|---|
| 链接不见了 | `missing` | **重建**：计划是单条 `link.create`，摘要写明「投影曾被外部删除」 | **销账**：生成零 op 的计划，只清账本，不碰磁盘 |
| 还是链接，但指向别处 | `retargeted` | **重建**：先移除再创建，摘要写明「链接曾指向别处」 | **断开**：移除这条链接（不碰目标内容） |
| 已经是实体目录或文件 | `replaced` | 拒绝：`occupied by a foreign entry` | 拒绝：那是别的内容，skillm 不删 |

前两种是可自愈的：`bind` 会把链接补回/改对，`unbind` 会把账本销干净，`repo move` 也不会因为一条链接缺失而整体失败（缺的那条只补建、不预删）。第三种一律拒绝——删别人的目录不是本工具该做的决定，提示里会说明先把它移走。

```bash
skillm verify                                        # 先看是 missing、retargeted 还是 replaced
skillm bind plan --skill a --tool workbuddy --yes    # missing / retargeted → 重建
skillm unbind plan --skill a --tool workbuddy --yes  # missing → 销账，retargeted → 断开
```
