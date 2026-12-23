#!/usr/bin/env bash
# 构建 Linux 五架构便携版：amd64 / arm64 / loong64 / mips64el / sw64
#   默认优先使用 prebuilt/ 下由平台按最低 Go 版本编译好的静态二进制；
#   设置 REBUILD_FROM_SOURCE=1 时，对官方 Go 支持的架构从源码重新编译（sw64 仍使用 prebuilt）。
#   1. 输出到项目根目录 bin/（让源码目录里的 ./launch.sh 可以直接运行）
#   2. 同步到 dist/usb-ai-agent/ 并打 tar.gz（复制到 U 盘用）
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"

GO_BIN="${GO:-go}"
VERSION="$(cat VERSION 2>/dev/null || echo 0.1.5)"
PAYLOAD_TAG="${PAYLOAD_TAG:-${VERSION}-5arch-window7}"
OUT="dist/usb-ai-agent"
PREBUILT_DIR="${PREBUILT_DIR:-prebuilt}"
REBUILD_FROM_SOURCE="${REBUILD_FROM_SOURCE:-0}"
ARCHES="amd64 arm64 loong64 mips64el sw64"

rm -rf "$OUT"
mkdir -p "$OUT/bin" bin
rm -f bin/usb-ai-agent-linux-*

goarch_for() {
  case "$1" in
    amd64) echo "amd64" ;;
    arm64) echo "arm64" ;;
    loong64) echo "loong64" ;;
    mips64el) echo "mips64le" ;;
    *) echo "" ;;
  esac
}

compile_from_source() {
  local goarch="$1" outname="$2"
  echo "==> 从源码编译 linux/$goarch -> bin/$outname"
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" "$GO_BIN" build \
    -trimpath -tags netgo \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "bin/$outname" .
}

build_one() {
  local suffix="$1"
  local outname="usb-ai-agent-linux-$suffix"
  local prebuilt="$PREBUILT_DIR/$outname"
  if [ "$suffix" = "sw64" ] && [ -n "${SW64_BIN:-}" ]; then
    prebuilt="$SW64_BIN"
  fi
  local goarch
  goarch="$(goarch_for "$suffix")"

  if [ "$REBUILD_FROM_SOURCE" = "1" ] && [ -n "$goarch" ] && command -v "$GO_BIN" >/dev/null 2>&1; then
    compile_from_source "$goarch" "$outname"
  elif [ -f "$prebuilt" ]; then
    echo "==> 使用平台预编译产物 $suffix -> bin/$outname"
    cp "$prebuilt" "bin/$outname"
  elif [ -n "$goarch" ] && command -v "$GO_BIN" >/dev/null 2>&1; then
    compile_from_source "$goarch" "$outname"
  else
    echo "错误：找不到 $outname 的预编译产物（$prebuilt），且无法用 Go（$GO_BIN）编译该架构。" >&2
    echo "请将平台编译好的 $outname 放入 $PREBUILT_DIR/，或安装支持该架构的 Go 工具链。" >&2
    exit 1
  fi
  chmod +x "bin/$outname"
  cp "bin/$outname" "$OUT/bin/$outname"
}

for arch in $ARCHES; do
  build_one "$arch"
done

cp launch.sh README.md desktop_app.py "$OUT/"
rm -rf "$OUT/app"
cp -a app "$OUT/app"
chmod +x "$OUT/launch.sh" "$OUT/desktop_app.py" "$OUT/bin/"* bin/* launch.sh desktop_app.py

# 附带默认示例配置（不含 Key），用户首次运行时在终端/界面里填写即可
cp config.example.json "$OUT/config.example.json"

# U 盘桌面启动器：放在 U 盘上与 usb-ai-agent.sh 同级，双击即可打开桌面窗口
# Exec 用 %k 定位 .desktop 自身所在目录，因此不依赖固定挂载路径或绝对路径。
DESKTOP="dist/usb-ai-agent.desktop"
cp packaging/usb-ai-agent.desktop.in "$DESKTOP"
chmod +x "$DESKTOP"
cp "$DESKTOP" "$OUT/usb-ai-agent.desktop"
if command -v desktop-file-validate >/dev/null 2>&1; then
  if ! desktop-file-validate "$OUT/usb-ai-agent.desktop" >/dev/null; then
    echo "错误：生成的 usb-ai-agent.desktop 未通过 desktop-file-validate 校验" >&2
    exit 1
  fi
fi

TARBALL="dist/usb-ai-agent-${VERSION}-linux.tar.gz"
rm -f dist/usb-ai-agent-*-linux.tar.gz
tar -czf "$TARBALL" -C dist usb-ai-agent

# 单文件自解压启动器：把运行时压缩包直接附加在脚本末尾（U 盘上只需要放这一个文件）
SELF="dist/usb-ai-agent.sh"
rm -f "$SELF"
sed -e "s/__VERSION__/$VERSION/g" -e "s/__PAYLOAD_TAG__/${PAYLOAD_TAG}/g" packaging/selfextract.sh.in > "$SELF"
printf '\n%s\n' "__PAYLOAD_BELOW__" >> "$SELF"
tar -czf - -C "$OUT" . >> "$SELF"
chmod +x "$SELF"

echo
echo "构建完成:"
ls -lh bin/ "$TARBALL" "$SELF" "$DESKTOP"
echo
echo "【单文件版 - 推荐放 U 盘】把 $SELF 和 $DESKTOP 复制到 U 盘同一目录:"
echo "    双击 usb-ai-agent.desktop 桌面应用窗口（推荐；需允许启动/信任一次）"
echo "    ./usb-ai-agent.sh            （默认：桌面应用窗口；无 WebKit2 时自动用系统浏览器独立窗口）"
echo "    ./usb-ai-agent.sh -cli       （终端模式）"
echo "    ./usb-ai-agent.sh -web       （浏览器模式）"
echo "    ./usb-ai-agent.sh --install-desktop  （单独生成/重写并标记信任 usb-ai-agent.desktop）"
echo "  首次运行会在同目录生成隐藏目录 .usb-ai-agent/（程序 + config.json + data/）"
echo
echo "【目录版】把 $OUT 整个目录复制到 U 盘根目录，里面的 usb-ai-agent.desktop 可直接双击，或运行 ./launch.sh"
echo "桌面窗口运行: ./launch.sh            （默认，优先 GTK WebKit2；无 WebKit2 时自动用系统浏览器独立窗口）"
echo "终端模式运行: ./launch.sh -cli"
echo "浏览器模式:   ./launch.sh -web"
echo "生成桌面启动器: ./launch.sh --install-desktop"
