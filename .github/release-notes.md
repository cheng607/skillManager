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

## 首次运行会被 SmartScreen 拦

安装包没有代码签名，Windows 会提示「Windows 已保护你的电脑」。点「更多信息」→「仍要运行」。消掉这条提示需要代码签名证书，不在本版本的范围内。

## 运行要求

Windows 10 / 11 x64；WebView2 运行时（Windows 11 自带，Windows 10 可能需要单独安装）。仓库必须放在本地 NTFS 分区，不能是网络盘。

## 说明

- 引擎与界面都在 `SkillM.exe` 一个文件里，没有需要配对安装的第二个二进制。
- `bin/cli/skillm.exe` 不是发行产物：它是给脚本和 CI 用的构建目标，`./build.sh cli` 自行生成。
- 版本号来自仓库根的 `VERSION` 文件，安装包文件名、二进制里的版本与标签三者一致才允许发布。
