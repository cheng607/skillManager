<p align="center"><img src="web/logo.svg" alt="skillm" width="96" height="96"></p>

# skillm — 一份内容，多个工具共用

Windows 上的 Skill 单一真相源。把 skill 放进一个仓库，工具目录用目录 junction 指向它：**内容只存一份**，改一次所有工具都读到；每次写盘都有预演、回读校验和检查点。

核心前提已在本机实测：WorkBuddy 会扫描子项 junction，能从链接路径加载并调用 skill。

## 三个可执行文件

| 文件 | 作用 | 说明 |
|---|---|---|
| `bin/skillm.exe` | core，唯一的业务引擎 | 所有 CLI/GUI 能力都在这里；stdout 单条 JSON，stderr NDJSON 事件 |
| `bin/skillmui.exe` | 本地 Web 壳 | 只绑 `127.0.0.1:17321`，spawn core 并转发 JSON，不直接碰文件 |
| `bin/skillm-desktop.exe` | Wails 桌面壳 | 内嵌同一份 `web/`，绑定 `Exec` / `Subscribe`，同样是 core 的薄壳 |

构建：

```bash
./build.sh                 # 一次构建三个
go test ./...              # 单元测试（指纹 / plan / 补偿 / 冲突判定）
```

桌面壳需要 CGO 与 WebView2 Runtime；本地 Web 壳只需浏览器。

> **桌面壳必须带构建标签**：`CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s" -o bin/skillm-desktop.exe .`
> 漏掉 `-tags desktop,production` 时，Wails 会链接一段桩代码——双击只弹「Wails applications will not build without the correct build tags」对话框，点确定还会跳转文档站，窗口永远不出现。`build.sh` 已带该标签。环境变量：`SKILLM_CORE`（core 路径）、`SKILLM_WEB`（前端目录）、`SKILLM_UI_ADDR`（Web 壳地址）、`SKILLM_DESKTOP_SELFTEST=1`（无窗口跑通 Exec 桥接）。

运行：

```bash
./bin/skillmui.exe          # 打开 http://127.0.0.1:17321/
# 或在自己的桌面上双击 bin\skillm-desktop.exe
```

## 首次使用（新机器）

`bin/` 不入库，克隆下来是空的，先构建（**只需 Go 1.26+，整棵依赖树没有 cgo，不需要 mingw/gcc**）：

```bash
./build.sh                 # 三个二进制都产出在 bin/
```

然后初始化仓库。这一步也可以不做——直接打开界面，首页会给出「先建一个仓库」的引导，点「选择目录并初始化」填个路径就行；命令行等价操作是：

```bash
./bin/skillm.exe repo init --path D:/skills   # 目录不存在会自动创建；不给 --path 会拒绝，避免误初始化当前目录
```

顺序建议：**建仓库 → 接入工具 → 放入 skill**。

- 配置落在 `%LOCALAPPDATA%/skillm/config.json`，**不跟着仓库走**，换机器等于从零开始。
- 工具从 `internal/adapter/data/*.json` 里找它的 skill 目录。`workbuddy.json` 的几个候选路径不匹配时，工具会显示「未找到目录」，这时把自己的目录写进 `%LOCALAPPDATA%/skillm/adapters/<id>.json`（`tool discover` 能扫出机器上大多数位置）。
- 三个 exe 不能单独拷走：桌面壳要 `web/`（已内嵌，但不含 core），Web 壳要旁边的 `skillm.exe` 和 `../web`。整个仓库目录一起拷。
- 桌面壳需要 WebView2 Runtime（Win11 自带）；Web 壳只要浏览器，默认 `127.0.0.1:17321`，被占用时用 `SKILLM_UI_ADDR` 换端口。

## 目录结构

```text
skillManager/
├── main.go  icon_*.go  startup_*.go  exec_test.go   桌面壳入口（Wails 要求 main 包在根）
├── rsrc_windows_amd64.syso                          图标 + 版本资源，由 build/make-icons.sh 生成
├── wails.json                                       Wails 工程配置
├── build.sh                                         一次构建三个二进制
├── bin/                                             [产物] 三个 exe，不入库
├── build/                                           打包资产：appicon.*、make-icons.sh
├── cmd/
│   ├── skillm/                                      core CLI
│   └── skillmui/                                    本地 Web 壳
├── internal/
│   ├── engine/                                      业务引擎：plan/apply、批量、回滚、doctor、检查点
│   ├── store/                                       仓库读写、锁、账本
│   ├── adapter/                                     工具适配层，data/workbuddy.json 声明式配置
│   ├── model/ frontmatter/ hash/ util/ wop/         数据模型、YAML 解析、指纹、路径与进程工具
├── web/                                             前端（无构建步骤，原生 JS + CSS）
│   └── app.js  style.css  index.html  logo*.svg  favicon.png
├── tools/
│   ├── icon/                                        图标工具：mkico 拼 ico、icoprobe 验 exe 资源、winicon 读窗口图标
│   ├── e2e/                                         端到端校验脚本（隔离 LOCALAPPDATA，不动真实仓库）
│   └── mock/                                        离线渲染用假服务（canned JSON）+ CDP 截图脚本
└── docs/                                            文档，见 docs/README.md
    ├── 需求分析报告.md  技术方案.md  交互设计.md
    ├── brand/                                       品牌标推导链与交付件（gen.py 为唯一几何源）
    └── prototype/                                   交互原型 + 逐轮验证截图
```

`internal/` 里的包只允许向下依赖（`engine` → `store`/`adapter`/`model`），`cmd/` 与桌面壳都只是它的薄壳，不含业务判断。

## 命令速查

所有命令支持 `--json`（默认即 JSON）与 `--help`；写盘命令是 `plan → apply` 两段，`plan` 只读、不落盘，`apply` 必须带 `--plan <id>`。脚本里想一步到位就加 `--yes`（生成计划后立即执行），只想看会发生什么就加 `--dry-run`（跑同样的预检、列出 WriteOp，不写盘也不落计划）。

```bash
# 仓库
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
skillm --help | skillm <命令> --help | skillm help exits
```

`skill list` 的过滤在合并磁盘与 meta 之后进行，`count` 是过滤后条数、`total` 是仓库总数：

```bash
skillm skill list --group 文档 --state on --q pdf
```

退出码（`0/1/2/3` 的映射定义在 `internal/engine/exitcode.go`，`skillm help exits` 也会打印）：

| 码 | 含义 | 典型错误码 |
|---|---|---|
| 0 | 成功 | — |
| 1 | 业务失败，状态未变，改输入可重试 | `E_NOT_FOUND`、`E_FRONTMATTER`、`E_UNSUPPORTED_OP`、`E_UNSUPPORTED_TOOL`、`E_GIT_SOURCE`、`E_GIT_REF_NOT_FOUND` |
| 2 | 用法错误：未知命令/flag、缺参数、非法取值 | `E_USAGE` |
| 3 | 需要人工干预：磁盘/账本/计划不一致，原样重试无用 | `E_PLAN_STALE`、`E_RECOVERY_PENDING`、`E_PRECHECK_FAILED`、`E_VERIFY_FAILED`、`*_DRIFT`、`*_OCCUPIED`、`E_LOCKED` |

事件流示例：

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

进程被杀会留下 `txn.start` 而无终止事件：`doctor` 报 `E_RECOVERY_PENDING`，此后所有 `apply` 被阻断（退出码 3），必须显式选择：

- `recover plan <txnId>` → `recover apply --plan <id>`：回滚已完成的步骤；
- `recover keep <txnId>`：保留现状并清掉失效锁。

引擎**不自动决定**。检查点 `restore` 同时比对账本哈希与磁盘实际状态，迁移检查点拒绝直接恢复并引导反向迁移。

## 品牌与图标

标志讲的是这个产品唯一的主张「一条内容、多个工具共用」：左边一根白色源柱，右边三条色阶渐深的臂接向工具——越浅越靠近源，越深越靠近工具。深蓝底是为了和「蓝底白字母」的常见做法（小米 / 米哈游那类）刻意拉开距离。

| 文件 | 用途 |
|---|---|
| `web/logo.svg` | 矢量源，唯一真相源；README 与对外展示都用它 |
| `web/favicon.png` | 128 px 位图 favicon。本机 Go/Python 静态服务把 `.svg` 报成 `image/svg`，浏览器会拒收，所以 favicon 走 PNG |
| `build/appicon.png` | 1024×1024 RGBA，Wails 约定的应用图标 |
| `rsrc_windows_amd64.syso` | 由 appicon 生成的 Windows 资源（图标 + 版本信息），放在包根目录，`go build` 自动链进 exe |

顶栏直接内联 SVG（避开 MIME 与额外请求）。两张 PNG 都是 `logo.svg` 的无头 Chrome 渲染结果，用 `--default-background-color=00000000` 保留圆角外的透明；`syso` 由 `go run github.com/tc-hib/go-winres@latest simply --out rsrc --arch amd64 --manifest none --icon build/appicon.png ...` 生成，换 logo 后重跑这两步即可。

## 已知边界

- 只适配 WorkBuddy；adapter 是 `internal/adapter/data/workbuddy.json`，加工具=加 JSON，不改代码。
- 链接模式是唯一部署方式；不跟随链接的工具按“不支持接入”处理，不做 copy 例外。
- 上游能力目前是**比较**（`skill upstream`），不自动拉取；常驻 watcher、托盘、编辑器不在范围内。
- 演示数据：`doc-writer` 等 11 个测试 skill、`git-probe`（源 `D:/skillm-git-source`）可用 `skill remove` 移出。

## 验收状态

- WorkBuddy 实时技能列表出现 junction skill、能调用；断开消失、恢复回来。
- 批量接入/断开、跨盘 `repo move` 与回迁、跨盘 `skill remove` 与恢复均实测通过。
- `go test ./...` 全绿；无头 Chrome / CDP 验证四屏、批量选择、深色模式、差异弹层与进度展示。
- 自动化会话无法让任何 GUI 长期驻留（工具在命令结束时回收子进程），桌面壳的窗口显示需在真实桌面双击 exe 确认；Exec 桥接与前端渲染已分别用无头自测证明。
