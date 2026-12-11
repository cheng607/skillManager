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
skillm skill add <路径|URL> [--as NAME] [--move] [--git] [--ref REF] [--yes]
#   文件夹：默认「复制」进仓库，源目录原样保留（仓库拿到内容快照）
#   --move 则是「收编」：源目录被移进仓库，之后只有一个位置
#   --git 配合 --ref 可指定分支或标签（浅克隆 --depth 1 --branch REF）
#   远端探测 20s、克隆 2min 为上限：超时报 E_GIT_SOURCE / E_GIT_CLONE_FAILED，
#   不会一直挂着等；git 不会弹凭据框（GIT_TERMINAL_PROMPT=0）
#   预演阶段会 ls-remote 校验：仓库打不开或分支/标签不存在直接失败（E_GIT_SOURCE / E_GIT_REF_NOT_FOUND），
#   不会先给出一份 apply 必然失败的计划
skillm skill apply --plan <id>
skillm skill remove <id>
skillm skill set-group <id> <组名|null>
skillm skill enable <id> | skillm skill disable <id>
skillm skill upstream <id>
skillm group list|create|rename|delete|reorder

# 工具与接入
skillm tool list|detect|scan --tool workbuddy
skillm tool adapter list|show <id>|test <id>|save --file <json>|remove <id>|restore <id>
skillm bind plan --skill S --tool T
skillm bind apply --plan <id>
skillm unbind plan --skill S --tool T
skillm unbind apply --plan <id>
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

命令表是**生成的**，不是抄的：每条的用法与说明都来自 `internal/cli/registry.go` 的登记表，`skillm help commands` 打印的就是那张表本身。加一个命令只需在登记表加一行、在 `handlers.go` 写它的函数，`--help`、组页、`help commands` 与 e2e 的帮助页循环会同时跟上。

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
- 机器级 `%LOCALAPPDATA%/skillm/`：`config.json`（仓库路径）、`ledger.json`（链接账本）、`plans/`、`checkpoints/`、`backups/`、`logs/`、`lock` —— 不入 git。

指纹分两层：`contentHash` 排除 WorkBuddy 写入的 `BUILD_INFO.json`、`.DS_Store`、`Thumbs.db`、`.git`；raw hash 含全部。

## 写入协议与恢复

`plan` → 全局锁 → precheck 复核 → 备份 → 逐 op 执行（每步写审计日志与 progress 事件）→ 回读哈希/链接目标 → 写账本与检查点。任一步失败逆序补偿并写失败标记。

进程被杀会留下 `txn.start` 而无终止事件：`doctor` 在 warnings 里报 `W_RECOVERY_PENDING`，此后所有 `apply` 以 `E_RECOVERY_PENDING` 失败（退出码 3），必须显式选择：

- `recover plan <txnId>` → `recover apply --plan <id>`：回滚已完成的步骤；
- `recover keep <txnId>`：保留现状并清掉失效锁。

引擎**不自动决定**。检查点 `restore` 同时比对账本哈希与磁盘实际状态，迁移检查点拒绝直接恢复并引导反向迁移。
