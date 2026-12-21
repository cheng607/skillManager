#!/usr/bin/env bash
# Build the desktop app and, on request, the platform installers.
#
# Windows（默认，原样保留）：
#   ./build.sh          bin/SkillM.exe 桌面应用（默认）
#   ./build.sh setup    bin/SkillM-Setup-<版本>.exe 安装包（会先建应用）
#   ./build.sh cli      bin/cli/skillm.exe 终端 CLI（脚本、CI 用）
#   ./build.sh dev      bin/cli/ + bin/dev/skillmui.exe 浏览器预览壳（开发前端用）
#   ./build.sh all      app + cli + dev（不含安装包，需要 NSIS）
# macOS（新增）：
#   ./build.sh mac      $OUT/SkillM.app（桌面应用，go build + 手工 bundle）
#   ./build.sh dmg      $OUT/SkillM-<版本>-macos-<arch>.dmg（先 mac 再 hdiutil）
#
# 环境变量：
#   OUT        输出根目录，默认 bin（e2e 用它把产物丢进临时目录，不弄脏 bin/）
#   VERSION    覆盖版本号，默认读仓库根的 VERSION 文件（单一源，别在这里写死）
#   MAKENSIS   makensis.exe 路径，默认去 NSIS 的安装目录找
#   MAC_ARCH   mac 目标架构 arm64/amd64，默认取本机 uname -m（交叉编译要装对应 SDK）
#
# Windows 桌面应用需要 CGO + WebView2 运行时；mac 桌面应用需要 CGO + Xcode
# 命令行工具（WebKit 由系统提供）；cli 与 dev 都是纯 Go，不需要 cgo。
set -euo pipefail
cd "$(dirname "$0")"

OUT=${OUT:-bin}
# 版本号只有一处手写：仓库根的 VERSION 文件。setup 的产物名、NSIS 的 -D、
# 以及二进制里 skillm version 打印的值，全部由它派生；VERSION 环境变量只用于
# 临时发一个别的号（不落文件）。
if [ -z "${VERSION:-}" ]; then
  [ -f VERSION ] || { echo "找不到仓库根的 VERSION 文件" >&2; exit 1; }
  VERSION=$(tr -d '[:space:]' < VERSION)
fi
[ -n "$VERSION" ] || { echo "VERSION 为空（检查仓库根的 VERSION 文件）" >&2; exit 1; }

# 提交号与构建时间只在能拿到时注入；导出的仓库副本（无 .git）退化成 unknown，
# 不能让构建因此失败。
COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILT_AT=$(date -u +%Y-%m-%dT%H:%M:%SZ)
STAMP="-X skillm/internal/version.Version=$VERSION -X skillm/internal/version.Commit=$COMMIT -X skillm/internal/version.BuiltAt=$BUILT_AT"
WHAT=${1:-app}
case "$WHAT" in
  app|setup|cli|dev|all) ;;
  mac|dmg)
    [ "$(uname -s)" = "Darwin" ] || { echo "mac/dmg 只能在 macOS 上构建" >&2; exit 2; }
    ;;
  *) echo "usage: ./build.sh [app|setup|cli|dev|all|mac|dmg]" >&2; exit 2 ;;
esac

build_app() {
  echo "[app] $OUT/SkillM.exe（桌面应用 ${VERSION}，双击即用）"
  mkdir -p "$OUT"
  # -tags desktop,production 是硬要求：漏掉会链进 Wails 的桩代码，双击只弹
  # 「Wails applications will not build without the correct build tags」，窗口永不出。
  # -H windowsgui 按 GUI 子系统链接，双击不弹黑窗（否则 WebView2 日志会从控制台冒出来）。
  CGO_ENABLED=1 go build -tags "desktop,production" -ldflags "-w -s -H windowsgui $STAMP" -o "$OUT/SkillM.exe" .
}

build_cli() {
  echo "[cli] $OUT/cli/skillm.exe（终端 CLI ${VERSION}，脚本/CI 用）"
  mkdir -p "$OUT/cli"
  go build -ldflags "-w -s $STAMP" -o "$OUT/cli/skillm.exe" ./cmd/skillm
}

build_dev() {
  build_cli
  echo "[dev] $OUT/dev/skillmui.exe（浏览器预览壳，仅开发用）"
  mkdir -p "$OUT/dev"
  go build -o "$OUT/dev/skillmui.exe" ./cmd/skillmui
}

# macOS 桌面应用：go build 出 Mach-O，再手工包成 .app。
# 不用 wails CLI：web/ 已经用 go:embed 链进二进制，wails.Run 只是壳；wails
# build 能自动生成的 Info.plist/.icns 在这里由模板 + iconutil 生成，避免为了
# 打包再装一个 CLI（本机与 CI 都不必）。
build_mac() {
  local arch=${MAC_ARCH:-}
  if [ -z "$arch" ]; then
    case "$(uname -m)" in
      arm64) arch=arm64 ;;
      x86_64) arch=amd64 ;;
      *) echo "不识别的架构 $(uname -m)，请用 MAC_ARCH=arm64|amd64 指定" >&2; exit 2 ;;
    esac
  fi
  case "$arch" in
    arm64|amd64) ;;
    *) echo "MAC_ARCH 只能是 arm64 或 amd64，收到 $arch" >&2; exit 2 ;;
  esac

  echo "[mac] $OUT/SkillM.app（桌面应用 ${VERSION}，${arch}）"
  mkdir -p "$OUT"
  local app="$OUT/SkillM.app"
  rm -rf "$app"
  mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"

  # 版本号仍然只有 VERSION 一处手写：Info.plist 从模板 sed 注入，不提交
  # 一个手改过的 plist。占位符用 @VERSION@，与模板一一对应。
  [ -f tools/mac/Info.plist.template ] || { echo "找不到 tools/mac/Info.plist.template" >&2; exit 1; }
  sed "s/@VERSION@/$VERSION/g" tools/mac/Info.plist.template > "$app/Contents/Info.plist"

  # 图标：sips 从 1024 的 png 生成 iconset 各尺寸，iconutil 合成 icns。
  # 这一步需要 macOS 自带的 sips/iconutil，Windows 构建不会走到这里。
  local iconset="$OUT/.skillm-iconset.iconset"
  rm -rf "$iconset" && mkdir -p "$iconset"
  for s in 16 32 128 256 512; do
    sips -z "$s" "$s" build/appicon.png --out "$iconset/icon_${s}x${s}.png" >/dev/null
    sips -z "$((s*2))" "$((s*2))" build/appicon.png --out "$iconset/icon_${s}x${s}@2x.png" >/dev/null
  done
  iconutil -c icns "$iconset" -o "$app/Contents/Resources/appicon.icns"
  rm -rf "$iconset"

  # -tags desktop,production 是硬要求（与 Windows 一致：漏掉链进 Wails 桩代码）。
  # -H windowsgui 只适用 Windows，这里绝不能带。
  # CGO_LDFLAGS 补链 UniformTypeIdentifiers：wails 的 darwin 前端引用了 UTType，
  #  macOS 15 SDK 起不再由 Foundation 间接导出，不显式链会报 _OBJC_CLASS_$_UTType
  #  undefined。Xcode 命令行工具提供 WebKit 等其余 framework。
  echo "[mac] 编译 Mach-O（${arch}），补齐 UniformTypeIdentifiers"
  CGO_ENABLED=1 CGO_LDFLAGS="-framework UniformTypeIdentifiers" \
    GOOS=darwin GOARCH="$arch" \
    go build -tags "desktop,production" -ldflags "-w -s $STAMP" -o "$app/Contents/MacOS/SkillM" .
}

build_dmg() {
  command -v hdiutil >/dev/null || { echo "dmg 打包需要 macOS 的 hdiutil" >&2; exit 1; }
  build_mac
  local arch
  arch=${MAC_ARCH:-}
  if [ -z "$arch" ]; then
    case "$(uname -m)" in arm64) arch=arm64 ;; x86_64) arch=amd64 ;; *) arch=unknown ;; esac
  fi
  local dmg="$OUT/SkillM-$VERSION-macos-$arch.dmg"
  echo "[dmg] $dmg"
  rm -f "$dmg"
  hdiutil create -volname "SkillM" -srcfolder "$OUT/SkillM.app" -ov -format UDZO "$dmg"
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
  mac) build_mac ;;
  dmg) build_dmg ;;
esac

echo "--- $OUT"
# macOS 的 find 没有 -printf；两种平台都列出产物，Windows 保留字节数。
if command -v stat >/dev/null 2>&1 && [ "$(uname -s)" = "Darwin" ]; then
  find "$OUT" -maxdepth 3 \( -name '*.exe' -o -name '*.app' -o -name '*.dmg' \) -exec sh -c 'printf "%s  %s bytes\n" "$1" "$(stat -f%z "$1" 2>/dev/null || echo dir)"' _ {} \;
else
  find "$OUT" -name '*.exe' -maxdepth 3 -printf '%p  %s bytes\n' 2>/dev/null || ls -R "$OUT"
fi
