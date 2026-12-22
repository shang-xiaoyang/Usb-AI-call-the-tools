# prebuilt/ —— 平台预编译静态二进制

这里的二进制由 `CGO_ENABLED=0` 构建，可直接用于便携版打包。`./build.sh` 默认直接使用它们生成目录版和单文件自解压版，因此本机不需要安装 Go。

| 文件 | 目标平台 | Go 版本 / 来源 | 大小 |
|---|---|---|---:|
| `usb-ai-agent-linux-amd64` | Linux x86_64（amd64） | 平台 `.deb` 提取（go1.13.8，0.1.5-8） | 6.8MB |
| `usb-ai-agent-linux-arm64` | Linux aarch64（arm64） | 平台 `.deb` 提取（go1.13.8，0.1.5-8） | 6.5MB |
| `usb-ai-agent-linux-loong64` | Linux loongarch64（龙芯） | 平台 `.deb` 提取（go1.15.6，0.1.5-8） | 5.7MB |
| `usb-ai-agent-linux-mips64el` | Linux mips64el（龙芯 MIPS64el） | 平台 `.deb` 提取（go1.13.8，0.1.5-7；本轮暂未重编） | 7.0MB |
| `usb-ai-agent-linux-sw64` | Linux sw_64（申威） | 平台 `.deb` 提取（go1.18.7 sw1.0.0-SP.1，0.1.5-8） | 7.4MB |

> 说明：amd64 / arm64 / loong64 / sw64 已从平台导出的 0.1.5-8 `.deb` 中提取 `/usr/lib/usb-ai-agent/bin/` 二进制替换；mips64el 本轮先保留 0.1.5-7 平台产物，待平台导出 0.1.5-8 `.deb` 后再同样提取替换并执行 `./build.sh`。

全部为 `CGO_ENABLED=0` 静态 ELF 可执行文件，不依赖目标系统动态库。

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
