#!/usr/bin/env bash
# 从 web/logo*.svg 重新生成全部图标资产：
#   web/favicon.png            128×128   浏览器标签页 / 苹果触摸图（简版板：标签页实际只显示 16px）
#   build/appicon.png         1024×1024  Wails 约定的应用图标（完整版板）
#   build/appicon.ico          16/32/48  简版板 · 64/128/256 完整版板
#   rsrc_windows_amd64.syso               exe 图标 + 版本信息（go build 自动链入）
# 用无头 Chrome/Edge 渲染，--default-background-color=00000000 保留圆角外的透明。
# 为什么要分两版：完整版 5 本在 48px 以下缝只剩 1px 以内，缩小后糊成一块黑条；
# 简版（两本在架 + 一本倾出）笔画粗、缝宽，32px 仍分得开。
set -euo pipefail
cd "$(dirname "$0")/.."
ROOT="$(pwd -W 2>/dev/null || pwd)"
# 版本资源也要跟仓库根的 VERSION 一致：syso 是二进制，改了号得重跑本脚本，
# 否则 exe 属性页会一直显示旧版本。
VERSION=${VERSION:-$(tr -d '[:space:]' < VERSION)}

CHROME="${CHROME:-}"
if [ -z "$CHROME" ]; then
  for c in "/c/Program Files/Google/Chrome/Application/chrome.exe" \
           "/c/Program Files (x86)/Microsoft/Edge/Application/msedge.exe" \
           "/c/Program Files/Microsoft/Edge/Application/msedge.exe" \
           "/usr/bin/google-chrome" "/usr/bin/chromium"; do
    [ -x "$c" ] && CHROME="$c" && break
  done
fi
[ -n "$CHROME" ] || { echo "找不到 Chrome/Edge，请用 CHROME=/path/to/chrome 指定" >&2; exit 1; }

tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
TMPW="$(cd "$tmp" && pwd -W 2>/dev/null || pwd)"

render() { # <边长> <输出文件> <源 svg 相对路径>
  cat > "$tmp/r.html" <<HTML
<!DOCTYPE html><html><head><meta charset="utf-8"><style>
html,body{margin:0;width:$1px;height:$1px;background:transparent}
img{width:$1px;height:$1px;display:block;border:0}
</style></head><body><img src="file:///$ROOT/$3"></body></html>
HTML
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars \
    --default-background-color=00000000 --window-size="$1,$1" \
    --screenshot="$2" "file:///$TMPW/r.html" >/dev/null 2>&1 || true
  [ -s "$2" ] || { echo "渲染失败：$2（检查 CHROME 路径）" >&2; exit 1; }
}

render 1024 "$ROOT/build/appicon.png"   web/logo.svg
render 128  "$ROOT/web/favicon.png"     web/logo-small.svg
echo "已渲染 build/appicon.png / web/favicon.png"

# 多尺寸 ico：≤48 用简版板，≥64 用完整版板
for s in 16 32 48; do render "$s" "$tmp/$s.png" web/logo-small.svg; done
for s in 64 128 256; do render "$s" "$tmp/$s.png" web/logo.svg; done
# 注意：≤128 必须写成 DIB 帧，Windows Shell 对非 256 的 PNG 帧会加载失败并显示默认占位图标
go run ./tools/icon/mkico "$ROOT/build/appicon.ico" \
  16:"$tmp/16.png" 32:"$tmp/32.png" 48:"$tmp/48.png" 64:"$tmp/64.png" \
  128:"$tmp/128.png" 256:"$tmp/256.png"

go run github.com/tc-hib/go-winres@latest simply --out rsrc --arch amd64 --manifest none \
  --icon build/appicon.ico --product-name skillm --product-version "$VERSION" \
  --file-version "$VERSION" --file-description "skillm · skill 仓库" --copyright "skillm M2"
echo "已生成 rsrc_windows_amd64.syso（版本 $VERSION）；重跑 ./build.sh 让 exe 带上新图标"
