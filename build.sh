#!/usr/bin/env bash
# Build the shipping app and the two developer binaries.
#
#   bin/SkillM.exe       桌面应用；core 已链进同一个进程，单文件双击即用
#   bin/cli/skillm.exe   终端 CLI（脚本、CI、e2e 用）
#   bin/dev/skillmui.exe 本地 Web 预览壳（开发时在浏览器里看 web/ 用）
#
# Desktop requires CGO + the WebView2 runtime.
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p bin/cli bin/dev

echo "[1/3] cli (bin/cli/skillm.exe)"
go build -o bin/cli/skillm.exe ./cmd/skillm

echo "[2/3] dev web shell (bin/dev/skillmui.exe)"
go build -o bin/dev/skillmui.exe ./cmd/skillmui

echo "[3/3] desktop app (bin/SkillM.exe)"
# -tags desktop,production is mandatory. Plain `go build` links Wails' stub
# app, which only pops an "incorrect build tags" message box and exits.
# -H windowsgui：按 GUI 子系统链接，双击时不弹黑窗（缺了它就是 console 程序，
# WebView2 的日志全从这个控制台里冒出来）。
CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o bin/SkillM.exe .

echo "done:"
ls -lh bin/ bin/cli/ bin/dev/
