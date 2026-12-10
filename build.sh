#!/usr/bin/env bash
# Build all three skillm binaries. Desktop requires CGO + WebView2 runtime.
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p bin

echo "[1/3] core (skillm.exe)"
go build -o bin/skillm.exe ./cmd/skillm

echo "[2/3] local-web shell (skillmui.exe)"
go build -o bin/skillmui.exe ./cmd/skillmui

echo "[3/3] desktop shell (skillm-desktop.exe)"
# -tags desktop,production is mandatory. Plain `go build` links Wails' stub
# app, which only pops an "incorrect build tags" message box and exits.
# -H windowsgui：按 GUI 子系统链接，双击时不弹黑窗（缺了它就是 console 程序，
# WebView2 的日志全从这个控制台里冒出来）。
CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o bin/skillm-desktop.exe .

echo "done:"
ls -lh bin/
