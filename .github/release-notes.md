## 安装

| 文件 | 用途 |
|---|---|
| `SkillM-Setup-{{VERSION}}.exe` | 安装包。双击走向导，按当前用户安装，不需要管理员权限，装完登记到「设置 → 应用」 |
| `SkillM.exe` | 免安装。单文件，引擎与界面都链在里面，放哪都能跑 |
| `SHA256SUMS.txt` | 上面两个文件的 SHA-256 |

静默安装（脚本或批量部署）：

```powershell
SkillM-Setup-{{VERSION}}.exe /S /D=D:\Apps\SkillM
```

`/S` 表示静默，`/D` 指定目录，必须放在最后且不加引号。

## 校验

```powershell
certutil -hashfile SkillM-Setup-{{VERSION}}.exe SHA256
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

Windows 10 / 11 x64；WebView2 运行时（Windows 11 自带，Windows 10 可能需要单独安装）。仓库必须放在本地 NTFS 分区，不能是网络盘。

## 说明

- 引擎与界面都在 `SkillM.exe` 一个文件里，没有需要配对安装的第二个二进制。
- `bin/cli/skillm.exe` 不是发行产物：它是给脚本和 CI 用的构建目标，`./build.sh cli` 自行生成。
- 版本号来自仓库根的 `VERSION` 文件，安装包文件名、二进制里的版本与标签三者一致才允许发布。
