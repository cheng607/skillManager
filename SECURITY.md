# 安全策略

## 支持范围

只有最新发布的版本接收安全修复。项目当前处于 0.x，`main` 分支与最新 release 视为同一份代码。

## 报告漏洞

**不要开公开 issue。** 请用 GitHub 的私有渠道：

1. 打开仓库的 **Security** 标签页 → **Report a vulnerability**（GitHub Security Advisory）。
2. 说明：受影响的版本或提交、复现步骤、影响面（能读、能写、能执行到什么程度）、你的建议修复方向。

会在 7 天内确认收到，并在修复发布后致谢（除非你要求匿名）。修好之前请不要公开细节。

## 威胁模型

这是一个**单机桌面工具**（Windows 与 macOS 两个目标平台），不联网、没有服务端、没有多用户。据此划定的边界：

| 资产 | 怎么保护 |
|---|---|
| 仓库内容 | 只有本进程与用户本人读写；没有对外接口 |
| 本机状态目录下的配置与账本（Windows `%LOCALAPPDATA%\skillm\`、macOS `~/Library/Application Support/skillm/`） | 同上；不随仓库迁移，不进 git |
| 本地 Web 预览壳（`cmd/skillmui`） | 默认只绑 `127.0.0.1`；非回环绑定必须显式给 `SKILLM_UI_TOKEN`；`/api/exec` 校验 `Origin`/`Host`（防 CSRF 与 DNS rebinding）并要求 Bearer 令牌；命令白名单来自 CLI 登记表，`--force` 被拒 |

已知且**接受**的风险：

- 写入是真实文件系统操作，`apply` 会建/删链接（Windows junction、macOS symlink）与目录。误操作靠 `plan` 预演与检查点回滚兜底，不是靠权限隔离。
- 仓库里的 skill 可能含脚本。这些脚本由读取它的外部工具执行，**不在本项目的沙箱或审查范围内**。
- 安装包与可执行文件未做代码签名（Windows）与公证（macOS），首次运行会有 SmartScreen 或 Gatekeeper 警告。
- macOS 上仓库若放在 TCC 保护目录（桌面/文稿/下载），首次访问会触发系统授权弹窗；这是平台行为，不是本项目的权限请求。

**不在范围**：需要本机管理员权限才能实施的攻击、WebView2 / WebKit 运行时自身漏洞、第三方工具（WorkBuddy / OpenCode 等）如何加载 skill、以及用户自己导入的 skill 内容。

## 报告时请脱敏

贴日志前请把真实用户名、本机路径（盘符或 home 目录）、`SKILLM_UI_TOKEN` 去掉。仓库路径本身就是个人信息。
