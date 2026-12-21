## 安装

按平台与芯片选一个文件：

| 平台 | 芯片 | 文件 | 首次打开 |
|---|---|---|---|
| Windows 10/11 x64 | Intel / AMD | `SkillM-Setup-{{VERSION}}.exe` | 双击走向导，按当前用户安装，不需要管理员权限，装完登记到「设置 → 应用」 |
| Windows 10/11 x64 | Intel / AMD | `SkillM.exe` | 免安装单文件，放哪都能跑；若 SmartScreen 拦截见下方「不想看到…」 |
| macOS 11+ | Apple Silicon (M1~M4) | `SkillM-{{VERSION}}-macos-arm64.dmg` | 双击挂载，把 SkillM 拖进「应用程序」，从启动台打开 |
| macOS 11+ | Intel | `SkillM-{{VERSION}}-macos-amd64.dmg` | 同上 |
| 全部 | — | `SHA256SUMS.txt` | 上面所有文件的 SHA-256，命令行校验用 |

macOS 首次打开若提示「无法验证开发者」（未签名、未公证）：在「应用程序」里**右键 → 打开**，弹窗里再点「打开」即可；或在终端执行 `xattr -d com.apple.quarantine /Applications/SkillM.app` 去掉下载隔离标记。这是个人项目不买 Apple 开发者证书的取舍，校验和仍能证明文件未被篡改。

仓库建议放在 `~/Skills` 这类不受 TCC 保护的位置；放桌面/文稿/下载时 macOS 首次访问会弹授权框，属正常现象。

静默安装（脚本或批量部署）：

```powershell
SkillM-Setup-{{VERSION}}.exe /S /D=D:\Apps\SkillM
```

`/S` 表示静默，`/D` 指定目录，必须放在最后且不加引号。

## 校验

Windows（PowerShell）：

```powershell
certutil -hashfile SkillM-Setup-{{VERSION}}.exe SHA256
```

macOS（终端，在 dmg 所在目录）：

```bash
shasum -a 256 SkillM-{{VERSION}}-macos-arm64.dmg
# 或一次性校验全部：sha256sum -c SHA256SUMS.txt
```

与 `SHA256SUMS.txt` 里的值比对。

## 不想看到「Windows 已保护你的电脑」

这条提示不是杀毒报警，是 SmartScreen 在说「这个文件我从浏览器下载而来、但没见过它」：浏览器给下载的文件写了「来自 Internet」标记，而未签名的程序又没有信誉记录。所以有几条不碰证书的路，按省事程度排：

**一、用 PowerShell 直接下载安装**（不经过浏览器，不带「来自 Internet」标记，因此不弹）：

```powershell
irm https://raw.githubusercontent.com/cheng607/skillManager/main/tools/win/install.ps1 | iex
```

脚本会与下方的 `SHA256SUMS.txt` 逐字节比对，不一致就删除、不安装。要指定版本或目录就先把脚本存下来：`.\install.ps1 -Version {{VERSION}} -Dir 'D:\Apps\SkillM'`。

**二、手动下载后解除锁定**：右键 exe → 属性 → 常规页底部勾「解除锁定」→ 确定。批量的话：`Get-ChildItem .\*.exe | Unblock-File`。

**三、解压后运行**：从 zip 里解出来的文件通常不再带标记——但这条不稳（解压工具版本不同行为不同），前两条更可靠。

程序没有代码签名，这是有意的取舍：签名证书对个人项目是一笔持续开销，而未签名 + 校验和能给出同等强度的完整性证明（校验和能查的是「文件没被改过」，证书才能查「谁做的」）。真要签名，[SignPath Foundation](https://signpath.org) 对开源项目免费，见 `docs/发布.md`。

## 运行要求

- Windows 10 / 11 x64；WebView2 运行时（Windows 11 自带，Windows 10 可能需要单独安装）。仓库必须放在本地 NTFS 分区，不能是网络盘。
- macOS 11+；Apple Silicon 选 arm64 包，Intel 选 amd64 包。界面用系统 WebKit，无需额外运行时。仓库放本地磁盘，建议避开 `~/Desktop`、`~/Documents`、`~/Downloads` 以免 TCC 授权弹窗。

## 说明

- 引擎与界面都在单个二进制里（Windows 的 `SkillM.exe` / mac 的 `SkillM.app`），没有需要配对安装的第二个程序。
- CLI 不是发行产物：它是给脚本和 CI 用的构建目标，`./build.sh cli` 自行生成。
- 版本号来自仓库根的 `VERSION` 文件，产物文件名、二进制/Info.plist 里的版本与标签三者一致才允许发布。
