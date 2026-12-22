#!/usr/bin/env bash
# 交叉编译 Linux amd64 / arm64 便携版：
#   1. 输出到项目根目录 bin/（让源码目录里的 ./launch.sh 可以直接运行）
#   2. 同步到 dist/usb-ai-agent/ 并打 tar.gz（复制到 U 盘用）
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"

GO_BIN="${GO:-go}"
VERSION="$(cat VERSION 2>/dev/null || echo 0.1.2)"
OUT="dist/usb-ai-agent"

rm -rf "$OUT"
mkdir -p "$OUT/bin" bin

build() {
  local goarch="$1" outname="$2"
  echo "==> 编译 linux/$goarch -> bin/$outname"
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" "$GO_BIN" build \
    -trimpath -tags netgo \
    -ldflags "-s -w -X main.version=$VERSION" \
    -o "bin/$outname" .
  cp "bin/$outname" "$OUT/bin/$outname"
}

build amd64 usb-ai-agent-linux-amd64
build arm64 usb-ai-agent-linux-arm64

cp launch.sh README.md desktop_app.py "$OUT/"
rm -rf "$OUT/app"
cp -a app "$OUT/app"
chmod +x "$OUT/launch.sh" "$OUT/desktop_app.py" "$OUT/bin/"* bin/* launch.sh desktop_app.py

# 附带默认示例配置（不含 Key），用户首次运行时在终端/界面里填写即可
cp config.example.json "$OUT/config.example.json"

TARBALL="dist/usb-ai-agent-${VERSION}-linux.tar.gz"
rm -f dist/usb-ai-agent-*-linux.tar.gz
tar -czf "$TARBALL" -C dist usb-ai-agent

# 单文件自解压启动器：把运行时压缩包直接附加在脚本末尾（U 盘上只需要放这一个文件）
SELF="dist/usb-ai-agent.sh"
rm -f "$SELF"
sed "s/__VERSION__/$VERSION/g" packaging/selfextract.sh.in > "$SELF"
printf '\n%s\n' "__PAYLOAD_BELOW__" >> "$SELF"
tar -czf - -C "$OUT" . >> "$SELF"
chmod +x "$SELF"

echo
echo "构建完成:"
ls -lh bin/ "$TARBALL" "$SELF"
echo
echo "【单文件版 - 推荐放 U 盘】把 $SELF 复制到 U 盘任意目录，直接运行:"
echo "    ./usb-ai-agent.sh            （默认：桌面应用窗口）"
echo "    ./usb-ai-agent.sh -cli       （终端模式）"
echo "    ./usb-ai-agent.sh -web       （浏览器模式）"
echo "  首次运行会在同目录生成隐藏目录 .usb-ai-agent/（程序 + config.json + data/）"
echo
echo "【目录版】把 $OUT 整个目录复制到 U 盘根目录，运行里面的 ./launch.sh"
echo "桌面窗口运行: ./launch.sh            （默认，独立应用窗口内嵌对话界面）"
echo "终端模式运行: ./launch.sh -cli"
echo "浏览器模式:   ./launch.sh -web"
