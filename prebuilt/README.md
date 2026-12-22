# prebuilt/ —— 平台预编译静态二进制

这里的 5 个二进制由打包平台按目标系统最低 Go 版本构建，来源于平台导出的
`usb-ai-agent_0.1.5-2_<arch>.deb`（路径为包内 `/usr/lib/usb-ai-agent/bin/`，版本 0.1.5）。
`./build.sh` 默认直接使用它们生成目录版和单文件自解压版，因此本机不需要安装 Go，也能保证
各架构与最低版本目标系统一致。

| 文件 | 目标平台 | 平台 Go 版本 | 大小 |
|---|---|---|---|
| `usb-ai-agent-linux-amd64` | Linux x86_64（amd64） | go1.13.8 | 6.6MB |
| `usb-ai-agent-linux-arm64` | Linux aarch64（arm64） | go1.13.8 | 6.4MB |
| `usb-ai-agent-linux-loong64` | Linux loongarch64（龙芯） | go1.15.6 | 5.6MB |
| `usb-ai-agent-linux-mips64el` | Linux mips64el（龙芯 MIPS64el） | go1.13.8 | 6.9MB |
| `usb-ai-agent-linux-sw64` | Linux sw_64（申威） | go1.18.7 sw1.0.0-SP.1 | 7.2MB |

全部为 `CGO_ENABLED=0` 静态 ELF 可执行文件，不依赖目标系统的动态库。

校验：

```bash
sha256sum -c prebuilt/SHA256SUMS
```

说明：

- 默认 `./build.sh` 优先打包这里的预编译产物；
- 需要从源码重新编译时执行 `REBUILD_FROM_SOURCE=1 ./build.sh`，会用本地 Go 重新编译
  amd64 / arm64 / loong64 / mips64el 四个架构（Go 版本需 ≥ 1.13，loong64 需支持该目标），
  sw64 仍使用 `prebuilt/usb-ai-agent-linux-sw64`（可通过 `SW64_BIN` 覆盖路径）；
- `prebuilt/` 中的二进制不进入 Debian 源码包（`debian/rules` 始终从源码构建）。
