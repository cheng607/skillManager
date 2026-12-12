# SkillM 在线安装脚本（Windows PowerShell 5.1+）
#
# 用途：不经过浏览器下载，直接从 GitHub Release 取安装包并静默安装。
#
# 为什么不用「下载 exe 再双击」：浏览器下载会给文件打上 Zone.Identifier
# （Mark of the Web，ZoneId=3），Windows 附件管理器看到这个标记、再查不到该
# 文件的信誉记录，就会弹「Windows 已保护你的电脑」。而 Invoke-WebRequest /
# curl.exe 这类命令行下载不打这个标记，装完的 exe 从本地启动，不会触发那条
# 提示。换句话说：拦人的是「文件从哪来」，不是「文件是谁做的」。
#
# 用法：
#   # 装最新版到 %LOCALAPPDATA%\Programs\SkillM（按用户安装，不用管理员）
#   irm https://raw.githubusercontent.com/cheng607/skillManager/main/tools/win/install.ps1 | iex
#
#   # 指定版本 / 目录，或只下载不安装
#   .\install.ps1 -Version 0.3.0
#   .\install.ps1 -Dir 'D:\Apps\SkillM'
#   .\install.ps1 -NoInstall           # 只下载并校验 SHA-256，产物留在 -OutDir
#
# 与 Release 页的 SHA256SUMS.txt 逐字节比对：校验不过就不安装。这是这条路径
# 的信任来源——脚本本身没有签名，它证明的是「下到的东西和发布页写的一致」。

[CmdletBinding()]
param(
    [string]$Version,
    # 默认与安装包一致：%LOCALAPPDATA%\Programs\SkillM
    [string]$Dir = (Join-Path $env:LOCALAPPDATA 'Programs\SkillM'),
    # 下载落点，默认临时目录下的 skillm-install
    [string]$OutDir = (Join-Path ([IO.Path]::GetTempPath()) 'skillm-install'),
    [switch]$NoInstall,
    # 产物来源根地址，默认 GitHub Release。改成镜像/内网地址时，目录结构要一致
    # （<根>/SkillM-Setup-<版本>.exe 与 <根>/SHA256SUMS.txt）。
    [string]$BaseUrl
)

$ErrorActionPreference = 'Stop'

$Repo = 'cheng607/skillManager'
$AssetPrefix = 'SkillM-Setup-'

# Windows 10 早期版本默认只开 TLS 1.0/1.1，GitHub 只接受 1.2+。
try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {
    # 老版本 .NET 没有 Tls12 枚举值时忽略：系统更新后自然可用。
}

function Write-Step($msg) { Write-Host "==> $msg" -ForegroundColor Cyan }
function Write-Warn($msg) { Write-Host "  ! $msg" -ForegroundColor Yellow }

# 未指定版本时查 latest。未认证的 GitHub API 限 60 次/小时/IP，够用；
# 超限时给出明确的手动填版本的办法，而不是抛一个 403 的堆栈。
function Resolve-LatestVersion {
    $uri = "https://api.github.com/repos/$Repo/releases/latest"
    try {
        $rel = Invoke-RestMethod -Uri $uri -UseBasicParsing -Headers @{ 'User-Agent' = 'skillm-install' }
    } catch {
        throw "查不到最新版本（$($_.Exception.Message)）。可以显式指定版本重试：.\install.ps1 -Version 0.3.0"
    }
    $tag = [string]$rel.tag_name
    if (-not $tag) { throw '最新 release 没有 tag_name，无法确定版本号。' }
    return $tag.TrimStart('v')
}

if (-not $Version) {
    Write-Step '查询最新版本'
    $Version = Resolve-LatestVersion
}
$Version = $Version.TrimStart('v')

$base = $BaseUrl
if (-not $base) { $base = "https://github.com/$Repo/releases/download/v$Version" }
$setupName = "$AssetPrefix$Version.exe"
$setupUrl = "$base/$setupName"
$sumsUrl = "$base/SHA256SUMS.txt"

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
$setupPath = Join-Path $OutDir $setupName

Write-Step "下载 SkillM $Version"
Write-Host "  $setupUrl"
Invoke-WebRequest -Uri $setupUrl -OutFile $setupPath -UseBasicParsing

Write-Step '校验 SHA-256'
$sumsPath = Join-Path $OutDir 'SHA256SUMS.txt'
Invoke-WebRequest -Uri $sumsUrl -OutFile $sumsPath -UseBasicParsing
$want = $null
foreach ($line in Get-Content $sumsPath) {
    # 发布页的格式是「<hash>  <文件名>」，文件名前面可能带 *。
    if ($line -match '^([0-9a-fA-F]{64})\s+\*?(.+)$' -and $Matches[2].Trim() -eq $setupName) {
        $want = $Matches[1].ToLowerInvariant()
        break
    }
}
if (-not $want) { throw "SHA256SUMS.txt 里没有 $setupName 这一行，发布产物可能不完整。" }
$got = (Get-FileHash -Path $setupPath -Algorithm SHA256).Hash.ToLowerInvariant()
if ($got -ne $want) {
    Remove-Item -Path $setupPath -Force -ErrorAction SilentlyContinue
    throw "校验不通过：期望 $want，实际 $got。文件已删除，未安装。"
}
Write-Host "  $got  一致" -ForegroundColor Green

# Invoke-WebRequest 本来就不打 Mark of the Web；这一句只是兜底，防止有人把
# 脚本改成先下到别处再拷过来。
Unblock-File -Path $setupPath -ErrorAction SilentlyContinue

if ($NoInstall) {
    Write-Step "只下载不安装：$setupPath"
    return
}

Write-Step "静默安装到 $Dir"
# NSIS 的 /D= 必须放在最后、且不能加引号（路径里的空格由 NSIS 自己按「到命令行
# 结尾」解析）。经过 cmd /c 的字符串拼接能保住这个形态；Start-Process 的
# -ArgumentList 会在含空格时补引号，反而破坏 /D。
$cmd = '"{0}" /S /D={1}' -f $setupPath, $Dir
& cmd.exe /c $cmd
if ($LASTEXITCODE -ne 0) { throw "安装程序返回 $LASTEXITCODE。" }

$exe = Join-Path $Dir 'SkillM.exe'
if (Test-Path $exe) {
    Write-Step '完成'
    Write-Host "  $exe"
    Write-Host '  开始菜单里叫「SkillM」，卸载在「设置 → 应用」。' -ForegroundColor DarkGray
} else {
    Write-Warn "安装程序已退出，但 $exe 不存在。检查 -Dir 是否被安装包接受（NSIS 的 /D 只认绝对路径）。"
}
