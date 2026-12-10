<p align="center"><img src="web/logo.svg" alt="skillm" width="96" height="96"></p>

# skillm — 一份内容，多个工具共用

Windows 上的 Skill 单一真相源。把 skill 放进一个仓库，工具目录用目录 junction 指向它：**内容只存一份**，改一次所有工具都读到；每次写盘都有预演、回读校验和检查点。

核心前提已在本机实测：WorkBuddy 会扫描子项 junction，能从链接路径加载并调用 skill。

## 产物：一个 exe，双击即用

| 文件 | 是什么 | 给谁 |
|---|---|---|
| `bin/SkillM.exe` | **桌面应用**。引擎 `internal/cli` 链在同一个进程里，不派生第二个二进制；`web/` 也内嵌在这个 exe 里 | 使用者，双击就开 |
| `bin/cli/skillm.exe` | 终端 CLI，和桌面应用共用同一份 `internal/cli` | 脚本 / CI / e2e |
| `bin/dev/skillmui.exe` | 本地 Web 预览壳，只绑 `127.0.0.1:17321` | 开发时在浏览器里看 `web/` |

装到系统里当普通桌面应用用（复制 + 桌面/开始菜单快捷方式）：

```powershell
powershell -ExecutionPolicy Bypass -File tools\win\install.ps1     # 或双击 tools\win\install.cmd
powershell -ExecutionPolicy Bypass -File tools\win\install.ps1 -Uninstall
```

装到 `%LOCALAPPDATA%\Programs\SkillM\SkillM.exe`，快捷方式指向那份副本——仓库目录可以随便挪、随便删，都不影响已安装的应用。

构建：

```bash
./build.sh                 # 三个产物：应用 + CLI + 开发预览壳
go test ./...              # 单元测试（指纹 / plan / 补偿 / 冲突判定）
```

桌面应用需要 CGO 与 WebView2 Runtime（Win11 自带）；两个开发产物都不需要 WebView2。

> **为什么不再并列三个 exe**：GUI 原先 `exec` `skillm.exe` 执行每个动作，于是“装好”意味着两份二进制必须待在一起、版本还得一致，少一个就只剩一句 `skillm.exe not found`。现在 `internal/cli.Run(argv, Options)` 是唯一实现，CLI 和 GUI 都只是它的壳——**单文件，不存在 core 找不到或版本错位**。
>
> **桌面壳必须带构建标签**：`CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o bin/SkillM.exe .`
> 漏掉 `-tags desktop,production` 时，Wails 会链接一段桩代码——双击只弹「Wails applications will not build without the correct build tags」对话框，点确定还会跳转文档站，窗口永远不出现。`build.sh` 已带该标签。环境变量：`SKILLM_WEB`（Web 壳的前端目录）、`SKILLM_UI_ADDR`（Web 壳地址）、`SKILLM_CORE`（Web 壳找 core 用）、`SKILLM_DESKTOP_SELFTEST=1`（无窗口跑通 Exec 桥接）。

运行：

```bash
./bin/SkillM.exe            # 桌面应用，双击也行
./bin/dev/skillmui.exe      # 开发预览：http://127.0.0.1:17321/
```

## 首次使用（新机器）

`bin/` 不入库，克隆下来是空的，先构建（**只需 Go 1.26+，整棵依赖树没有 cgo，不需要 mingw/gcc**）：

```bash
./build.sh                 # 产物在 bin/ 下，见上一节
```

然后初始化仓库。这一步也可以不做——直接打开界面，首页会给出「先建一个仓库」的引导，点「选择目录并初始化」填个路径就行；命令行等价操作是：

```bash
./bin/cli/skillm.exe repo init --path D:/skills   # 目录不存在会自动创建；不给 --path 会拒绝，避免误初始化当前目录
```

顺序建议：**建仓库 → 接入工具 → 放入 skill**。

- 配置落在 `%LOCALAPPDATA%/skillm/config.json`，**不跟着仓库走**，换机器等于从零开始。
- 工具从 `internal/adapter/data/*.json` 里找它的 skill 目录。`workbuddy.json` 的几个候选路径不匹配时，工具会显示「未找到目录」，这时把自己的目录写进 `%LOCALAPPDATA%/skillm/adapters/<id>.json`（`tool discover` 能扫出机器上大多数位置）。
- `SkillM.exe` 是自包含的：拷到任何一个目录、发给别人都能直接双击跑（配置与仓库路径还是各机器自己的）。
- 桌面应用需要 WebView2 Runtime（Win11 自带）；开发用的 Web 壳只要浏览器，默认 `127.0.0.1:17321`，被占用时用 `SKILLM_UI_ADDR` 换端口。

## 目录结构

```text
skillManager/
├── main.go  icon_*.go  startup_*.go  exec_test.go   桌面应用入口（Wails 要求 main 包在根）
├── rsrc_windows_amd64.syso                          图标 + 版本资源，由 build/make-icons.sh 生成
├── wails.json                                       Wails 工程配置
├── build.sh                                         构建：应用 + CLI + 开发预览壳
├── bin/                                             [产物] SkillM.exe；cli/ 与 dev/ 子目录，不入库
├── build/                                           打包资产：appicon.*、make-icons.sh
├── cmd/
│   ├── skillm/                                      CLI 薄壳（只做 argv → Run → 退出码）
│   └── skillmui/                                    本地 Web 预览壳（开发用，spawn CLI）
├── internal/
│   ├── cli/                                         所有命令的唯一实现：Run(argv, Options)
│   ├── engine/                                      业务引擎：plan/apply、批量、回滚、doctor、检查点
│   ├── store/                                       仓库读写、锁、账本
│   ├── adapter/                                     工具适配层，data/workbuddy.json 声明式配置
│   ├── model/ frontmatter/ hash/ util/ wop/         数据模型、YAML 解析、指纹、路径与进程工具
├── web/                                             前端（无构建步骤，原生 JS + CSS）
│   └── app.js  style.css  index.html  logo*.svg  favicon.png
├── tools/
│   ├── icon/                                        图标工具：mkico 拼 ico、icoprobe 验 exe 资源、winicon 读窗口图标
│   ├── e2e/                                         端到端校验脚本（隔离 LOCALAPPDATA，不动真实仓库）
│   ├── win/                                         安装脚本：装到 %LOCALAPPDATA%、建桌面/开始菜单快捷方式
│   └── mock/                                        离线渲染用假服务（canned JSON）+ CDP 截图脚本
└── docs/                                            文档，见 docs/README.md
    ├── 需求分析报告.md  技术方案.md  交互设计.md
    ├── brand/                                       品牌标推导链与交付件（gen.py 为唯一几何源）
    └── prototype/                                   交互原型 + 逐轮验证截图
```

`internal/` 里的包只允许向下依赖（`cli` → `engine` → `store`/`adapter`/`model`），`cmd/`、桌面应用与 Web 壳都不含业务判断。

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
