#!/usr/bin/env bash
# macOS 门禁（M0′）的一键入口。在 Mac 上的仓库根目录执行：
#
#   tools/mac/gate.sh
#
# 它做两件事：有 Go 工具链就先跑一遍单元测试（unix 分支的真实验证），
# 然后跑门禁程序本身。没有 Go 就退到 bin/gate/ 里预编译好的 darwin 二进制，
# 这样只带二进制过去也能跑。
#
# 报告同时写到 bin/gate/gate-report-<时间>.txt（bin/ 不入库）。
set -uo pipefail
cd "$(dirname "$0")/../.."

TS=$(date +%Y%m%d-%H%M%S)
OUT=bin/gate
mkdir -p "$OUT"
REPORT="$OUT/gate-report-$TS.txt"

arch=$(uname -m)
case "$arch" in
  arm64)  ARCH=arm64 ;;
  x86_64) ARCH=amd64 ;;
  *)      echo "不认识的架构：$arch" >&2; exit 1 ;;
esac

if [ "$(uname -s)" != "Darwin" ]; then
  echo "注意：本脚本是为 macOS 写的，当前是 $(uname -s)。" >&2
  echo "      Windows 上直接跑：go run ./tools/mac/gate" >&2
fi

{
  echo "SkillM 门禁报告  $TS"
  echo "host: $(uname -s) $(uname -r) $arch   go: $(command -v go || echo 无)"
  echo

  if command -v go >/dev/null 2>&1; then
    echo "===== go test ./internal/... ====="
    go test ./internal/... 2>&1 | tail -25
    test_status=${PIPESTATUS[0]}
    echo
    echo "===== 门禁 ====="
    go run ./tools/mac/gate
    gate_status=$?
    if [ "$test_status" -ne 0 ]; then
      echo
      echo "!! 单元测试失败（exit ${test_status}）——这一条比门禁更硬，先修它。"
      exit 9
    fi
    exit "$gate_status"
  fi

  bin="$OUT/skillm-gate-darwin-$ARCH"
  if [ ! -x "$bin" ]; then
    if [ -f "$bin" ]; then
      chmod +x "$bin"
    else
      echo "找不到 $bin，也没有 Go 工具链。请把 bin/gate/ 一起拷过来。" >&2
      exit 1
    fi
  fi
  echo "===== 门禁（预编译）====="
  "$bin"
} 2>&1 | tee "$REPORT"

status=${PIPESTATUS[0]}
echo
echo "报告：$REPORT"
exit "$status"
