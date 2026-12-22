#!/usr/bin/env bash
# U盘 AI 诊断助手启动脚本
# 默认打开独立桌面应用窗口（GTK WebKit2 嵌入对话界面，不依赖浏览器）
# 数据目录固定为本脚本所在目录（U 盘根目录）
#
# 用法:
#   ./launch.sh                 # 桌面应用窗口（默认）
#   ./launch.sh -cli            # 终端交互模式（不打开窗口）
#   ./launch.sh -cli "检查网络"  # 终端里单次执行一句话后退出
#   ./launch.sh -web            # 浏览器网页模式（可加 -port 7790 -no-open）
set -euo pipefail
DIR="$(cd "$(dirname "$(readlink -f "$0")")" && pwd)"

usage() {
  cat <<'EOF'
U盘 AI 诊断助手启动脚本

用法:
  ./launch.sh                 打开桌面应用窗口（默认，独立窗口内嵌对话界面）
  ./launch.sh -cli            终端交互模式（不打开窗口）
  ./launch.sh -cli "问题"     终端里单次执行一句话后退出
  ./launch.sh -web            浏览器网页模式（可追加 -port 7790 -no-open）
  ./launch.sh -version        显示版本号
  ./launch.sh -h              显示帮助

说明:
  - 桌面窗口使用系统 GTK3 + WebKit2 运行库；若当前环境没有图形界面或缺少 WebKit2，
    会自动提示并回退到浏览器网页模式。
  - 所有模式共用脚本所在目录下的 config.json 与 data/（会话、报告、审计日志）。
EOF
}

case "$(uname -s)" in
  Linux) ;;
  *) echo "当前仅提供 Linux 版本（检测到: $(uname -s)）" >&2; exit 1 ;;
esac

case "$(uname -m)" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  loongarch64|loong64) ARCH="loong64" ;;
  mips64|mips64el|mips64le) ARCH="mips64el" ;;
  sw_64|sw64|sunway) ARCH="sw64" ;;
  *) echo "不支持的 CPU 架构: $(uname -m)（支持 amd64 / arm64 / loong64 / mips64el / sw64）" >&2; exit 1 ;;
esac

MODE="app"
REST=()
for arg in "$@"; do
  case "$arg" in
    -app|--app|-desktop|--desktop|-gui|--gui) MODE="app" ;;
    -cli|--cli) MODE="cli" ;;
    -web|--web|-browser|--browser) MODE="web" ;;
    -h|--help) usage; exit 0 ;;
    *) REST+=("$arg") ;;
  esac
done

BIN="$DIR/bin/usb-ai-agent-linux-$ARCH"
HOME_DIR="${USB_AGENT_HOME:-$DIR}"
if [ ! -x "$BIN" ]; then
  # 兼容直接运行 dist/usb-ai-agent/bin/ 下的二进制
  if [ -x "$DIR/usb-ai-agent-linux-$ARCH" ]; then
    BIN="$DIR/usb-ai-agent-linux-$ARCH"
    HOME_DIR="$(dirname "$DIR")"
  elif [ -x "$DIR/dist/usb-ai-agent/bin/usb-ai-agent-linux-$ARCH" ]; then
    BIN="$DIR/dist/usb-ai-agent/bin/usb-ai-agent-linux-$ARCH"
  else
    echo "找不到对应架构的程序: $BIN" >&2
    echo "请先执行 ./build.sh 构建，或确认整个 usb-ai-agent 目录（含 bin/）已完整复制到 U 盘。" >&2
    exit 1
  fi
fi

# -version / --version 直接交给二进制
for arg in "${REST[@]:-}"; do
  if [ "$arg" = "-version" ] || [ "$arg" = "--version" ]; then
    exec "$BIN" -version
  fi
done

case "$MODE" in
  cli)
    exec "$BIN" -home "$HOME_DIR" -cli "${REST[@]}"
    ;;
  web)
    exec "$BIN" -home "$HOME_DIR" "${REST[@]}"
    ;;
  app)
    if [ "${#REST[@]}" -gt 0 ]; then
      echo "桌面窗口模式不接受额外参数：${REST[*]}" >&2
      echo "终端模式请用: ./launch.sh -cli [一句话]；浏览器模式请用: ./launch.sh -web [参数]" >&2
      exit 1
    fi
    DESKTOP="$DIR/desktop_app.py"
    if [ -f "$DESKTOP" ] && command -v python3 >/dev/null 2>&1; then
      LOG="${XDG_RUNTIME_DIR:-/tmp}/usb-ai-agent-desktop-$$.log"
      echo "正在打开桌面应用窗口…（关闭窗口即退出）"
      set +e
      python3 "$DESKTOP" --bin "$BIN" --home "$HOME_DIR" 2>"$LOG"
      rc=$?
      set -e
      if [ "$rc" -eq 0 ] || [ "$rc" -eq 130 ]; then
        rm -f "$LOG"
        exit "$rc"
      fi
      if [ -s "$LOG" ]; then
        grep -v -E 'vegl|find device|Theme parsing|accessibility bus' "$LOG" | tail -12 >&2 || true
      fi
      rm -f "$LOG"
      if [ "$rc" -eq 3 ]; then
        echo "当前环境无法创建桌面窗口（缺少图形界面或 GTK/WebKit2），改用浏览器打开界面…" >&2
        echo "（纯终端环境可改用: ./launch.sh -cli）" >&2
      else
        echo "桌面窗口启动失败（退出码 $rc），改用浏览器打开界面…" >&2
      fi
    else
      echo "未找到 python3 或 desktop_app.py，改用浏览器打开界面…" >&2
    fi
    # 回退：浏览器网页模式（默认端口 7788，自动打开默认浏览器）
    exec "$BIN" -home "$HOME_DIR"
    ;;
esac
