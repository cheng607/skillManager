# winget 上架

把 SkillM 提交到 [microsoft/winget-pkgs](https://github.com/microsoft/winget-pkgs)，让用户用 `winget install SkillM.SkillM` 装上、用 `winget upgrade` 跟进版本。这是 [发布.md](发布.md) 里「不签名也能不弹 SmartScreen」的四条路之一，也是唯一同时解决「装」与「升级」的一条。

本文档分两半：**这个包为什么长这样**（改之前先读），以及**一次提交怎么做**（照抄命令）。

## 一、这个包长这样

清单在 `tools/win/winget/`：

| 路径 | 是什么 |
|---|---|
| `templates/*.yaml` | **唯一的文本源**。四份清单手写在模板里，占位符只有 `{{VERSION}}` 与 `{{SHA256}}` |
| `gen-manifests.py` | 读 `VERSION` 与校验和，把模板渲染成一份可提交的清单 |
| `manifests/s/SkillM/SkillM/<版本>/` | **已提交版本的快照**。目录层级与 winget-pkgs 里的一模一样，复制过去即可 |

关键字段与理由：

| 字段 | 值 | 为什么 |
|---|---|---|
| `PackageIdentifier` | `SkillM.SkillM` | winget 的标识是 `<发布者>.<程序>`；两段同名不奇怪（`Git.Git`、`7zip.7zip` 都是这样）。**发布者段必须与「设置 → 应用」里显示的发布者一致**，也就是 `installer.nsi` 的 `${PUBLISHER}`；写成 `cheng607.SkillM` 会在人工审核时被判「发布者不符」 |
| `InstallerType` | `nullsoft` | 安装包是 NSIS 打的。winget 认这个类型，能自己找到卸载入口、能传 `/S` |
| `Scope` + `InstallModes` | `user` / 交互、静默、静默带进度 | `.nsi` 里 `RequestExecutionLevel user`、装到 `%LOCALAPPDATA%`，全程不弹 UAC |
| `UpgradeBehavior` | `install` | 没有 MSI 的 ProductCode 可用，靠「跑安装器 + 比对 ARP 版本」升级 |
| `Dependencies` | `Microsoft.EdgeWebView2Runtime` | Wails 程序的硬依赖。Win11 自带，但有这个声明，缺它的机器会先补运行时，而不是装完打不开 |
| `DefaultLocale` | `zh-CN` | 界面只有中文，默认语言就跟真实情况一致；另附 en-US，英文系统看到英文 |
| `ManifestVersion` | `1.28.0` | winget-pkgs 的 PR 模板写的就是 1.28 schema；社区仓库只收多文件清单，不收 singleton |

`InstallerUrl` 指向**发布页的具体版本**（`releases/download/v0.3.0/SkillM-Setup-0.3.0.exe`），不用 `latest`：winget 的清单是不可变的，URL 与 SHA256 必须长期对得上。

一个容易忽略的行为：`.nsi` 里有 `InstallDirRegKey HKCU "Software\SkillM" "InstallDir"`，所以**升级不会搬家**——机器上已有旧版时装到旧目录，全新安装才落到默认的 `%LOCALAPPDATA%\Programs\SkillM`。这也是 `winget upgrade` 能顺利覆盖的原因。

## 二、首次提交流程

### 1. 生成清单

```bash
# 校验和从发布页取（也可以从 release 页面复制那两行到本地文件）
curl -sLO https://github.com/cheng607/skillManager/releases/download/v0.3.0/SHA256SUMS.txt
python tools/win/winget/gen-manifests.py --sha256-file SHA256SUMS.txt

# 确认仓库里的快照没被手改过（模板是唯一文本源，顺带确认发布页的哈希没变）
python tools/win/winget/gen-manifests.py --sha256-file SHA256SUMS.txt --check
```

版本号默认读 `VERSION`，也可以 `--version 0.4.0`。校验和找不到时会直接报错并列出文件里有哪些条目，不会猜。

### 2. 本地校验

```powershell
winget validate --manifest tools\win\winget\manifests\s\SkillM\SkillM\0.3.0
winget show --manifest tools\win\winget\manifests\s\SkillM\SkillM\0.3.0
```

期望 `清单验证成功`。如果出现「清单具有以下未验证的依赖项 … Microsoft.EdgeWebView2Runtime」，那是离线环境查不到包源导致的提示，不是错误——`winget show` 能把依赖正常解析出来就够了。

### 3. 本地试装

`--manifest` 走本地文件需要管理员开关，用完记得关：

```powershell
winget settings --enable LocalManifestFiles          # 需要管理员
winget download --manifest <清单目录> -d $env:TEMP\skillm-dl   # 只下不装，校验 URL 与 SHA256
winget install  --manifest <清单目录>                # 真的装
winget list SkillM                                   # 应显示 0.3.0
winget uninstall SkillM                              # 测完卸掉
winget settings --disable LocalManifestFiles
```

想验「全新安装」而不是「升级」，用 winget-pkgs 提供的 [`Tools\SandboxTest.ps1`](https://github.com/microsoft/winget-pkgs/blob/master/doc/tools/SandboxTest.md) 在 Windows Sandbox 里跑——本机已有旧版时，`install` 会落到旧目录（见上一节的 `InstallDirRegKey`），验不出默认路径。

### 4. Fork、分支、放文件

```bash
gh repo fork microsoft/winget-pkgs --clone --default-branch-only
cd winget-pkgs && git switch -c skillm-0.3.0

# 仓库层级与 upstream 一致：manifests/<首字母>/<发布者>/<程序>/<版本>/
mkdir -p manifests/s/SkillM/SkillM
cp -r <本仓库>/tools/win/winget/manifests/s/SkillM/SkillM/0.3.0 manifests/s/SkillM/SkillM/

git add manifests/s/SkillM/SkillM/0.3.0
git commit -m "New package: SkillM.SkillM version 0.3.0"
git push -u origin skillm-0.3.0
```

两条硬规则，违反直接被关：**一个 PR 只含一个包的一个版本**；**只改清单文件**（README、spelling、doc、工具改动一律另开 PR）。

### 5. 开 PR

标题：

```
New package: SkillM.SkillM version 0.3.0
```

正文按模板勾选，描述里写清三件事（审核者不看你的仓库也能判断）：

```markdown
SkillM 是 Windows 上的 skill 仓库管理器：把多份 skill 收敛成一个仓库，各 Agent 工具
通过目录链接共用同一份内容。桌面程序（Wails）+ 命令行共用同一引擎。

- 安装器：NSIS，per-user（不弹 UAC），静默 /S
- 依赖 WebView2 Runtime（已声明依赖）
- 安装包与 SHA256 来自 GitHub Release v0.3.0
```

首次提交需要签 Microsoft CLA：bot 会在 PR 上提示，**必须本人按链接完成**，在评论里回一句「同意」不算。签过一次，之后所有走同一 CLA 的微软仓库都算已签。

### 6. 等检查与合并

| 检查 | 看什么 | 常见失败与处理 |
|---|---|---|
| Validation Pipeline（GitHub App，在 Checks 页） | schema、字段、URL 可达、SHA256 与文件一致、安装器类型、静默开关、ARP 里的版本号 | 标签 `Manifest-Validation-Error` + 评论会指出具体字段，照 [ValidationFailureGuide](https://github.com/microsoft/winget-pkgs/blob/master/doc/ValidationFailureGuide.md) 改 |
| CLA | bot 的独立状态 | 与校验无关，校验全绿也可能卡在这 |
| 人工审核 | 发布者是否与安装包一致、描述是否像广告、tags 是否噪音、URL 是否官方发布页 | 说明写在 PR 正文里，能省一轮问答 |

被打回最多的四种，提前避开：

1. **SHA256 与文件不符** —— 发版后又替换了同名安装包。发布页的 asset 一旦被替换，旧清单就永久失效；要改只能发新版本号。
2. **发布者不一致** —— 清单 `Publisher` 与 ARP 的 `Publisher` 不同。改 ARP 发布者等于换包重提，不要为了「好看」去改。
3. **版本号乱用** —— `PackageVersion` 必须等于安装包的 `DisplayVersion`（`0.3.0` ↔ `v0.3.0`），且不能把同一个版本号提两次。
4. **清单版本过旧** —— PR 模板与 `doc/manifest/README.md` 会写当前推荐版本；别用 `1.6.0` 这类已弃用的。

## 三、之后的版本

每发一版一条 PR，其他都不变：

```bash
python tools/win/winget/gen-manifests.py --version 0.4.0 --sha256-file dist/SHA256SUMS.txt
python tools/win/winget/gen-manifests.py --version 0.4.0 --sha256-file dist/SHA256SUMS.txt --check
winget validate --manifest tools/win/winget/manifests/s/SkillM/SkillM/0.4.0
```

```bash
cd winget-pkgs && git switch -c skillm-0.4.0
cp -r <本仓库>/tools/win/winget/manifests/s/SkillM/SkillM/0.4.0 manifests/s/SkillM/SkillM/
git add manifests/s/SkillM/SkillM/0.4.0
git commit -m "Update: SkillM.SkillM to 0.4.0"
```

替代方案是 `wingetcreate update SkillM.SkillM -u <安装包 URL> -v 0.4.0 --submit`：一条命令开 PR，但要 GitHub token，而且它会把清单重排成自己的风格（丢掉描述里的分段）。本仓库用生成器，是为了「提交的文本」与「仓库里审阅的文本」逐字一致。

**版本号只有前进**：已合并的版本不能重提，同一个版本同时只能有一个在开的 PR。

## 四、合并之后

- 用户侧：`winget install SkillM.SkillM` / `winget upgrade SkillM.SkillM`；`winget search skillm` 靠 `Moniker` 也能命中。
- 索引有延迟：合并到 `winget search` 能看到，通常几小时，慢的时候一天。本地 `winget source update` 能催一下。
- README 的「安装」段已提前写好这条命令，并留了一句「找不到包就先走脚本」的兜底，所以合并后不必再改文档；那句兜底在索引延迟期间也照样成立。
- 从默认源装通常不再被 SmartScreen 拦（未签名包也多例如此），但微软没有承诺；所以 [发布.md](发布.md) 里那三条路照旧留着。

## 五、当前状态

| 项 | 状态 |
|---|---|
| 清单（0.3.0，四份，1.28 schema） | 已生成，`winget validate` 通过（2026-12-12，winget 1.30.320） |
| URL 与 SHA256 | 已用 `winget download --manifest` 实测：下载成功、哈希校验通过、与发布页 3,934,833 字节一致 |
| 依赖解析 | `Microsoft.EdgeWebView2Runtime` 能被包源正常解析并下载 |
| 本机试装 | 待做。本机已有 `D:\tools\SkillM`（0.2.0），`install --manifest` 会就地升级而不是新装；要验「全新安装」请用 Sandbox |
| fork / PR / CLA | 未做，需要你用 GitHub 账号操作 |

合并前动过的东西：本仓库的 `tools/win/winget/`、本文档，以及 `README.md` 的安装段——后者已提前写上 `winget install SkillM.SkillM` 与源未同步时的兜底，合并后无需再动。
