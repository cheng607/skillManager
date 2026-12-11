#!/usr/bin/env bash
# Build the desktop app and, on request, the Windows installer.
#
#   ./build.sh          bin/SkillM.exe 桌面应用（默认）
#   ./build.sh setup    bin/SkillM-Setup-<版本>.exe 安装包（会先建应用）
#   ./build.sh cli      bin/cli/skillm.exe 终端 CLI（脚本、CI 用）
#   ./build.sh dev      bin/cli/ + bin/dev/skillmui.exe 浏览器预览壳（开发前端用）
#   ./build.sh all      app + cli + dev（不含安装包，需要 NSIS）
#
# 环境变量：
#   OUT        输出根目录，默认 bin（e2e 用它把产物丢进临时目录，不弄脏 bin/）
#   VERSION    安装包版本号，默认 0.2.0，需与 rsrc 里的版本一致
#   MAKENSIS   makensis.exe 路径，默认去 NSIS 的安装目录找
#
# 桌面应用需要 CGO + WebView2 运行时；cli 与 dev 都是纯 Go，不需要 cgo。
set -euo pipefail
cd "$(dirname "$0")"

OUT=${OUT:-bin}
VERSION=${VERSION:-0.2.0}
WHAT=${1:-app}
case "$WHAT" in
  app|setup|cli|dev|all) ;;
  *) echo "usage: ./build.sh [app|setup|cli|dev|all]" >&2; exit 2 ;;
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

build_setup() {
  [ "$OUT" = "bin" ] || { echo "安装包固定输出到 bin/，OUT=$OUT 不支持 setup" >&2; exit 2; }
  build_app
  local nsis=${MAKENSIS:-}
  if [ -z "$nsis" ]; then
    if [ -x "/c/Program Files (x86)/NSIS/makensis.exe" ]; then
      nsis="/c/Program Files (x86)/NSIS/makensis.exe"
    else
      nsis=$(command -v makensis || true)
    fi
  fi
  if [ -z "$nsis" ] || [ ! -x "$nsis" ]; then
    echo "找不到 makensis（NSIS 3）。安装后重试：" >&2
    echo "  winget install --id NSIS.NSIS -e" >&2
    echo "  # 或用 MAKENSIS=/path/to/makensis.exe ./build.sh setup" >&2
    exit 1
  fi
  echo "[setup] bin/SkillM-Setup-$VERSION.exe（安装向导，按用户安装）"
  # -INPUTCHARSET UTF8：脚本是无 BOM 的 UTF-8，不加会把中文按 ANSI 读成乱码。
  "$nsis" -V2 -INPUTCHARSET UTF8 -DVERSION="$VERSION" tools/win/installer.nsi
}

case "$WHAT" in
  app) build_app ;;
  setup) build_setup ;;
  cli) build_cli ;;
  dev) build_dev ;;
  all) build_app; build_cli; build_dev ;;
esac

echo "--- $OUT"
find "$OUT" -name '*.exe' -maxdepth 3 -printf '%p  %s bytes\n' 2>/dev/null || ls -R "$OUT"
