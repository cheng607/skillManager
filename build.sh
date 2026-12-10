#!/usr/bin/env bash
# Build the desktop app — the only thing a user runs.
#
#   ./build.sh          bin/SkillM.exe 桌面应用（默认，也是唯一的发行产物）
#   ./build.sh cli      bin/cli/skillm.exe 终端 CLI（脚本、CI 用）
#   ./build.sh dev      bin/cli/ + bin/dev/skillmui.exe 浏览器预览壳（开发前端用）
#   ./build.sh all      三样全出
#
# 环境变量 OUT 可改输出根目录（e2e 用它把产物丢进临时目录，不弄脏 bin/）。
# 桌面应用需要 CGO + WebView2 运行时；cli 与 dev 都是纯 Go，不需要 cgo。
set -euo pipefail
cd "$(dirname "$0")"

OUT=${OUT:-bin}
WHAT=${1:-app}
case "$WHAT" in
  app|cli|dev|all) ;;
  *) echo "usage: ./build.sh [app|cli|dev|all]" >&2; exit 2 ;;
esac

build_app() {
  echo "[app] $OUT/SkillM.exe（桌面应用，双击即用）"
  mkdir -p "$OUT"
  # -tags desktop,production 是硬要求：漏掉会链进 Wails 的桩代码，双击只弹
  # 「Wails applications will not build without the correct build tags」，窗口永不出。
  # -H windowsgui 按 GUI 子系统链接，双击不弹黑窗（否则 WebView2 日志会从控制台冒出来）。
  CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui" -o "$OUT/SkillM.exe" .
}

build_cli() {
  echo "[cli] $OUT/cli/skillm.exe（终端 CLI，脚本/CI 用）"
  mkdir -p "$OUT/cli"
  go build -o "$OUT/cli/skillm.exe" ./cmd/skillm
}

build_dev() {
  build_cli
  echo "[dev] $OUT/dev/skillmui.exe（浏览器预览壳，仅开发用）"
  mkdir -p "$OUT/dev"
  go build -o "$OUT/dev/skillmui.exe" ./cmd/skillmui
}

case "$WHAT" in
  app) build_app ;;
  cli) build_cli ;;
  dev) build_dev ;;
  all) build_app; build_cli; build_dev ;;
esac

echo "--- $OUT"
find "$OUT" -name '*.exe' -maxdepth 3 -printf '%p  %s bytes\n' 2>/dev/null || ls -R "$OUT"
