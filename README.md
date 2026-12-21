<p align="center"><img src="web/logo.svg" alt="SkillM" width="96" height="96"></p>

<h1 align="center">SkillM</h1>

<p align="center">Windows 与 macOS 上的 skill 仓库管理器：一份内容，多个 Agent 共用。</p>

## 目录

- [简介](#简介)
- [核心概念](#核心概念)
- [功能特性](#功能特性)
- [环境要求](#环境要求)
- [安装](#安装)
- [快速开始](#快速开始)
- [数据与配置](#数据与配置)
- [常见问题](#常见问题)
- [命令行](#命令行)
- [从源码构建](#从源码构建)
- [项目结构](#项目结构)
- [已知限制](#已知限制)
- [验收状态](#验收状态)
- [相关文档](#相关文档)
- [许可证](#许可证)

## 简介

同一份 skill 往往要在多个工具里各存一份。副本一多，改动就会漏：改了一处，另外几处还是旧版本，时间越久越难对齐。

SkillM 把这些副本收敛成一个仓库。工具的 skill 目录里只放指向仓库的目录链接，内容永远只有一份；每次写入都先预演、再执行，最后回读校验，写坏了还能退回检查点。

工具是数据，不是代码：内置十一份适配器（WorkBuddy、Codex CLI、Claude Code、Pi、Cursor、Trae、CodeBuddy、OpenCode、Gemini CLI、Cline、Copilot），新增工具只是放一份 JSON。每个适配器都要交代自己读哪些目录、读多深、谁压谁、怎么停用、有没有实测过——这些不是文档里的一句话，而是 `skillm effective` 与 `skillm matrix` 的依据。

链接是否被跟随，按工具分别实测：WorkBuddy 会扫描子项 junction 并从链接路径加载；OpenCode 在 macOS 上会跟随目录 symlink，真实会话里通过 `skill` 工具加载并调用了投影。其余工具的声明来自各自的规则与实测记录，适配器里用 `verified` 标明「扫描已验证」与「加载已验证」是两件事，界面不会把前者说成后者。

## 核心概念

| 术语 | 含义 |
|---|---|
| **仓库** | 存放 skill 的目录，也是唯一的内容副本；元数据放在 `.skillm/` 子目录 |
| **skill** | 一个含 `SKILL.md` 的文件夹，可分组、可启用与停用 |
| **工具** | 读取 skill 的外部程序（WorkBuddy / Codex / Claude Code / Pi / 自定义），其定义为一份 JSON |
| **接入** | 在工具的 skill 目录里为某个 skill 创建链接的动作：Windows 上是 NTFS junction，macOS 上是目录 symlink |
| **检查点** | 每次 apply 成功后落盘的一条记录：做了哪些操作、做完后的状态哈希、被覆盖的原件在哪；可据此回到那一刻 |

## 功能特性

- **单一副本**：skill 只存一份，工具目录里是链接，改一次即全部生效。
- **看得见生效**：`skillm effective`（界面「生效视图」）逐个工具回答「它此刻会加载什么」——断链、缺 `SKILL.md`、外部条目、未接入分开展示，原因写在旁边。
- **一屏看全**：`skillm matrix`（界面「矩阵」）把 skill 作行、工具作列，一屏看清哪个 skill 接进了哪些工具、哪一格是空的。未安装的工具仍占一列——「它没在那里」本身就是答案。
- **写前预演**：写操作分为 `plan` 与 `apply` 两段，`plan` 只读，能先看清将改动哪些文件。
- **回读校验**：执行后逐项比对哈希与链接目标，不一致即判失败。
- **可恢复**：进程被强制中断也不会留下半成品，`doctor` 会拦住后续写入，由人决定回滚或保留。
- **声明式适配**：新增工具只需一份 JSON，无需改动代码。
- **单文件交付**：引擎与前端均链入单个二进制（Windows 的 `SkillM.exe`、macOS 的 `SkillM.app/Contents/MacOS/SkillM`），不依赖第二个二进制。

## 环境要求

| 项目 | Windows | macOS |
|---|---|---|
| 操作系统 | Windows 10 / 11，x64 | macOS 11+；Apple Silicon 与 Intel 均有对应包 |
| 运行时 | WebView2 Runtime（Windows 11 自带，Windows 10 可能需安装） | 系统自带 WebKit，无需额外运行时 |
| 链接机制 | 本地 NTFS 分区上的目录 junction | 目录 symlink；仓库建议放本地磁盘、避开 `~/Desktop`、`~/Documents`、`~/Downloads` 以免 TCC 授权弹窗 |
| 仓库位置 | 不能放在网络盘或部分移动盘上 | 同上，放本地磁盘 |

两个平台都不支持项目级目录与 `copy` 部署（见[已知限制](#已知限制)）。从源码构建另需 Go 1.26 或更高版本，Windows 还需 WebView2 SDK、macOS 还需 Xcode 命令行工具，见[从源码构建](#从源码构建)。

## 安装

已发布的版本在 [Releases](https://github.com/cheng607/skillManager/releases) 页下载，按平台选对应文件；也可以从源码构建。下面先列 Windows 的几种装法，[macOS](#macos) 见后。

### winget

```powershell
winget install SkillM.SkillM
```

按当前用户安装到 `%LOCALAPPDATA%\Programs\SkillM`，之后升级、卸载都交给 winget：

```powershell
winget upgrade SkillM.SkillM
winget uninstall SkillM.SkillM
```

新版本上架时索引有延迟。若此刻提示「找不到与输入相符的包」，说明这份清单还没同步到你的包源，先走下面的脚本安装。

### 一行命令安装（不触发 SmartScreen）

浏览器下载会给 exe 写上「来自 Internet」标记（`Zone.Identifier`），SmartScreen 看到这个标记、又查不到该文件的信誉记录，就会拦一次。用 PowerShell 直接下载不会写这个标记——拦人的是「文件从哪来」，不是「文件是谁做的」：

```powershell
irm https://raw.githubusercontent.com/cheng607/skillManager/main/tools/win/install.ps1 | iex
```

`raw.githubusercontent.com` 打不开时换 CDN，内容相同：

```powershell
irm https://cdn.jsdelivr.net/gh/cheng607/skillManager@main/tools/win/install.ps1 | iex
```

脚本从 Release 取安装包，与 `SHA256SUMS.txt` 逐字节比对后才安装，默认装到 `%LOCALAPPDATA%\Programs\SkillM`。要给参数（指定版本、安装目录、只下载不安装）就先把脚本存下来再运行：

```powershell
.\install.ps1 -Version 0.3.0 -Dir 'D:\Apps\SkillM'
.\install.ps1 -NoInstall        # 只下载并校验 SHA-256，不安装
```

脚本本身也没有签名，它的信任来源是校验和：下到的东西必须与发布页 `SHA256SUMS.txt` 里的值一致，不一致就删除、不安装。想自己复核可以 `Get-FileHash .\SkillM-Setup-*.exe -Algorithm SHA256` 再对照发布页。

| 产物 | 用途 |
|---|---|
| `bin/SkillM-Setup-<版本>.exe` | 安装包，双击进入向导，装好自动登记到「设置 → 应用」 |
| `bin/SkillM.exe` | 程序本体，免安装，放哪都能跑 |

### 安装包

双击 `SkillM-Setup-<版本>.exe`（版本号见仓库根的 `VERSION` 文件），向导按标准流程走：

1. **欢迎页**，说明安装范围。
2. **安装目录**，默认 `%LOCALAPPDATA%\Programs\SkillM`，可改成任意有写权限的位置（例如 `D:\Apps\SkillM`）。
3. **组件选择**，可取消「桌面快捷方式」与「开始菜单快捷方式」。
4. **安装**，写入程序、注册卸载信息。
5. **完成**，可勾选立即启动。

按当前用户安装，不请求管理员权限，也不会弹出 UAC。装完后「设置 → 应用」里能看到 SkillM，卸载入口就在那里。

脚本或批量部署可以静默安装：

```powershell
SkillM-Setup-<版本>.exe /S /D=D:\Apps\SkillM
```

`/S` 表示静默，`/D` 指定目录，必须放在最后且不加引号。

### 免安装运行

直接双击 `SkillM.exe`。不需要安装程序，也不需要额外运行库，程序与用户数据互不耦合。

### 卸载

在「设置 → 应用」中找到 SkillM 卸载，或运行安装目录下的 `uninstall.exe`；用 winget 装的可以 `winget uninstall SkillM.SkillM`，走的是同一个卸载程序。

只删除程序目录与快捷方式，仓库内容与 `%LOCALAPPDATA%\skillm` 下的配置均保留。

### macOS

在 [Releases](https://github.com/cheng607/skillManager/releases) 下载与芯片匹配的 dmg（`SkillM-<版本>-macos-arm64.dmg` 或 `...-amd64.dmg`）：

1. 双击挂载，把 `SkillM.app` 拖进「应用程序」。
2. 从启动台打开。若提示「无法验证开发者」（未签名、未公证），在「应用程序」里**右键 → 打开**，弹窗里再点「打开」；或在终端执行 `xattr -d com.apple.quarantine /Applications/SkillM.app` 去掉下载隔离标记。
3. 卸载就是把「应用程序」里的 `SkillM.app` 拖到废纸篓；仓库与 `~/Library/Application Support/skillm` 下的配置保留，需要单独删除。

程序未做签名与公证，校验和仍能证明文件未被篡改：

```bash
shasum -a 256 SkillM-<版本>-macos-arm64.dmg
# 或一次性校验全部：sha256sum -c SHA256SUMS.txt
```

两个平台的产物装在同一份 Release 里，共用一个 `SHA256SUMS.txt`。macOS 仓库建议放在 `~/Skills` 这类不受 TCC 保护的位置；放桌面/文稿/下载时首次访问会弹授权框，属正常现象。

## 快速开始

首次启动时还没有仓库，界面中央会显示引导卡。建议按“建仓库 → 接入工具 → 放入 skill”的顺序操作。

**第一步，初始化仓库。** 点「选择目录并初始化」，指定一个空目录（Windows 例如 `D:\skills`，macOS 例如 `~/Skills`）；目录不存在会自动创建。

**第二步，接入工具。** 点侧栏「工具」下的任意一行（或「其余 N 个工具」），也可以点库页右上角的「接入工具」。内置工具会直接列出；本机还有其他工具时点「+ 添加工具」，程序会扫描常见位置并列出结果。在工具卡片里选好 skill，点「接入选中的 skill」即可建立链接。

若卡片显示「未找到目录」，下方会列出探测过的路径，点「配置路径」填写真实目录。

**第三步，放入 skill。** 点右上角「放入仓库」：可从文件夹导入（默认复制进仓库，源目录保持不变；也可勾选“收编”把源目录移入仓库），或填写 Git 地址与分支或标签做浅克隆。两种方式都先预演、后应用。收编的源若正好在某个工具的技能目录里，同一事务会就地建回投影——移走目录后那个工具仍然读得到它；做不了投影的三种情形（源是链接、工具要求 copy、frontmatter 过不了该工具的规则）会写在预演摘要里，不会悄悄让它从工具里消失。

**从工具目录下载来的 skill，用顶栏「刷新」补票。** 下载器把 skill 写进工具目录，仓库并不知道它们——顶栏仓库名右边那个刷新按钮就是干这个的：点一下只读排查所有已探测工具目录，有未入库的会在按钮上带一个数字。清单一行一个 skill（同一份装进多个工具时合并成一行、列全来源），并标出判定：**未入库**（仓库没有）、**同名不同版**（会列出新增 / 删除 / 改动与样例文件）、**内容相同**、**已纳管**、**不可纳入**（链接指向别处）。勾选后点「纳入选中」，先出预演（每条要移动哪个目录、往哪建链接、有没有旧版要进备份区），确认才写盘；每份各自留备份与检查点，中途失败停在原地、可以拿剩下的重跑。同名不合并：纳入就是让工具目录那份接管，旧版整份移进备份区，随时能回到替换前。刷新本身不动任何文件，也不在后台偷偷纳管。

## 数据与配置

本机状态根目录（下表记作 `<状态目录>`）：Windows 是 `%LOCALAPPDATA%\skillm`，macOS 是 `~/Library/Application Support/skillm`。

| 内容 | 位置 | 说明 |
|---|---|---|
| skill 本体 | 初始化时选定的仓库目录，元数据在 `.skillm/` | 唯一的真相源，可纳入版本管理 |
| 本机配置 | `<状态目录>/config.json` | 仅记录仓库路径；不随仓库迁移，换机器需重新配置 |
| 运行记录 | `<状态目录>/` 下的 `ledger.json`、`plans/`（含 `plans/consumed/`）、`checkpoints/`、`backups/`、`logs/` | 链接账本、待应用与已应用的计划、恢复点、备份、事务日志 |
| 自定义适配器 | `<状态目录>/adapters/*.json` | 新增工具只需放一份 JSON，不用改代码 |
| 日志 | 启动失败时写入程序同级的 `SkillM.log` | 程序无控制台，日志是唯一的现场 |

配置与仓库分离是有意设计：仓库可以纳入 git、可以拷贝给别人，而本机路径不会跟着走。跨系统拷贝仓库时，账本里的 `kind`（`junction` / `symlink`）与本机不符会在 `doctor` 里提示，异平台的旧计划会被拒绝重放——不会自动改写，需人工重新接入。

## 常见问题

| 现象 | 处理 |
|---|---|
| 双击后无反应，或窗口一闪而过 | 查看程序同级的 `SkillM.log`，通常是缺少 WebView2 运行时 |
| 界面空白 | 关闭程序后重新启动；前端出错时页面会尽量给出原因 |
| 工具卡片显示「未找到目录」 | 点「配置路径」指定真实目录，或把适配器 JSON 放进状态目录的 `adapters/`（Windows `%LOCALAPPDATA%\skillm`、macOS `~/Library/Application Support/skillm`） |
| 提示 `E_RECOVERY_PENDING` | 上次写入被强制中断，需显式选择回滚或保留，见[恢复流程](docs/cli.md#写入协议与恢复) |
| 提示 `E_REPO_MISSING` | 配置中的仓库路径失效（盘符变化、目录被删）。重新初始化，或用 `repo move` 迁移 |
| 提示 `E_PLAN_PLATFORM_MISMATCH` | 这份计划是另一个平台的（账本 `kind` 与本机不符）。重新预演，不要重放旧计划 |
| 首次运行弹出 SmartScreen 警告（Windows） | 程序未做代码签名。点「更多信息」→「仍要运行」，或先右键 exe → 属性 → 勾「解除锁定」；更省事的办法是改用上面的一行命令安装（命令行下载不带「来自 Internet」标记，不会弹） |
| 提示「无法验证开发者」（macOS） | 未签名、未公证。右键 App →「打开」，或 `xattr -d com.apple.quarantine /Applications/SkillM.app` |
| 首次访问仓库弹 TCC 授权框（macOS） | 仓库放在了桌面/文稿/下载等受保护目录。把仓库移到 `~/Skills` 这类普通目录，或在系统设置里授权 |

## 命令行

界面能完成的操作，命令行同样可以完成，两者调用同一套 `internal/cli` 实现。

完整的命令清单、过滤语义、退出码、事件流与存储布局见 **[docs/cli.md](docs/cli.md)**。

`skillm version` 打印版本号、提交号与构建时间（加 `--json` 输出结构化结果）；版本号来自仓库根的 `VERSION` 文件，由 `build.sh` 在链接时注入。

`bin/cli/skillm.exe`（Windows）/ `bin/cli/skillm`（其他平台）不是发行产物，需要时自行构建：`./build.sh cli`。

## 从源码构建

### 构建命令

```bash
# Windows
./build.sh              # bin/SkillM.exe
./build.sh setup        # 追加 bin/SkillM-Setup-<版本>.exe 安装包（需要 NSIS）
./build.sh cli          # bin/cli/skillm.exe，脚本与 CI 使用
./build.sh dev          # 追加 bin/dev/skillmui.exe，浏览器预览 web/
./build.sh all          # 程序 + CLI + 预览壳（不含安装包）

# macOS（只在 macOS 上可用）
./build.sh mac          # bin/SkillM.app（go build + 手工 bundle）
./build.sh dmg          # 先 mac，再出 bin/SkillM-<版本>-macos-<arch>.dmg
```

默认只构建程序本体，`cli` 与 `dev` 属开发辅助，不会留在 `bin/`。输出根目录可用环境变量 `OUT` 覆盖；`MAC_ARCH=arm64|amd64` 指定 mac 目标架构，缺省取本机 `uname -m`（交叉编译需装对应 SDK）。

macOS 构建需要 Xcode 命令行工具（`xcode-select --install`）：WebKit 由系统提供，`sips`/`iconutil` 生成图标，`hdiutil` 打 dmg。不用装 wails CLI——前端已 `go:embed` 进二进制，`Info.plist` 由 `tools/mac/Info.plist.template` 注入版本号。

Windows 安装包由 `tools/win/installer.nsi` 定义，需要 NSIS 3：

```bash
winget install --id NSIS.NSIS -e
./build.sh setup
```

版本号来自仓库根的 `VERSION` 文件（唯一手写处）；`wails.json` 的 `productVersion`、`installer.nsi` 的兜底值与 `tools/mac/Info.plist.template` 由它派生，并在**当前平台**上由单测校验一致（Windows 校前两者，macOS 校 plist 模板）。临时发别的版本可用 `VERSION=0.3.0 ./build.sh setup` 覆盖，不需要改文件。`build.sh` 会把版本、提交号与构建时间注入二进制。`MAKENSIS` 可指定 `makensis.exe` 的路径，安装包固定输出到 `bin/`。

### 测试

```bash
go test ./...                      # 单元测试：指纹、plan、补偿、冲突判定、跨系统兼容
bash tools/mac/gate.sh             # macOS 门禁（macOS 上；22 项，含 symlink、DirKey、锁与 SIGKILL 恢复）
bash tools/e2e/e2e-contract.sh     # CLI 契约，194 项（Windows）
bash tools/e2e/e2e-fixes.sh        # 修复回归，12 项（Windows）
```

两套 e2e 脚本依赖 `cygpath`、`.exe` 与 Windows `LOCALAPPDATA`，只在 Windows 上跑；它们把被测二进制构建到各自临时目录，运行结束后清理，并使用独立的 `LOCALAPPDATA`，不影响本机已有配置与仓库。macOS 的对应门禁是 `tools/mac/gate.sh`，CI 上两个平台各有 job。

### 构建注意事项

桌面应用必须带构建标签，否则 Wails 会链入桩代码，双击只弹出「Wails applications will not build without the correct build tags」对话框，窗口不会出现：

```bash
# Windows
CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o bin/SkillM.exe .
# macOS
CGO_ENABLED=1 CGO_LDFLAGS="-framework UniformTypeIdentifiers" \
  go build -tags "desktop,production" -ldflags "-w -s" -o bin/SkillM .
```

`-H windowsgui` 按 GUI 子系统链接，只适用 Windows；缺少它，双击 Windows 程序时会额外弹出控制台窗口。macOS 不能带这个 flag，且必须补链 `UniformTypeIdentifiers`——Wails 的 darwin 前端引用了 UTType，macOS 15 SDK 起不再由 Foundation 间接导出，不显式链会报 `_OBJC_CLASS_$_UTType undefined`。`build.sh` 已包含各平台的全部参数。

运行时环境变量：

| 变量 | 作用 |
|---|---|
| `SKILLM_WEB` | 预览壳查找 `web/` 的目录 |
| `SKILLM_UI_ADDR` | 预览壳监听地址，默认 `127.0.0.1:17321` |
| `SKILLM_CORE` | 预览壳调用的 CLI 路径 |
| `SKILLM_DESKTOP_SELFTEST` | 设为 `1` 时不建窗口，跑通一次桥接调用后退出 |

### 发版

打标签即发版，`.github/workflows/release.yml` 负责剩下的事：

```bash
echo 0.3.0 > VERSION                 # 唯一手写处
# 同步 wails.json 的 productVersion、installer.nsi 的 !define VERSION
# 与 tools/mac/Info.plist.template（后两者由 VERSION 派生，见「从源码构建」）
git commit -am "chore: 0.3.0"
git tag -a v0.3.0 -m "SkillM 0.3.0"
git push --atomic origin main refs/tags/v0.3.0
```

工作流在 Windows 与 macOS 上各跑一遍构建与冒烟，全部成功后才建一个 Release：

1. **版本一致**：标签必须等于 `v` + `VERSION` 的内容，且标签所在提交必须在 `main` 上。
2. **单测**：含 `VERSION` / `wails.json` / 当前平台构建副本的一致性检查；macOS 额外跑 symlink / 锁 / 路径门禁。
3. **构建**：Windows 出安装包与免安装程序，macOS 出 `.app` 与 dmg，各自做桌面冒烟；用 CLI 验证 ldflags 真的注入了版本。
4. **发布**：两个平台的产物汇总到一个 Release，合并出唯一的 `SHA256SUMS.txt`（Windows 的 exe + mac 的 dmg），正文是 `.github/release-notes.md` 加上自动生成的变更列表。

想先验证流水线本身而不真发版，在 Actions 页面选 `Release` → `Run workflow`：它走完全部构建与校验，只上传 artifact，不建 Release。

## 项目结构

```text
skillManager/
├── main.go  icon_*.go  startup_*.go  exec_test.go   桌面应用入口（Wails 要求 main 包在根）
├── rsrc_windows_amd64.syso                          图标与版本资源，由 build/make-icons.sh 生成
├── wails.json                                       Wails 工程配置
├── build.sh                                         构建脚本，默认只出应用
├── bin/                                             [产物，不入库] SkillM.exe / SkillM.app / *.dmg
├── build/                                           打包资产：appicon.*、make-icons.sh
├── cmd/
│   ├── skillm/                                      CLI 薄壳（argv → Run → 退出码）
│   └── skillmui/                                    浏览器预览壳（开发用）
├── internal/
│   ├── cli/                                         所有命令的唯一实现：Run(argv, Options)
│   ├── engine/                                      业务引擎：plan/apply、批量、回滚、doctor、检查点
│   ├── store/                                       仓库读写、锁、账本
│   ├── adapter/                                     工具适配层，data/workbuddy.json 为声明式配置
│   ├── version/                                     版本号常量，build.sh 用 -ldflags 注入
│   ├── codes/                                       错误码与提示码登记表（码/含义/处置/退出码）
│   ├── model/ frontmatter/ hash/ util/ wop/         数据模型、YAML 解析、指纹、路径与进程工具
├── web/                                             前端（原生 JS + CSS，无构建步骤，内嵌进 exe）
├── tools/
│   ├── icon/                                        图标工具：拼装 ico、校验 exe 资源、读取窗口图标
│   ├── e2e/                                         端到端校验脚本（Windows）
│   ├── mac/                                         门禁 gate.sh/gate、Info.plist.template
│   ├── win/                                         安装包定义 installer.nsi、窗口截图工具 uishot
│   └── mock/                                        离线渲染用的假服务与固定数据（路径均为占位值）
└── docs/                                            文档索引见 docs/README.md
```

`internal/` 内部只允许向下依赖：`cli` → `engine` → `store` / `adapter` / `model`。`cmd/` 与桌面入口都只是薄壳，不含业务判断。

## 已知限制

- 内置适配器十一份：WorkBuddy、Codex CLI、Claude Code、Pi、Cursor、Trae、CodeBuddy、OpenCode、Gemini CLI、Cline、GitHub Copilot。新增工具是实现一份适配器 JSON（`internal/adapter/data/*.json`），不用改代码。
- 十一份里 Codex、Pi、WorkBuddy、OpenCode 达到 `verified.adapter`——我们的扫描/链接逻辑在这些目录上跑通过；其余按官方文档写成声明，未在实机目录上验证过，接入时会带 `W_ADAPTER_UNVERIFIED`。
- 适配器分两级可信度：`verified.adapter`（我们的扫描/链接逻辑在该目录上跑通）与 `verified.tool`（真实工具确实加载了它）。达到第二级的是 WorkBuddy（Windows）与 OpenCode（macOS，2026-12-21 真实会话加载并调用投影）；其余在界面上标「未实测」，接入时会带一条 `W_ADAPTER_UNVERIFIED` 警告——**已链接不等于已生效**，且不同平台实测结论不通用。
- 部署模式：目前只会建链接（junction）。`copy` 已在 schema 里声明，但执行器尚未实现；要求 copy 的适配器按「不支持接入」处理，接入时直接报错，而不是悄悄改成链接。
- 项目级目录（`.claude/skills`、`.codex/skills` 等）已在适配器里声明，本版本不扫描、不接入；生效视图会把这些目录列为「本版本未落实」。
- 单点禁用（按工具关掉某个 skill）本版本不实现，也不打算实现：v0.3 把「停用」定成全局动作（移除全部投影）。适配器里的 `disable` 字段是只读知识——用来解释某个工具自己停用了什么，不是界面能拨的开关；Codex 的 `config.toml`、Claude 的 `settings.json` 的写法只作声明。
- 生效视图只判定「目录里有什么、能不能读」，不模拟工具自身的加载顺序。优先级模型（`scope.precedence`）已声明，但同名遮蔽还没有跨作用域求值，所以仍不报「谁遮蔽了谁」。
- 上游能力仅提供比较（`skill upstream`），尚不自动拉取。
- 不包含常驻监听、系统托盘与内置编辑器。
- 两个平台各自支持：Windows 用 NTFS junction，macOS 用目录 symlink（策略由 `wop.LinkKind()` 按平台决定）。跨系统拷贝仓库不会自动改写账本 `kind`，`doctor` 会提示、旧计划会被拒，需人工重新接入。Linux 不是目标平台，只保证交叉编译与逻辑对照。
- macOS 未做签名与公证（与 Windows 不签名的决策一致），首次打开需右键或 `xattr` 放行；universal 二进制、Intel 与 Apple Silicon 合包、Homebrew Cask 均未做，按芯片分别提供 dmg。
- 演示数据：`tools/mock/` 的固定数据含 `doc-writer` 等 13 个 skill 与一条 `git-probe`（源目录占位为 `D:/tmp/skillm-git-source`），仅用于离线渲染，路径不是真实机器。

## 验收状态

- WorkBuddy 的技能列表能识别 junction skill 并正常调用；断开后消失，恢复后重新出现。
- 批量接入与断开、跨盘 `repo move` 及回迁、跨盘 `skill remove` 与恢复均已实测通过。
- `skillm effective` 在真实的 WorkBuddy 目录上跑通：目录里一条指向别处的链接被判定为外部条目而非「生效」，未初始化仓库时仍返回完整视图与说明。
- `skillm matrix` 与本机真实目录联调通过：十一列里三列探测到——Codex（3 个 skill）、Pi（1 个）、WorkBuddy（1 个链接）；另外八列未安装但仍占列，看着是空，本身就是结论。扫描未越权写入任何工具目录。
- 适配器 schema 的七个新字段各有拒绝测试（`projectDirs` 越界、`maxDepth` 越限、未知作用域、`disable.mode=config` 缺目标、`verified.tool` 不是日期）；`matrix` 有三条单测（生效/未接入/停用三种格）。
- `go vet`、`gofmt`、`go test ./...` 全绿；端到端契约 194/194，修复回归 12/12（Windows）。CI（`.github/workflows/ci.yml`）在 windows-latest 与 macos-14 上各有一个 job，随每次推送执行。
- macOS 门禁（2026-12-21）：`bash tools/mac/gate.sh` 22 PASS / 0 FAIL，覆盖 symlink 投影、回读、拒绝真目录、别名折叠、`DirKey`、状态目录、写锁互斥与 SIGKILL 后恢复。
- OpenCode 投影闭环（2026-12-21）：隔离仓库经 `repo init` → `skill new` → `bind plan/apply` → `verify` 建出目录 symlink；`opencode debug skill` 读到仓库正文，真实会话 `ses_d67451cc5ffeDlazmvr10ibzoB` 里出现 `tool=skill` 调用并回复预设口令——M0′ 手工判决项通过。
- 桌面打包与冒烟（2026-12-21）：`./build.sh dmg` 在本机构建出 `.app` 与 dmg，`hdiutil verify` 通过；隔离 `LOCALAPPDATA` 下 `SKILLM_DESKTOP_SELFTEST=1` 返回预期 JSON。
- 界面侧的四屏布局、批量选择、深色模式、差异弹层与进度展示经无头浏览器与真实点击验证；安装后在真实桌面启动，窗口标题为 `skillm · skill 仓库`。

## 相关文档

| 文档 | 内容 |
|---|---|
| [docs/需求分析报告.md](docs/需求分析报告.md) | 目标、范围、功能清单与验收口径 |
| [docs/技术方案.md](docs/技术方案.md) | 仓库布局、链接模式、事务与检查点、错误码 |
| [docs/交互设计.md](docs/交互设计.md) | 界面结构、视觉语言与响应式规则 |
| [docs/cli.md](docs/cli.md) | 命令行参考与崩溃恢复流程 |
| [docs/发布.md](docs/发布.md) | 发版流程（版本号、标签、原子推送）与安装包签名/SmartScreen 的处理 |
| [docs/winget.md](docs/winget.md) | winget 上架：清单字段的取舍、首次提交步骤、每版跟进方式 |
| [docs/README.md](docs/README.md) | 文档索引与**术语表**（同一事物只用一个词） |
| [CONTRIBUTING.md](CONTRIBUTING.md) | 构建、测试、加命令与加适配器的步骤，代码约定 |
| [SECURITY.md](SECURITY.md) | 漏洞报告渠道与威胁模型 |

## 许可证

本项目采用 [MIT 许可证](LICENSE)。

你可以自由使用、修改、分发和商用本项目，只需在副本或衍生作品中保留版权声明与许可证文本。软件按「原样」提供，不附带任何担保。
