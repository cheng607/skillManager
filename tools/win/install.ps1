# Install SkillM the way a normal desktop app behaves: one exe in a stable
# folder, plus Desktop and Start-menu shortcuts. No separate core binary — the
# CLI is linked into SkillM.exe, so there is nothing else to find at runtime.
#
#   powershell -ExecutionPolicy Bypass -File tools\win\install.ps1
#   powershell -ExecutionPolicy Bypass -File tools\win\install.ps1 -Uninstall
#
# The skill repository itself lives wherever you pointed it (default
# %LOCALAPPDATA%\skillm\config.json points at D:\skills); uninstalling never
# touches it.
param(
    [switch]$Uninstall,
    [string]$Source = ""
)

$ErrorActionPreference = "Stop"
$Name = "SkillM"
$Target = Join-Path $env:LOCALAPPDATA "Programs\$Name"
$Exe = Join-Path $Target "$Name.exe"
$Desktop = [Environment]::GetFolderPath("Desktop")
$StartMenu = Join-Path $env:APPDATA "Microsoft\Windows\Start Menu\Programs"
$Shortcuts = @(
    (Join-Path $Desktop "$Name.lnk"),
    (Join-Path $StartMenu "$Name.lnk")
)

function Remove-Shortcuts {
    foreach ($p in $Shortcuts) {
        if (Test-Path -LiteralPath $p) {
            Remove-Item -LiteralPath $p -Force
            Write-Host "removed $p"
        }
    }
}

if ($Uninstall) {
    Remove-Shortcuts
    if (Test-Path -LiteralPath $Target) {
        Remove-Item -LiteralPath $Target -Recurse -Force
        Write-Host "removed $Target"
    }
    Write-Host "SkillM 已卸载。仓库内容与 %LOCALAPPDATA%\skillm 下的配置未改动。"
    exit 0
}

if (-not $Source) {
    $Source = Join-Path $PSScriptRoot "..\..\bin\$Name.exe"
}
if (-not (Test-Path -LiteralPath $Source)) {
    throw "找不到 $Source，先跑一次 ./build.sh"
}

# 正在运行的实例会占住目标文件；先提示关掉，而不是留下“装了一半”的目录。
$running = Get-Process -Name $Name -ErrorAction SilentlyContinue
if ($running) {
    throw "SkillM 正在运行，请先退出再从托盘/窗口关闭，然后重新安装。"
}

New-Item -ItemType Directory -Force -Path $Target | Out-Null
Copy-Item -LiteralPath $Source -Destination $Exe -Force
Write-Host "installed $Exe ($((Get-Item -LiteralPath $Exe).Length / 1MB -as [int]) MB)"

# 快捷方式指向安装后的副本，不在仓库里 —— 仓库可以随便挪、随便删。
$shell = New-Object -ComObject WScript.Shell
foreach ($p in $Shortcuts) {
    New-Item -ItemType Directory -Force -Path (Split-Path -Parent $p) | Out-Null
    $sc = $shell.CreateShortcut($p)
    $sc.TargetPath = $Exe
    $sc.WorkingDirectory = $Target
    $sc.IconLocation = "$Exe,0"
    $sc.Description = "SkillM · skill 仓库"
    $sc.Save()
    Write-Host "shortcut $p"
}

Write-Host ""
Write-Host "完成。桌面和开始菜单里都有 SkillM，双击即可启动。"
Write-Host "卸载：powershell -ExecutionPolicy Bypass -File tools\win\install.ps1 -Uninstall"
