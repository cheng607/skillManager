<p align="center"><img src="web/logo.svg" alt="skillm" width="96" height="96"></p>

# skillm

**一份 skill，多个工具共用。**

Windows 上的 skill 仓库管理器。所有 skill 只在一个目录里存一份，各个工具（WorkBuddy 等）通过目录 junction 指过来——改一次，处处生效；每次写盘都先预演、再执行、再回读校验，写坏了能退回检查点。

核心前提在本机实测过：WorkBuddy 会扫描子项 junction，能从链接路径加载并调用 skill。

---

## 开始用

**只有一个文件：`bin/SkillM.exe`**（约 12 MB）。双击就能开，不需要安装，也不需要 Go 或 Python。

### 1. 首次打开

启动时没有仓库，界面中央会出现一张引导卡：点「选择目录并初始化」，填一个空目录（例如 `D:\skills`），目录不存在会帮你建。

顺序建议：**建仓库 → 接入工具 → 放 skill**。

### 2. 接入工具

侧栏「接入的工具」→「管理」，或点库页右上角的「接入工具」。WorkBuddy 这类内置工具会直接列出来；本机还有别的工具就点「+ 添加工具」，它扫描常见位置并把找到的列出来。

在工具卡片里选好要放的 skill，点「接入选中的 skill」——它在工具的 skill 目录里建 junction，不复制内容。

卡片显示「未找到目录」时，下方会列出它猜过的路径，点「配置路径」改成真实目录即可。

### 3. 放 skill

右上角「放入仓库」：文件夹导入（默认复制进仓库，源目录不动；也可以勾「收编」把源目录移进去），或者填 Git 地址 + 分支/标签做浅克隆。两者都是先预演、再应用，可先看清要写哪些文件。

### 4. 装到系统里（可选）

想让它在桌面和开始菜单里有个图标，而不是每次去翻 `bin/`：

```powershell
powershell -ExecutionPolicy Bypass -File tools\win\install.ps1     # 或双击 tools\win\install.cmd
powershell -ExecutionPolicy Bypass -File tools\win\install.ps1 -Uninstall
```

装到 `%LOCALAPPDATA%\Programs\SkillM\`，快捷方式指向那份副本。安装副本和仓库目录互不相干——仓库可以用 `repo move` 搬到别的盘，程序不用重装。

## 你的数据在哪

| 东西 | 位置 | 说明 |
|---|---|---|
| skill 本体 | 你初始化时选的那个目录，`.skillm/` 存元数据 | 这是唯一的真相源，可入 git |
| 本机配置 | `%LOCALAPPDATA%\skillm\config.json` | 只记仓库路径；**不跟着仓库走**，换机器等于从零开始 |
| 执行记录 | `%LOCALAPPDATA%\skillm\` 下的 `ledger.json`、`plans/`、`checkpoints/`、`backups/` | 链接账本、计划、恢复点 |
| 日志 | 启动失败时写在程序旁边的 `SkillM.log`，同时弹一个说明原因的对话框 | 夹在没有控制台的 exe 里，出事时唯一的现场 |

卸载只删程序与快捷方式，仓库和 `%LOCALAPPDATA%\skillm` 都不动。

## 拿到这个 exe 的人会怎样

- **单文件、自包含**：引擎和前端都链在 `SkillM.exe` 里，没有第二个二进制要配对，拷到任何目录、发给任何人，双击即跑。
- **只需要 WebView2**：Win11 自带；Win10 缺了会在首次启动时提示下载安装。
- **没有代码签名**：首次运行 Windows 可能弹「已保护你的电脑」，点「更多信息 → 仍要运行」。
- **每个人是各自的环境**：exe 里不含任何用户数据，对方打开后要自己选仓库、自己接入工具；配置不会互相污染。
- **仓库要放在本地 NTFS 盘**：junction 是链接机制，网络盘、部分移动盘上不可靠。
- **只适配 WorkBuddy**（当前）：接其他工具要加一份 `internal/adapter/data/*.json`，不改代码。

## 出问题了

| 现象 | 处理 |
|---|---|
| 双击没反应 / 一闪而过 | 看程序旁边的 `SkillM.log`；多半是缺 WebView2 运行时 |
| 界面白屏 | 先确认不是浏览器缓存；桌面应用直接关掉重开。前端出错时会尽量在页面里显示原因 |
| 工具显示「未找到目录」 | 在工具卡片上点「配置路径」填真实目录；适配器就是一个 JSON，放在 `%LOCALAPPDATA%\skillm\adapters\` 里 |
| 提示需要人工干预（doctor 报 `E_RECOVERY_PENDING`） | 上次写入被强杀，必须显式选回滚还是保留：见 [docs/cli.md](docs/cli.md#写入协议与恢复) |
| 报 `E_REPO_MISSING` | 配置里的仓库路径不在了（盘符变了、目录删了）：重新初始化或 `repo move` |

## 命令行

桌面里能做的，命令行都能做——两边调的是同一个 `internal/cli`。命令清单、退出码、事件流、恢复流程都在 **[docs/cli.md](docs/cli.md)**。

`bin/cli/skillm.exe` 不是发行产物，需要时自己建：`./build.sh cli`。

## 从源码构建

需要 **Go 1.26+**。CLI 与预览壳是纯 Go；桌面应用要 cgo（建 exe 时链接 Wails/WebView2）。

```bash
./build.sh              # 只出 bin/SkillM.exe —— 唯一的发行产物
./build.sh cli          # bin/cli/skillm.exe（脚本 / CI）
./build.sh dev          # 再加 bin/dev/skillmui.exe（浏览器预览 web/）
./build.sh all          # 三样全出

go test ./...           # 单元测试：指纹 / plan / 补偿 / 冲突判定
bash tools/e2e/e2e-contract.sh   # CLI 契约（72 项）
bash tools/e2e/e2e-fixes.sh      # 修复回归（12 项）
```

两个 e2e 脚本会把被测二进制建在自己的临时目录里，跑完连目录一起删，`bin/` 只有发行产物。都用独立的 `LOCALAPPDATA`，不会碰你自己的仓库。

> **构建标签别漏**：`CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o bin/SkillM.exe .`
> 少了 `-tags desktop,production`，Wails 会链进一段桩代码——双击只弹「Wails applications will not build without the correct build tags」，窗口永远不出现。`-H windowsgui` 是按 GUI 子系统链接，否则双击会多出一个黑框控制台。`build.sh` 两者都带了。
>
> 运行时环境变量：`SKILLM_WEB`（预览壳去哪找 `web/`）、`SKILLM_UI_ADDR`（预览壳监听地址，默认 `127.0.0.1:17321`）、`SKILLM_CORE`（预览壳用哪个 CLI）、`SKILLM_DESKTOP_SELFTEST=1`（不开窗跑通一次 Exec 桥接）。

## 目录结构

```text
skillManager/
├── main.go  icon_*.go  startup_*.go  exec_test.go   桌面应用入口（Wails 要求 main 包在根）
├── rsrc_windows_amd64.syso                          图标 + 版本资源，由 build/make-icons.sh 生成
├── wails.json                                       Wails 工程配置
├── build.sh                                         构建：默认只出应用，cli/dev 按需
├── bin/                                             [产物，不入库] 只有 SkillM.exe
├── build/                                           打包资产：appicon.*、make-icons.sh
├── cmd/
│   ├── skillm/                                      CLI 薄壳（argv → Run → 退出码）
│   └── skillmui/                                    浏览器预览壳（开发用，spawn CLI）
├── internal/
│   ├── cli/                                         所有命令的唯一实现：Run(argv, Options)
│   ├── engine/                                      业务引擎：plan/apply、批量、回滚、doctor、检查点
│   ├── store/                                       仓库读写、锁、账本
│   ├── adapter/                                     工具适配层，data/workbuddy.json 声明式配置
│   ├── model/ frontmatter/ hash/ util/ wop/         数据模型、YAML 解析、指纹、路径与进程工具
├── web/                                             前端（无构建步骤，原生 JS + CSS，内嵌进 exe）
│   └── app.js  style.css  index.html  logo*.svg  favicon.png
├── tools/
│   ├── icon/                                        图标工具：mkico 拼 ico、icoprobe 验 exe 资源、winicon 读窗口图标
│   ├── e2e/                                         端到端校验脚本（隔离 LOCALAPPDATA，产物进临时目录）
│   ├── win/                                         安装脚本：装到 %LOCALAPPDATA%、建桌面/开始菜单快捷方式
│   └── mock/                                        离线渲染用假服务（canned JSON）+ CDP 截图脚本
└── docs/                                            文档，见 docs/README.md
    ├── cli.md                                       命令行参考：命令、退出码、存储布局、恢复流程
    ├── 需求分析报告.md  技术方案.md  交互设计.md
    ├── brand/                                       品牌标推导链与交付件（gen.py 为唯一几何源）
    └── prototype/                                   交互原型 + 逐轮验证截图
```

`internal/` 里的包只允许向下依赖（`cli` → `engine` → `store`/`adapter`/`model`），`cmd/` 和桌面入口都只是它的壳，不含业务判断。

## 已知边界

- 只适配 WorkBuddy；adapter 是 `internal/adapter/data/workbuddy.json`，加工具=加 JSON，不改代码。
- 链接模式是唯一部署方式；不跟随链接的工具按「不支持接入」处理，不做 copy 例外。
- 上游能力目前是**比较**（`skill upstream`），不自动拉取；常驻 watcher、托盘、编辑器不在范围内。
- 演示数据：`doc-writer` 等 11 个测试 skill、`git-probe`（源 `D:/skillm-git-source`）可用 `skill remove` 移出。

## 验收状态

- WorkBuddy 实时技能列表出现 junction skill、能调用；断开消失、恢复回来。
- 批量接入/断开、跨盘 `repo move` 与回迁、跨盘 `skill remove` 与恢复均实测通过。
- `go vet` / `go test ./...` 全绿；e2e 契约 72/72、修复回归 12/12。
- 无头 Chrome / CDP 验证四屏、批量选择、深色模式、差异弹层与进度展示；安装后在真实桌面双击，窗口标题 `skillm · skill 仓库`。
