#!/usr/bin/env bash
# U盘 AI 诊断助手启动脚本
# 默认打开独立桌面应用窗口：优先 GTK3 + WebKit2 内嵌界面；
# 系统没有 WebKit2 时，自动改用系统浏览器（Chromium 系 --app 窗口或 Firefox 专用窗口）
# 以独立应用窗口形式打开（不显示标签栏/地址栏，也不要求系统安装 WebKit2）。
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
  ./launch.sh --install-desktop  在本目录生成 usb-ai-agent.desktop 桌面启动器
  ./launch.sh -version        显示版本号
  ./launch.sh -h              显示帮助

说明:
  - 桌面窗口优先使用系统 GTK3 + WebKit2（4.1/4.0）内嵌界面。
  - 系统没有 WebKit2 时，自动改用系统浏览器的独立应用窗口模式：
      Chromium 系浏览器使用 --app 模式（无标签栏/地址栏的独立窗口）；
      仅装有 Firefox 时使用专用 profile 隐藏工具栏打开独立窗口。
    关闭窗口后自动停止本地服务；只有两者都不可用时才回退到默认浏览器。
  - 可选环境变量：
      USB_AI_AGENT_WINDOW_BACKEND=auto|webkit|chromium|firefox|browser
      USB_AI_AGENT_BROWSER=/path/to/browser
      USB_AI_AGENT_BROWSER_PROFILE=/path/to/profile-dir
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
INSTALL_DESKTOP=0
REST=()
for arg in "$@"; do
  case "$arg" in
    -app|--app|-desktop|--desktop|-gui|--gui) MODE="app" ;;
    -cli|--cli) MODE="cli" ;;
    -web|--web|-browser|--browser) MODE="web" ;;
    --install-desktop|--create-desktop|--desktop-file) INSTALL_DESKTOP=1 ;;
    -h|--help) usage; exit 0 ;;
    *) REST+=("$arg") ;;
  esac
done

install_desktop_file() {
  local target="$DIR/usb-ai-agent.desktop"
  local tmp="$target.tmp.$$"
  if [ ! -w "$DIR" ]; then
    echo "无法写入桌面启动器：目录不可写 $DIR" >&2
    return 1
  fi
  cat > "$tmp" <<'DESKTOP_EOF'
[Desktop Entry]
Type=Application
Version=1.0
Name=U盘 AI 诊断助手
Name[en_US]=USB AI Diagnostic Assistant
Comment=Portable Linux AI troubleshooting assistant
Comment[zh_CN]=U盘 Linux AI 现场排查助手
Exec=/bin/sh -c "p=\\"\\$1\\"; p=\\"\\${p#file://}\\"; d=\\$(dirname \\"\\$p\\"); if [ -x \\"\\$d/usb-ai-agent.sh\\" ]; then exec \\"\\$d/usb-ai-agent.sh\\"; elif [ -x \\"\\$d/launch.sh\\" ]; then exec \\"\\$d/launch.sh\\"; elif [ -x \\"\\$d/usb-ai-agent/launch.sh\\" ]; then exec \\"\\$d/usb-ai-agent/launch.sh\\"; fi" _ %k
Icon=usb-ai-agent
Terminal=false
Categories=System;Utility;Monitor;
StartupNotify=true
StartupWMClass=usb-ai-agent
DESKTOP_EOF
  chmod +x "$tmp"
  mv -f "$tmp" "$target"
  if command -v gio >/dev/null 2>&1; then
    gio set "$target" metadata::trusted true 2>/dev/null || true
  fi
  echo "已生成桌面启动器: $target"
  echo "如文件管理器首次提示“不受信任的启动器”，请选择“允许启动/信任并启动”，之后可直接双击打开。"
}

if [ "$INSTALL_DESKTOP" = "1" ]; then
  install_desktop_file
  exit 0
fi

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


# ============================================================================
# 独立应用窗口回退（系统缺少 WebKit2 时使用）
#   - Chromium 系浏览器：--app=URL，独立无标签栏/地址栏窗口
#   - Firefox：专用 profile + userChrome.css 隐藏工具栏，独立应用窗口
# 仍由本脚本启动本地 Go 服务，窗口关闭后自动停止服务。
# ============================================================================

browser_parse_desktop_exec() {
  local f="$1" line w exe=""
  line="$(grep -m1 '^Exec=' "$f" 2>/dev/null || true)"
  line="${line#Exec=}"
  for w in $line; do
    case "$w" in
      %*|env|/usr/bin/env) continue ;;
      [A-Za-z_]*=*) continue ;;
      -*) continue ;;
      *) exe="$w"; break ;;
    esac
  done
  exe="${exe#\"}"
  exe="${exe%\"}"
  [ -n "$exe" ] || return 0
  case "$exe" in
    */*) ;;
    *) exe="$(command -v "$exe" 2>/dev/null || true)" ;;
  esac
  if [ -n "$exe" ] && [ -x "$exe" ]; then
    printf '%s' "$exe"
  fi
}

desktop_is_web_browser() {
  grep -Eq '^(Categories=.*WebBrowser|MimeType=.*x-scheme-handler/https?)' "$1" 2>/dev/null
}

browser_kind_of() {
  local s
  s="$(printf '%s' "$1" | tr 'A-Z' 'a-z')"
  case "$s" in
    *firefox*|*iceweasel*) printf 'firefox' ;;
    *chromium*|*chrome*|*msedge*|*microsoft-edge*|*brave*|*vivaldi*|*opera*|*360browser*|*browser360*|*qaxbrowser*|*uos-browser*|*ubrowser*|*deepin-browser*|*qqbrowser*|*sogou-browser*|*yandex*|*kylin-browser*) printf 'chromium' ;;
    *) printf '' ;;
  esac
}

detect_window_browsers() {
  CHROMIUM_BIN=""
  FIREFOX_BIN=""
  local name p f exe kind base desktop_id

  # 用户显式指定浏览器（调试或特殊环境）
  if [ -n "${USB_AI_AGENT_BROWSER:-}" ]; then
    p="$(command -v "$USB_AI_AGENT_BROWSER" 2>/dev/null || true)"
    if [ -z "$p" ] && [ -x "$USB_AI_AGENT_BROWSER" ]; then
      p="$USB_AI_AGENT_BROWSER"
    fi
    if [ -n "$p" ]; then
      case "$(browser_kind_of "$USB_AI_AGENT_BROWSER")" in
        firefox) FIREFOX_BIN="$p" ;;
        *) CHROMIUM_BIN="$p" ;;
      esac
      return 0
    fi
  fi

  for name in chromium chromium-browser google-chrome google-chrome-stable chrome \
              microsoft-edge microsoft-edge-stable brave-browser brave vivaldi vivaldi-stable \
              opera browser360 browser360-cn-stable 360browser qaxbrowser qaxbrowser-safe \
              uos-browser ubrowser deepin-browser qqbrowser sogou-browser yandex-browser; do
    p="$(command -v "$name" 2>/dev/null || true)"
    if [ -n "$p" ] && [ -x "$p" ]; then
      CHROMIUM_BIN="$p"
      break
    fi
  done
  if [ -z "$CHROMIUM_BIN" ]; then
    for p in \
      /opt/google/chrome/chrome \
      /opt/microsoft/msedge/msedge \
      /opt/brave.com/brave/brave-browser \
      /opt/vivaldi/vivaldi \
      /usr/lib/chromium/chromium \
      /usr/lib64/chromium-browser/chromium-browser \
      /snap/bin/chromium \
      /snap/bin/chromium-browser \
      /var/lib/flatpak/exports/bin/org.chromium.Chromium; do
      if [ -x "$p" ]; then
        CHROMIUM_BIN="$p"
        break
      fi
    done
  fi

  for name in firefox firefox-esr iceweasel; do
    p="$(command -v "$name" 2>/dev/null || true)"
    if [ -n "$p" ] && [ -x "$p" ]; then
      FIREFOX_BIN="$p"
      break
    fi
  done
  if [ -z "$FIREFOX_BIN" ]; then
    for p in /usr/lib/firefox/firefox /usr/lib64/firefox/firefox /opt/firefox/firefox /snap/bin/firefox /var/lib/flatpak/exports/bin/org.mozilla.firefox; do
      if [ -x "$p" ]; then
        FIREFOX_BIN="$p"
        break
      fi
    done
  fi

  # 默认浏览器可能安装在 /opt 等不在 PATH 的目录（如国产 Chromium 系浏览器）
  desktop_id=""
  if command -v xdg-settings >/dev/null 2>&1; then
    desktop_id="$(xdg-settings get default-web-browser 2>/dev/null || true)"
  fi
  if [ -z "$desktop_id" ] && command -v xdg-mime >/dev/null 2>&1; then
    desktop_id="$(xdg-mime query default x-scheme-handler/http 2>/dev/null || true)"
  fi
  if [ -n "$desktop_id" ]; then
    for base in "${XDG_DATA_HOME:-${HOME:-/tmp}/.local/share}" /usr/local/share /usr/share \
                /var/lib/flatpak/exports/share "${HOME:-/tmp}/.local/share/flatpak/exports/share" \
                /var/lib/snapd/desktop; do
      f="$base/applications/$desktop_id"
      if [ -f "$f" ]; then
        exe="$(browser_parse_desktop_exec "$f")"
        kind="$(browser_kind_of "$desktop_id $exe")"
        if [ "$kind" = "firefox" ] && [ -z "$FIREFOX_BIN" ] && [ -n "$exe" ]; then
          FIREFOX_BIN="$exe"
        elif [ "$kind" = "chromium" ] && [ -z "$CHROMIUM_BIN" ] && [ -n "$exe" ]; then
          CHROMIUM_BIN="$exe"
        fi
        break
      fi
    done
  fi

  # 最后扫描已安装桌面入口中已知的 Chromium 系浏览器
  if [ -z "$CHROMIUM_BIN" ]; then
    for base in "${XDG_DATA_HOME:-${HOME:-/tmp}/.local/share}/applications" \
                /usr/local/share/applications /usr/share/applications \
                /var/lib/flatpak/exports/share/applications \
                "${HOME:-/tmp}/.local/share/flatpak/exports/share/applications" \
                /var/lib/snapd/desktop/applications; do
      [ -d "$base" ] || continue
      for f in "$base"/*.desktop; do
        [ -f "$f" ] || continue
        desktop_id="$(basename "$f")"
        [ "$(browser_kind_of "$desktop_id")" = "chromium" ] || continue
        desktop_is_web_browser "$f" || continue
        exe="$(browser_parse_desktop_exec "$f")"
        if [ -n "$exe" ]; then
          CHROMIUM_BIN="$exe"
          break 2
        fi
      done
    done
  fi
}

browser_profile_dir() {
  local name="$1" base candidate
  if [ -n "${USB_AI_AGENT_BROWSER_PROFILE:-}" ]; then
    candidate="$USB_AI_AGENT_BROWSER_PROFILE/$name"
    if mkdir -p "$candidate" 2>/dev/null && [ -w "$candidate" ]; then
      printf '%s' "$candidate"
      return 0
    fi
  fi
  for base in \
    "${XDG_CACHE_HOME:-${HOME:-/tmp}/.cache}/usb-ai-agent" \
    "${XDG_RUNTIME_DIR:-/tmp}/usb-ai-agent-${UID:-$(id -u)}" \
    "/tmp/usb-ai-agent-${UID:-$(id -u)}"; do
    candidate="$base/$name"
    if mkdir -p "$candidate" 2>/dev/null && [ -w "$candidate" ]; then
      printf '%s' "$candidate"
      return 0
    fi
  done
  return 1
}

prepare_firefox_profile() {
  local profile="$1"
  mkdir -p "$profile/chrome" || return 1
  cat > "$profile/user.js" <<'EOF'
user_pref("browser.tabs.inTitlebar", 0);
user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("browser.startup.page", 0);
user_pref("browser.aboutwelcome.enabled", false);
user_pref("browser.sessionstore.resume_from_crash", false);
user_pref("browser.sessionstore.max_resumed_crashes", -1);
user_pref("browser.tabs.warnOnClose", false);
user_pref("browser.warnOnQuit", false);
user_pref("datareporting.policy.dataSubmissionEnabled", false);
user_pref("toolkit.telemetry.enabled", false);
user_pref("app.update.auto", false);
user_pref("startup.homepage_welcome_url", "");
user_pref("startup.homepage_welcome_url.additional", "");
user_pref("browser.laterrun.enabled", false);
EOF
  cat > "$profile/chrome/userChrome.css" <<'EOF'
/* 隐藏标签栏/菜单栏/地址栏/书签栏，保留系统窗口标题栏，近似独立应用窗口 */
#navigator-toolbox { display: none !important; }
EOF
}

cleanup_browser_window() {
  local i
  if [ -n "${BROWSER_PID:-}" ]; then
    if kill -0 "$BROWSER_PID" 2>/dev/null; then
      kill "$BROWSER_PID" 2>/dev/null || true
      for i in 1 2 3 4 5 6 7 8 9 10; do
        kill -0 "$BROWSER_PID" 2>/dev/null || break
        sleep 0.1
      done
      if kill -0 "$BROWSER_PID" 2>/dev/null; then
        kill -9 "$BROWSER_PID" 2>/dev/null || true
      fi
    fi
    wait "$BROWSER_PID" 2>/dev/null || true
    BROWSER_PID=""
  fi
  if [ -n "${SERVER_PID:-}" ]; then
    if kill -0 "$SERVER_PID" 2>/dev/null; then
      kill "$SERVER_PID" 2>/dev/null || true
      for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        kill -0 "$SERVER_PID" 2>/dev/null || break
        sleep 0.1
      done
      if kill -0 "$SERVER_PID" 2>/dev/null; then
        kill -9 "$SERVER_PID" 2>/dev/null || true
      fi
    fi
    wait "$SERVER_PID" 2>/dev/null || true
    SERVER_PID=""
  fi
  if [ -n "${SERVER_LOG:-}" ]; then
    rm -f "$SERVER_LOG" 2>/dev/null || true
    SERVER_LOG=""
  fi
  if [ -n "${BROWSER_LOG:-}" ]; then
    rm -f "$BROWSER_LOG" 2>/dev/null || true
    BROWSER_LOG=""
  fi
  trap - INT TERM HUP EXIT 2>/dev/null || true
}

run_browser_window() {
  local label="$1"
  shift
  : > "$BROWSER_LOG" 2>/dev/null || true
  echo "正在打开独立应用窗口（$label）…（关闭窗口即退出）"
  "$@" > "$BROWSER_LOG" 2>&1 &
  BROWSER_PID=$!

  # 观察约 1 秒：参数不支持、缺库等启动失败通常会立即退出
  local i rc
  for i in 1 2 3 4 5; do
    sleep 0.2
    if ! kill -0 "$BROWSER_PID" 2>/dev/null; then
      rc=0
      wait "$BROWSER_PID" 2>/dev/null || rc=$?
      BROWSER_PID=""
      if [ "$rc" -eq 0 ]; then
        # 浏览器把窗口交给已有/后台进程后自身退出：保持本地服务直到收到退出信号
        echo "界面窗口已打开（浏览器进程已转入后台），关闭窗口后可按 Ctrl+C 结束本地服务…" >&2
        wait "$SERVER_PID" 2>/dev/null || true
        return 0
      fi
      if [ -s "$BROWSER_LOG" ]; then
        tail -n 6 "$BROWSER_LOG" >&2 || true
      fi
      return 1
    fi
  done

  # 浏览器进程存活期间同时看护本地服务；窗口关闭（进程退出）即返回
  while kill -0 "$BROWSER_PID" 2>/dev/null; do
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      echo "本地服务已退出，正在关闭窗口…" >&2
      kill "$BROWSER_PID" 2>/dev/null || true
      wait "$BROWSER_PID" 2>/dev/null || true
      BROWSER_PID=""
      return 1
    fi
    sleep 0.25
  done
  rc=0
  wait "$BROWSER_PID" 2>/dev/null || rc=$?
  BROWSER_PID=""
  if [ "$rc" -ne 0 ]; then
    if [ -s "$BROWSER_LOG" ]; then
      tail -n 6 "$BROWSER_LOG" >&2 || true
    fi
    return 1
  fi
  return 0
}

start_chromium_window() {
  local url="$1" profile
  profile="$(browser_profile_dir chromium-profile)" || return 1
  local args=(
    "--app=$url"
    "--user-data-dir=$profile"
    "--no-first-run"
    "--no-default-browser-check"
    "--disable-background-mode"
    "--disable-sync"
    "--password-store=basic"
    "--window-size=800,600"
    "--class=usb-ai-agent"
    "--name=usb-ai-agent"
  )
  if [ "$(id -u)" = "0" ]; then
    args+=("--no-sandbox")
  fi
  run_browser_window "Chromium 应用模式" "$CHROMIUM_BIN" "${args[@]}"
}

start_firefox_window() {
  local url="$1" profile
  profile="$(browser_profile_dir firefox-profile)" || return 1
  prepare_firefox_profile "$profile" || return 1
  local -a common=(
    --profile "$profile"
    --new-window "$url"
    --width 800
    --height 600
  )
  if [ -n "${DISPLAY:-}" ]; then
    # 与 WebKit 窗口一致，优先走 X11/XWayland：部分国产桌面 Wayland 下
    # Firefox 新实例（独立 profile）会崩溃；X11 下带独立 profile 启动更稳定。
    if run_browser_window "Firefox 专用窗口" env \
        XDG_SESSION_TYPE=x11 GDK_BACKEND=x11 MOZ_ENABLE_WAYLAND=0 \
        "$FIREFOX_BIN" --new-instance "${common[@]}"; then
      return 0
    fi
    # 老版本 Firefox 不支持 --new-instance 时，不同 profile 仍会启动独立实例
    run_browser_window "Firefox 专用窗口" env \
      XDG_SESSION_TYPE=x11 GDK_BACKEND=x11 MOZ_ENABLE_WAYLAND=0 \
      "$FIREFOX_BIN" "${common[@]}"
  else
    if run_browser_window "Firefox 专用窗口" "$FIREFOX_BIN" --new-instance "${common[@]}"; then
      return 0
    fi
    run_browser_window "Firefox 专用窗口" "$FIREFOX_BIN" "${common[@]}"
  fi
}

try_browser_window() {
  local bin="$1" home="$2"
  local preferred="${USB_AI_AGENT_WINDOW_BACKEND:-auto}"
  detect_window_browsers

  if [ "$preferred" = "chromium" ]; then
    FIREFOX_BIN=""
  elif [ "$preferred" = "firefox" ]; then
    CHROMIUM_BIN=""
  fi

  if [ -z "$CHROMIUM_BIN" ] && [ -z "$FIREFOX_BIN" ]; then
    echo "未找到可用的 Chromium 系浏览器或 Firefox，无法以独立应用窗口打开。" >&2
    return 1
  fi

  local runtime="${XDG_RUNTIME_DIR:-/tmp}"
  SERVER_LOG="$(mktemp "$runtime/usb-ai-agent-server-XXXXXX.log" 2>/dev/null || mktemp /tmp/usb-ai-agent-server-XXXXXX.log)"
  BROWSER_LOG="$(mktemp "$runtime/usb-ai-agent-browser-XXXXXX.log" 2>/dev/null || mktemp /tmp/usb-ai-agent-browser-XXXXXX.log)"
  SERVER_PID=""
  BROWSER_PID=""

  trap 'cleanup_browser_window; exit 130' INT
  trap 'cleanup_browser_window; exit 143' TERM
  trap 'cleanup_browser_window; exit 129' HUP
  trap 'cleanup_browser_window' EXIT

  "$bin" -home "$home" -port 0 -no-open > "$SERVER_LOG" 2>&1 &
  SERVER_PID=$!

  local url="" i
  for ((i=0; i<50; i++)); do
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      break
    fi
    url="$(grep -o -m1 'http://127\.0\.0\.1:[0-9]\+' "$SERVER_LOG" 2>/dev/null | head -n1 || true)"
    [ -n "$url" ] && break
    sleep 0.1
  done
  if [ -z "$url" ]; then
    echo "本地服务未能启动：" >&2
    tail -n 8 "$SERVER_LOG" >&2 || true
    cleanup_browser_window
    return 1
  fi

  # 等待本地端口就绪（部分极简系统没有 /dev/tcp 也不影响，浏览器启动本身需要时间）
  local port="${url##*:}"
  for ((i=0; i<20; i++)); do
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
      break
    fi
    if (exec 3<>"/dev/tcp/127.0.0.1/$port") 2>/dev/null; then
      break
    fi
    sleep 0.1
  done

  if [ -n "$CHROMIUM_BIN" ]; then
    if start_chromium_window "$url"; then
      cleanup_browser_window
      return 0
    fi
    if [ -n "$FIREFOX_BIN" ]; then
      echo "Chromium 应用窗口启动失败，尝试 Firefox 专用窗口…" >&2
    fi
  fi
  if [ -n "$FIREFOX_BIN" ]; then
    if start_firefox_window "$url"; then
      cleanup_browser_window
      return 0
    fi
  fi

  cleanup_browser_window
  return 1
}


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
    WINDOW_BACKEND="${USB_AI_AGENT_WINDOW_BACKEND:-auto}"
    DESKTOP="$DIR/desktop_app.py"
    use_webkit=0
    case "$WINDOW_BACKEND" in
      auto|webkit) use_webkit=1 ;;
    esac
    if [ "$use_webkit" = "1" ] && [ -f "$DESKTOP" ] && command -v python3 >/dev/null 2>&1; then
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
        echo "当前系统未提供可用的 GTK/WebKit2，尝试使用系统浏览器的独立应用窗口…" >&2
      else
        echo "桌面窗口启动失败（退出码 $rc），尝试使用系统浏览器的独立应用窗口…" >&2
      fi
    elif [ "$use_webkit" = "1" ]; then
      echo "未找到 python3 或 desktop_app.py，尝试使用系统浏览器的独立应用窗口…" >&2
    fi

    # 无 WebKit2 / Python 时：用系统浏览器的独立应用窗口模式（Chromium --app / Firefox 专用窗口）
    if [ "$WINDOW_BACKEND" != "webkit" ]; then
      if [ -n "${DISPLAY:-}" ] || [ -n "${WAYLAND_DISPLAY:-}" ]; then
        if try_browser_window "$BIN" "$HOME_DIR"; then
          exit 0
        fi
        echo "未能使用系统浏览器打开独立应用窗口，改用默认浏览器打开界面…" >&2
      else
        echo "未检测到图形桌面（DISPLAY / WAYLAND_DISPLAY 均未设置），无法打开窗口。" >&2
        echo "（纯终端环境可改用: ./launch.sh -cli；远程访问可用: ./launch.sh -web -no-open）" >&2
      fi
    fi
    # 最后回退：浏览器网页模式（默认端口 7788，自动打开默认浏览器）
    exec "$BIN" -home "$HOME_DIR"
    ;;
esac
