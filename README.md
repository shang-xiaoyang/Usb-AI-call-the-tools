# U 盘 AI 诊断助手（usb-ai-agent）

一款可以放进 U 盘的 Linux 现场排查工具：插到有问题但能联网（或可访问内网模型/本机 Ollama）的 Linux 机器上，运行一个脚本弹出一个**独立桌面应用窗口**（优先用系统 GTK3 + WebKit2 内嵌完整对话界面；系统没有 WebKit2 时自动改用系统 Chromium / Firefox 的独立应用窗口模式，同样是一个独立窗口而不是浏览器标签页），接入任意兼容的大模型 API，让 AI 读取系统信息、分析日志、检查服务与网络并执行诊断命令；会话、诊断报告和审计日志自动保存回 U 盘。

- **U 盘只需放脚本，可双击桌面图标启动**：`dist/usb-ai-agent.sh`（约 13MB）是自解压单文件启动器，内置 **Linux amd64 + arm64 + loong64（龙芯）+ mips64el（龙芯 MIPS64el）+ sw64（申威）** 五套程序和桌面窗口脚本，**同一份脚本可在这些架构上直接运行**；构建同时生成 `dist/usb-ai-agent.desktop`，与脚本放在 U 盘同一目录即可双击启动，不依赖固定挂载路径。
- **默认独立桌面窗口（无 WebKit2 也能开窗）**：优先用 GTK 3 + WebKit2 嵌入现有网页界面；如果目标机没有 WebKit2 或 Python3，自动改用系统浏览器的独立应用窗口模式 —— Chromium 系浏览器使用 `--app`（无标签栏、无地址栏的独立窗口），只装了 Firefox 时使用专用 profile 隐藏工具栏打开独立窗口，**无需额外安装 WebKit2**。默认 800×600、可自由缩放；支持深色 / 浅色主题一键切换；字体与字号跟随系统设置。
- **三种使用方式**：桌面应用窗口（默认，`-app`）、终端 CLI（`-cli`）、浏览器网页（`-web`）；桌面窗口优先 WebKit2，缺失时自动使用系统浏览器独立窗口，只有无图形桌面或完全没有可用浏览器时才回退普通浏览器/CLI。
- **多种模型与协议**：内置 DeepSeek、智谱 GLM、Kimi、通义千问、OpenAI GPT、xAI Grok、Anthropic Claude、Ollama 预设，支持 OpenAI 兼容（`/chat/completions`）与 Anthropic Messages（`/v1/messages`）两种格式，均可自定义 Base URL / 模型 / 中转网关。
- **四种权限模式**：只读诊断 / 询问模式 / 自主模式 / 完全访问；危险操作交互确认，灾难性命令任何模式下强制拦截，所有工具调用写入审计日志。
- **上下文落在 U 盘**：配置、会话 JSONL、Markdown 诊断报告、审计日志都写在程序目录（单文件版为脚本旁的 `.usb-ai-agent/`），支持断电/拔盘后恢复最近记录。

当前版本：`v0.1.5`

## 目录

- [功能总览](#功能总览)
- [支持架构与依赖说明](#支持架构与依赖说明)
- [快速开始](#快速开始)
- [运行方式与命令行参数](#运行方式与命令行参数)
- [首次配置与模型接入](#首次配置与模型接入)
- [权限模式与安全机制](#权限模式与安全机制)
- [内置诊断工具](#内置诊断工具)
- [数据存储与隐私](#数据存储与隐私)
- [配置参考（config.json）](#配置参考configjson)
- [界面与交互](#界面与交互)
- [构建、开发与测试](#构建开发与测试)
- [项目结构](#项目结构)
- [安全设计与已知限制](#安全设计与已知限制)
- [常见问题 FAQ](#常见问题-faq)
- [仓库地址](#仓库地址)

---

## 功能总览

| 模块 | 能力 |
|---|---|
| 运行形态 | 独立桌面应用窗口（优先 GTK 3 + WebKit2；无 WebKit2 时自动用系统 Chromium/Firefox 独立应用窗口）、终端 CLI、浏览器网页界面；三种模式共用配置与数据 |
| 模型接入 | 9 个服务商预设 + 自定义接口；OpenAI 兼容 / Anthropic 两种 API 格式；流式输出；工具调用；测试连接；拉取模型列表 |
| 网络能力 | 支持 HTTP/HTTPS/SOCKS5 代理、环境变量代理、自签名 TLS 网关跳过校验；支持本地 Ollama 离线兜底 |
| 权限控制 | 只读诊断 / 询问模式 / 自主模式 / 完全访问；只读命令白名单；危险命令确认弹窗；灾难性命令强制拦截 |
| 诊断工具 | 系统信息、服务状态、进程、网络、日志、文件读取/写入/列举/搜索、Shell 命令、Markdown 报告 |
| 会话与上下文 | 每会话一个 JSONL、追加写入 + fsync、历史会话列表与恢复、按模型上下文窗口估算 tokens 裁剪、中断工具调用占位修复 |
| 报告与审计 | 通过 `write_report` 生成 Markdown 报告到 `data/reports/`；工具执行写入 `data/audit.log` |
| 界面 | 深色/浅色主题、跟随系统字体与字号、响应式布局、工具调用卡片、思考过程可折叠/展开/隐藏（逐条点击开关）、模型上下文/输出默认参数、代码块复制、确认弹窗 |
| 便携发布 | 单文件自解压启动器（内置 amd64/arm64/loong64/mips64el/sw64 五架构静态二进制、桌面脚本与 WebKit2 typelib）；目录版；tar.gz 压缩包 |
| 自测能力 | Go 单元测试 + 端到端测试；`dev/mockllm.py` 本地 Mock 模型服务 |

---

## 支持架构与依赖说明

### 1. 单文件脚本是否全架构共用？

**结论：单文件脚本 `usb-ai-agent.sh` 本身是架构无关的 shell 脚本，内置 `linux/amd64`（x86_64）、`linux/arm64`（aarch64）、`linux/loong64`（loongarch64）、`linux/mips64el`（龙芯 MIPS64el）和 `linux/sw64`（申威）五套静态二进制，同一份文件可在这些架构的 Linux 机器上直接运行。不支持 Windows / macOS。**

| 平台 / 架构 | 是否支持 | 说明 |
|---|---|---|
| Linux x86_64（amd64） | ✅ | 自动选择 `usb-ai-agent-linux-amd64`；来自平台预编译（Go 1.13.8） |
| Linux aarch64（arm64） | ✅ | 自动选择 `usb-ai-agent-linux-arm64`；来自平台预编译（Go 1.13.8）；已在麒麟 V11 + 飞腾 arm64 桌面实测 |
| Linux loongarch64（loong64，龙芯） | ✅ | 自动选择 `usb-ai-agent-linux-loong64`；来自平台预编译（Go 1.15.6）；桌面窗口优先 GTK3/WebKit2GTK，缺失时用系统 Chromium/Firefox 独立应用窗口 |
| Linux mips64el（龙芯 MIPS64el） | ✅ | `uname -m` 为 `mips64` / `mips64el` / `mips64le` 均可识别，自动选择 `usb-ai-agent-linux-mips64el`；来自平台预编译（Go 1.13.8）；桌面窗口优先 GTK3/WebKit2GTK，缺失时用系统 Chromium/Firefox 独立应用窗口 |
| Linux sw_64（申威） | ✅ | `uname -m` 为 `sw_64` / `sw64` / `sunway` 均可识别，自动选择 `usb-ai-agent-linux-sw64`；来自平台预编译（Go 1.18.7 sw1.0.0-SP.1）；桌面窗口优先 GTK3/WebKit2GTK，缺失时用系统 Chromium/Firefox 独立应用窗口 |
| 其他 Linux 架构（armv7、riscv64 等） | ❌ | 当前发行包未内置对应二进制；报“不支持的 CPU 架构”。可用对应架构的 Go 工具链自行交叉编译（核心代码仅用 Go 标准库） |
| Windows / macOS | ❌ | 启动器是 bash 脚本、二进制为 Linux ELF，且工具链针对 Linux 系统诊断设计 |

运行时的选择逻辑：

1. 外层 `usb-ai-agent.sh` 是 bash + 自解压 payload，不区分 CPU 架构；
2. 首次运行（或 payload 版本变化）把五个架构的二进制、`launch.sh`、`desktop_app.py`、`app/` 一起解压到脚本旁的隐藏目录 `.usb-ai-agent/`；
3. `launch.sh` 用 `uname -m` 判断当前架构并选择对应二进制：
   - `x86_64` / `amd64` → `amd64`
   - `aarch64` / `arm64` → `arm64`
   - `loongarch64` / `loong64` → `loong64`
   - `mips64` / `mips64el` / `mips64le` → `mips64el`
   - `sw_64` / `sw64` / `sunway` → `sw64`

因此，**同一块 U 盘 / 同一个 `usb-ai-agent.sh` 可以同时用于 x86_64、arm64、loong64、mips64el 和 sw64 的 Linux 机器**，无需准备多份脚本；只有存放的 `.usb-ai-agent/` 会被该版本覆盖更新（保留 `config.json` 和 `data/`）。

### 平台预编译二进制与五架构说明

Go 官方工具链不包含申威 `sw_64` 后端。`prebuilt/` 中 amd64 / arm64 / loong64 / sw64 已从平台导出的 0.1.5-8 `.deb` 中提取最新二进制替换（含多会话后台并行、图片/文件附件、模型思考强度、窗口图标修复等改动）；mips64el 本轮暂保留 0.1.5-7 平台产物，待平台导出 0.1.5-8 `.deb` 后再更新：

| 文件 | 目标架构 | Go 版本 | 来源 |
|---|---|---|---|
| `prebuilt/usb-ai-agent-linux-amd64` | x86_64 | go1.13.8 | 平台 `.deb` 提取（0.1.5-8） |
| `prebuilt/usb-ai-agent-linux-arm64` | aarch64 | go1.13.8 | 平台 `.deb` 提取（0.1.5-8） |
| `prebuilt/usb-ai-agent-linux-loong64` | loongarch64 | go1.15.6 | 平台 `.deb` 提取（0.1.5-8） |
| `prebuilt/usb-ai-agent-linux-mips64el` | mips64el | go1.13.8 | 平台 `.deb` 提取（0.1.5-7，本轮暂未重编） |
| `prebuilt/usb-ai-agent-linux-sw64` | sw_64 | go1.18.7 sw1.0.0-SP.1 | 平台 `.deb` 提取（0.1.5-8） |

- 5 个二进制均为 `CGO_ENABLED=0` 静态 ELF 可执行文件，版本号 0.1.5，不依赖目标系统动态库；校验值见 `prebuilt/SHA256SUMS`（在项目根目录执行 `sha256sum -c prebuilt/SHA256SUMS`）。
- 默认 `./build.sh` 直接打包 `prebuilt/` 中的产物（优先于源码编译）；需要从源码重新编译时执行 `REBUILD_FROM_SOURCE=1 ./build.sh`，会编译 amd64 / arm64 / loong64 / mips64el 四个架构，sw64 仍使用预编译产物（也可用 `SW64_BIN=/path/to/usb-ai-agent-linux-sw64` 覆盖）。
- 若后续代码更新需要重新生成某架构二进制，可在对应架构/平台重新打 `.deb` 后从包内 `/usr/lib/usb-ai-agent/bin/` 取出替换 `prebuilt/` 中对应文件，或使用支持该架构的 Go 工具链；替换后执行 `./build.sh` 即可重新生成五架构单文件脚本。

### 2. 依赖情况

核心程序是纯 Go 标准库实现、`CGO_ENABLED=0` 静态编译的二进制，**目标机不需要安装 Go、glibc 开发库或 Python 即可运行 CLI 与网页/HTTP 服务**。不同使用方式的依赖如下：

| 组件 / 模式 | 依赖 | 缺失时的表现 |
|---|---|---|
| 单文件自解压 `usb-ai-agent.sh` | Linux + bash + 常见基础命令：`readlink`、`dirname`、`uname`、`awk`、`tail`、`tar`、`gzip`、`mkdir`、`chmod`、`cat`；脚本所在目录可写且允许执行（非 `noexec`），可用空间约 40MB | 解压失败并给出提示；极少数组件缺失的 initramfs/嵌入式系统可改用目录版或自行解压 |
| 核心二进制（CLI / 本地服务） | 仅 Linux 内核（amd64/arm64/loong64/mips64el/sw64）；无外部动态库、无 Go 运行时、无网络资源（前端 HTML/CSS/JS 已内嵌） | — |
| 桌面应用窗口（首选 WebKit2） | Python 3.6+ + PyGObject（`python3-gi`）+ GTK 3（含 `Gtk 3.0` typelib，常见包名 `gir1.2-gtk-3.0`）+ WebKit2GTK 运行库：优先 **4.1**（`libwebkit2gtk-4.1-0` / `libwebkit2gtk-4.1.so.0`），兼容 **4.0**（含 2.28.x 版本，如 `libwebkit2gtk-4.0-37` / `libwebkit2gtk-4.0.so.37`）+ 图形桌面（X11 或 Wayland，推荐有 XWayland） | `desktop_app.py` 退出码 3，`launch.sh` 自动转用下一行的系统浏览器独立应用窗口（无需 WebKit2）；也可直接用 `-cli` 或 `-web -no-open` |
| 系统浏览器独立应用窗口（无 WebKit2 回退） | 图形桌面（`DISPLAY` 或 `WAYLAND_DISPLAY`）+ 以下任一：Chromium 系浏览器（Chrome / Chromium / Edge / Brave / Vivaldi / 360 / 奇安信 / 统信 / QQ / 搜狗等 Chromium 内核浏览器，或系统默认浏览器），或 Firefox / Firefox ESR；**不依赖 Python3、GTK、WebKit2** | 找不到可用浏览器时，`launch.sh` 自动回退到普通浏览器网页模式；无图形桌面时回退网页服务 / CLI |
| 浏览器网页模式 | 一个可用的现代浏览器；`xdg-open`（用于自动打开，非必需，可加 `-no-open` 手动访问 127.0.0.1 地址） | 服务仍会启动并在终端打印地址，可手动打开或 SSH 端口转发 |
| 桌面窗口的 WebKit2 GI 绑定 | 项目已随包携带 `app/typelibs/`，同时包含 **4.1**（`WebKit2-4.1`、`WebKit2WebExtension-4.1`、`JavaScriptCore-4.1`、`Soup-3.0`）和 **4.0**（`WebKit2-4.0`、`WebKit2WebExtension-4.0`、`JavaScriptCore-4.0`、`Soup-2.4`、`SoupGNOME-2.4`）两套 typelib，约 830KB | 4.1/4.0 系统均无需单独安装 `gir1.2-webkit2-4.1` / `gir1.2-webkit2-4.0`；`desktop_app.py` 会按本机实际 WebKit2 运行库版本检查对应 typelib，缺失时自动启用随包目录。但 **`libwebkit2gtk-*.so` 运行库和 GTK3 必须由系统提供**（typelib 只是 GI 元数据，不含 `.so` 共享库） |
| 模型 API 访问 | 能访问所填 API Base URL 的网络（或本机/内网模型服务/Ollama）；需要代理时可在设置或环境变量中配置 | 连接测试/对话会返回网络错误提示 |

#### 桌面窗口依赖安装参考（Debian / Ubuntu / 麒麟等 apt 系）

```bash
# 大多数桌面发行版已预装；精简系统缺失时可安装：
sudo apt install python3 python3-gi gir1.2-gtk-3.0 libwebkit2gtk-4.1-0
# 项目已自带 WebKit2 typelib；若系统包可用，也可安装：
# sudo apt install gir1.2-webkit2-4.1
```

> 说明：麒麟/UOS/Ubuntu 等带桌面的系统通常已经具备 Python3 + PyGObject + GTK3 + WebKit2GTK 4.1；即使目标机没有 WebKit2 或 Python3，也会自动改用系统 Chromium/Firefox 的独立应用窗口打开。若目标机没有图形桌面（如 SSH 服务器、最小化容器），可直接用 `./usb-ai-agent.sh -cli`，或在服务器上 `./usb-ai-agent.sh -web -no-open` 后通过 SSH 端口转发访问。
>
> 无 WebKit2 时的窗口回退顺序：
> 1. **Chromium 系浏览器 `--app=URL`**：独立无标签栏/地址栏窗口，使用独立 profile，不干扰默认浏览器；
> 2. **Firefox 专用窗口**：专用 profile + `userChrome.css` 隐藏标签栏/菜单栏/地址栏，保留系统标题栏（有 `DISPLAY` 时优先 X11/XWayland）；
> 3. 两者都没有时：默认浏览器（`xdg-open`）→ 终端 CLI。
>
> 可用环境变量强制指定：`USB_AI_AGENT_WINDOW_BACKEND=auto|webkit|chromium|firefox|browser`；`USB_AI_AGENT_BROWSER=/path/to/browser` 指定浏览器；`USB_AI_AGENT_BROWSER_PROFILE=<目录>` 指定浏览器 profile 根目录。

#### 没有依赖冲突的设计

- Go 二进制静态编译（`CGO_ENABLED=0 -tags netgo`），不依赖目标机的 glibc 版本，也不要求系统安装 Go；
- 前端全部内嵌在二进制中，不使用 CDN、在线字体或外部 JS/CSS；
- 桌面窗口优先使用系统已有 GTK3/WebKit2 运行库，并把 4.1/4.0 两套 GI typelib 随包携带，降低系统缺少 `gir1.2-webkit2-4.1` 或 `gir1.2-webkit2-4.0` 时的失败概率；
- 没有 WebKit2 时，浏览器回退使用独立的浏览器 profile 目录，不读写用户的默认浏览器配置，也不要求系统安装 Python3/GTK；关闭窗口后自动停止本地服务；
- 单文件版和目录版共用同一套 `launch.sh`、配置文件与数据格式，切换运行方式或架构不需要转换数据。

---

## 快速开始

### 方式 A：单文件版（推荐）+ .desktop 桌面图标

把构建产物 `dist/usb-ai-agent.sh` 与 `dist/usb-ai-agent.desktop` 复制到 U 盘**同一目录**（例如 U 盘根目录）。之后可以直接在文件管理器里双击 `usb-ai-agent.desktop` 打开桌面窗口，也可以终端执行：

```bash
cd /media/kylin/USB        # 替换为你的 U 盘挂载目录
chmod +x usb-ai-agent.sh usb-ai-agent.desktop   # 如果复制后丢失执行权限
./usb-ai-agent.sh          # 默认：打开桌面应用窗口（无 WebKit2 自动切换浏览器独立窗口）
./usb-ai-agent.sh --install-desktop  # 在本目录生成/重写 usb-ai-agent.desktop 并标记信任
./usb-ai-agent.sh -cli     # 终端交互模式
./usb-ai-agent.sh -cli "检查网络"   # 终端单次执行一句话后退出
./usb-ai-agent.sh -web     # 浏览器网页模式
./usb-ai-agent.sh -version # 查看版本号
./usb-ai-agent.sh -h       # 查看帮助
```

> `usb-ai-agent.desktop` 通过桌面规范字段码 `%k` 定位自身所在目录，因此 U 盘在不同机器上挂载为不同路径也不需要改路径。若文件管理器首次提示“不受信任的启动器”，请右键选择“允许启动 / 信任并启动”（`--install-desktop` 也会尝试写入 `metadata::trusted` 并设置可执行权限）；部分桌面环境需要在右键属性中勾选“允许作为程序执行”。

首次运行（或更新版本后再次运行）会在脚本同级目录自动生成隐藏目录 `.usb-ai-agent/`，并在缺少桌面启动器时补一份 `usb-ai-agent.desktop`：

```
U盘目录/
├─ usb-ai-agent.sh              # 单文件自解压启动器
├─ usb-ai-agent.desktop         # 可选：双击启动的桌面启动器（首次运行也会自动补全）
└─ .usb-ai-agent/               # 首次运行自动生成（隐藏目录）
   ├─ launch.sh                  # 启动脚本（自动识别 amd64 / arm64 / loong64 / mips64el / sw64）
   ├─ desktop_app.py             # 桌面窗口启动器（GTK WebKit2）
   ├─ bin/
   │  ├─ usb-ai-agent-linux-amd64
   │  ├─ usb-ai-agent-linux-arm64
   │  ├─ usb-ai-agent-linux-loong64
   │  ├─ usb-ai-agent-linux-mips64el
   │  └─ usb-ai-agent-linux-sw64
   ├─ app/
   │  ├─ icon.png                # 窗口图标
   │  └─ typelibs/               # 随包 WebKit2 GI typelib
   ├─ config.example.json
   ├─ config.json                # 首次配置后生成（含 API Key，权限 600）
   └─ data/                      # 会话、报告、审计日志
      ├─ sessions/
      ├─ reports/
      └─ audit.log
```

- **升级**：用新版 `usb-ai-agent.sh` 和 `usb-ai-agent.desktop` 覆盖旧文件后运行即可，版本标记不一致时自动重新解压程序文件，原有 `config.json` 和 `data/` 保留。
- **卸载 / 重置**：删除 `usb-ai-agent.sh`、`usb-ai-agent.desktop` 与 `.usb-ai-agent/` 即可；只删 `data/` 可清空历史会话和报告，保留配置。
- **U 盘要求**：建议 exFAT（Windows/macOS/Linux 通用）或 FAT32；挂载需可写且允许执行（不能是 `noexec`）；解压后运行文件约 34MB，建议预留 40MB 以上空间。
- **注意事项**：脚本依赖 `awk`、`tail`、`tar`、`gzip` 等基础命令，极简系统若缺少这些命令，可改用目录版解压后直接运行 `bin/` 下的二进制。

### 方式 B：目录版 / 源码目录运行

复制整个 `dist/usb-ai-agent/` 到 U 盘根目录（约 34MB），进入该目录执行：

```bash
cd /path/to/usb-ai-agent
chmod +x launch.sh desktop_app.py bin/* usb-ai-agent.desktop   # 若权限丢失
./launch.sh                               # 默认打开桌面应用窗口（无 WebKit2 自动切换浏览器独立窗口）
./launch.sh --install-desktop             # 生成/重写并标记信任 usb-ai-agent.desktop
./launch.sh -cli                          # 终端交互模式
./launch.sh -cli "检查网络"                # 终端单次执行
./launch.sh -web                          # 浏览器网页模式
```

目录版 `dist/usb-ai-agent/` 内同样自带 `usb-ai-agent.desktop`，复制整个目录到 U 盘后可直接双击该文件启动，不依赖固定挂载路径。

在项目源码目录也可执行 `./build.sh` 后直接运行 `./launch.sh`。

### 方式 C：没有真实 API Key？用本地 Mock 自测

项目自带一个仅用于演示/自测的 Mock 模型服务（Python 标准库，无第三方依赖）：

```bash
python3 dev/mockllm.py --port 18080
```

在桌面窗口/网页的设置里选择“自定义接口”：

- API 格式：`OpenAI 兼容`
- Base URL：`http://127.0.0.1:18080/v1`
- 模型名称：`mock-diagnose`
- API Key：留空（本地地址允许为空）

它会模拟“查系统信息 → 执行只读命令 → 生成报告”的完整工具调用流程；也可以在终端向导中选择第 9 项“自定义接口”填入同样参数。

---

## 运行方式与命令行参数

### `launch.sh` / `usb-ai-agent.sh` 参数

| 参数 | 说明 |
|---|---|
| 无参数 / `-app` / `--desktop` / `-gui` | 打开独立桌面应用窗口（默认方式；优先 WebKit2，无 WebKit2 自动用系统浏览器独立窗口） |
| `-cli` / `--cli` | 终端交互模式；后面可跟一句话做单次执行 |
| `-web` / `--web` / `-browser` / `--browser` | 浏览器网页模式；可追加二进制参数 `-port`、`-no-open` |
| `-version` / `--version` | 打印版本号并退出 |
| `-h` / `--help` | 显示帮助 |

桌面窗口模式不接受额外参数；终端/网页模式的参数会透传给二进制。

### 桌面窗口后端选择

`./launch.sh`（默认 `-app`）按以下顺序选择窗口后端：

1. **WebKit2 原生窗口**：Python3 + PyGObject + GTK3 + WebKit2GTK 4.1/4.0 可用时，由 `desktop_app.py` 内嵌网页界面（不依赖浏览器）。
2. **Chromium 系浏览器独立应用窗口**：WebKit2 不可用时，找到 Chrome / Chromium / Edge / Brave / Vivaldi / 国产 Chromium 内核浏览器（360、奇安信、统信、QQ、搜狗等），使用 `--app=http://127.0.0.1:<随机端口>` 打开无标签栏、无地址栏的独立窗口（独立 profile、800×600，关闭窗口即停止本地服务）。
3. **Firefox 独立应用窗口**：只有 Firefox / Firefox ESR 时，为其创建专用 profile 并通过 `userChrome.css` 隐藏标签栏/菜单栏/地址栏，保留系统窗口标题栏，以独立窗口打开（存在 `DISPLAY` 时优先 X11/XWayland，规避部分国产桌面 Wayland 下 Firefox 新实例崩溃）。
4. **普通浏览器/网页或 CLI**：以上都不可用时，回退 `-web`（用 `xdg-open` 打开默认浏览器）；无图形桌面时用 `-cli` 或 `-web -no-open`。

可选环境变量：

| 变量 | 说明 |
|---|---|
| `USB_AI_AGENT_WINDOW_BACKEND` | `auto`（默认）/ `webkit` / `chromium` / `firefox` / `browser`，强制指定窗口后端 |
| `USB_AI_AGENT_BROWSER` | 指定用于应用窗口回退的浏览器可执行文件路径 |
| `USB_AI_AGENT_BROWSER_PROFILE` | 指定浏览器回退使用的 profile 根目录（默认在 `~/.cache/usb-ai-agent/` 或运行时目录） |

> 为什么不把 WebKit2 一起打包？WebKit2GTK 的 `.so` 与具体发行版、glibc、GTK 及其他系统库紧耦合，且五种架构（尤其 mips64el / sw64）难以统一提供；而系统桌面通常自带 Chromium 系或 Firefox 浏览器，借助其 `--app` / 专用 profile 模式即可获得独立窗口，不增加包体积，也无需目标机安装 WebKit2。

### 二进制参数（`usb-ai-agent-linux-<arch>`）

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-home <目录>` | 环境变量 `USB_AGENT_HOME`，否则为二进制所在目录 | 配置与数据目录；`launch.sh` 会自动设置为脚本所在目录（U 盘根目录或 `.usb-ai-agent/`） |
| `-cli` | `false` | 以终端 CLI 模式运行；可附带一句话进行单次执行 |
| `-port <端口>` | `7788` | 本地网页服务监听端口（仅 `127.0.0.1`）；`0` 表示随机空闲端口（桌面窗口模式使用）；端口占用自动顺延 |
| `-no-open` | `false` | 网页模式不自动调用 `xdg-open` 打开浏览器 |
| `-version` | — | 打印版本号并退出 |

网页模式启动后终端会打印界面地址（默认 `http://127.0.0.1:7788`），并尝试打开默认浏览器；SSH/无桌面环境可用 `./launch.sh -web -port 7788 -no-open` 后通过 SSH 端口转发访问。

### 终端模式（`-cli`）命令

直接输入问题回车发送，AI 输出流式打印；需要确认的操作会出现 `允许执行？[y/N]`。

| 命令 | 说明 |
|---|---|
| `/help` | 查看帮助 |
| `/mode [readonly\|ask\|auto\|full]` | 查看/切换权限模式（支持中文：只读 / 询问 / 自主 / 完全） |
| `/model [名称]` | 查看/切换模型名 |
| `/settings` | 重新运行配置向导 |
| `/status` | 查看完整配置与当前会话状态 |
| `/new` | 开始新对话 |
| `/sessions` | 列出历史会话 |
| `/resume <编号\|ID>` | 继续某个历史会话 |
| `/clear` | 清屏 |
| `/exit`、`/quit` | 退出（`Ctrl+C` 也可直接退出） |

> 终端模式中 Ctrl+C 会直接退出程序，已完成的消息都已写入 U 盘；下一次可用 `/sessions` + `/resume` 接着排查。

### 桌面窗口快捷键

| 快捷键 | 功能 |
|---|---|
| `F5` / `Ctrl+R` | 刷新页面 |
| `F11` | 全屏 / 退出全屏 |
| `F12` / `Ctrl+Shift+I` | 打开 WebKit 开发者工具 |
| `Esc` | 退出全屏 / 关闭弹窗 / 关闭移动端侧边栏 |

---

## 首次配置与模型接入

> 桌面窗口兼容性：`desktop_app.py` 会按本机运行库自动选择 WebKit2GTK 4.1 或 4.0，并兼容 WebKit2GTK 2.28.x（WebKit2 4.0）的旧 API（没有 `evaluate_javascript` 时回退 `run_javascript`，缺少硬件加速策略等属性时自动跳过）；前端也做了旧内核回退（无 Fetch 流 / `AbortController` 时使用 XHR 流式读取，无 flex gap 时用 margin 间距回退）。旧系统缺少 Python3/GTK3/WebKit 或没有图形桌面时，仍会自动改用系统浏览器独立应用窗口（Chromium `--app` / Firefox 专用窗口），都没有时才回退普通浏览器模式或直接使用 CLI。

### 首次配置流程

- **桌面窗口 / 网页模式**：首次打开会自动弹出“接口与模型设置”，选择服务商预设、填写 API Key、点击“测试连接”，保存即可开始对话。
- **终端模式（`-cli`）**：首次运行进入配置向导（服务商 → API 格式 → Base URL → 模型名 → API Key 不回显输入 → 代理 → 默认权限模式 → 测试连接）；之后可随时输入 `/settings` 重新配置。
- 所有模式共用同一份 `config.json`（权限 `600`），换一种方式打开无需重配。

配置项要点：

- 选择服务商预设会自动填入 **API 格式 / Base URL / 建议模型名**，均可手动修改；
- 切换服务商会清空已填 Key，需填写新服务商的 Key；
- 可点击“拉取模型”调用 `/models` 获取可用模型（部分服务商或网关可能不支持该接口）；拉取后会在模型输入框下方展开可筛选列表，支持输入关键字过滤、点击选择、`Enter` 选择首项、`Esc` 收起及“重新拉取”，修改 API 地址/格式/Key 或切换模型卡片后会自动重置旧列表；
- 本地地址（`localhost` / `127.0.0.1` 等）允许 API Key 为空，便于 Ollama 或本地 Mock 测试。

### 服务商预设

| 预设 | API 格式 | Base URL | 建议模型（可手动修改） |
|---|---|---|---|
| DeepSeek 深度求索 | OpenAI 兼容 | `https://api.deepseek.com/v1` | `deepseek-chat`、`deepseek-reasoner` |
| 智谱 GLM | OpenAI 兼容 | `https://open.bigmodel.cn/api/paas/v4` | `glm-4.6`、`glm-4.5`、`glm-4.5-air`、`glm-4-flash` |
| Kimi / Moonshot | OpenAI 兼容 | `https://api.moonshot.cn/v1` | `kimi-k2-turbo-preview`、`kimi-k2-0711-preview`、`moonshot-v1-8k/32k/128k` |
| 通义千问 / 阿里百炼 | OpenAI 兼容 | `https://dashscope.aliyuncs.com/compatible-mode/v1` | `qwen-plus`、`qwen-max`、`qwen-turbo`、`qwen-long`、`qwen3-coder-plus` |
| OpenAI GPT | OpenAI 兼容 | `https://api.openai.com/v1` | `gpt-5`、`gpt-5-mini`、`gpt-4.1`、`gpt-4o` |
| xAI Grok | OpenAI 兼容 | `https://api.x.ai/v1` | `grok-4`、`grok-4-fast`、`grok-3`、`grok-3-mini` |
| Anthropic Claude | Anthropic | `https://api.anthropic.com` | `claude-sonnet-4-5`、`claude-opus-4-1`、`claude-haiku-4-5` |
| Ollama 本地模型（离线兜底） | OpenAI 兼容 | `http://127.0.0.1:11434/v1` | `qwen3:8b`、`deepseek-r1:8b`、`llama3.1:8b`（需先 `ollama serve` 并拉取模型） |
| 自定义接口 | 可选 | 自行填写 | 自行填写 |

> 模型名称仅作为输入建议；服务商更新模型后直接在“模型名称”里改即可。

### API 格式与网关

- **OpenAI 兼容**：Base URL 一般写到 `/v1` 或服务商规定的兼容路径（如智谱 `/api/paas/v4`、百炼 `/compatible-mode/v1`），程序自动拼接 `/chat/completions`，支持流式 SSE 与工具调用。
- **Anthropic Messages**：Base URL 填根地址即可（如 `https://api.anthropic.com`），程序自动拼 `/v1/messages`；写到 `/v1` 也能识别；支持流式事件与 tool_use/tool_result。
- **Anthropic 兼容端点示例**：
  - DeepSeek：`https://api.deepseek.com/anthropic`
  - 智谱 GLM：`https://open.bigmodel.cn/api/anthropic`
  - Kimi：`https://api.moonshot.cn/anthropic`

  切换预设后把 API 格式改为 `Anthropic`、Base URL 改成对应地址（不要重复带 `/v1`，程序会自动拼）。
- **中转 / 代理网关**：只要兼容上述任一协议，选择“自定义接口”填写网关地址、Key、模型即可。
- **代理**：高级设置可填 HTTP/HTTPS/SOCKS5 代理（如 `http://127.0.0.1:7890`，无协议头默认按 `http://` 处理），也支持环境变量 `HTTP_PROXY` / `HTTPS_PROXY`。
- **自签名证书网关**：高级设置可勾选“跳过 TLS 证书校验”（仅建议内网可信网关使用）。
- **测试连接**：设置页/向导中可发送一条最小请求验证 Base URL、Key、模型和网络是否可用。

---

## 权限模式与安全机制

用终端 `/mode` 或界面右上角权限下拉框切换；切换立即写入 `config.json`，对当前已运行任务不生效，下一轮/下一次操作生效。

| 模式 | 读取类工具 | 只读 shell 命令 | 修改类 shell 命令 / 写文件 | 灾难性命令 |
|---|---|---|---|---|
| **只读诊断** `readonly` | 自动执行 | 自动执行 | 直接拒绝 | 直接拒绝 |
| **询问模式** `ask`（默认） | 自动执行 | 需要确认 | 需要确认 | 直接拒绝 |
| **自主模式** `auto` | 自动执行 | 自动执行 | 需要确认 | 直接拒绝 |
| **完全访问** `full` | 自动执行 | 自动执行 | 自动执行 | **强制拦截** |

- 需要确认时展示工具、危险级别、完整命令或写入内容预览：终端询问 `允许执行？[y/N]`；网页/桌面弹出确认框，可点“允许执行”或“拒绝”。
- 灾难性命令在任何模式下都强制拦截，例如：`rm -rf /`、`rm -rf /etc`、`rm -rf /*`、`mkfs.*`、`wipefs`、`dd of=/dev/sda`、重定向写块设备、`parted`/`fdisk` 改写分区表、fork 炸弹、`chmod -R 777 /`、`chown -R ... /etc`、`mv /etc ...`，以及通过 `bash -c '...'`、`eval`、`$(...)`、反引号嵌套的同类命令。
- 只读命令判定基于命令白名单与 shell 语法分析（`ls/cat/grep/tail/head/df/du/ps/ss/ip ... show/systemctl status/journalctl/dmesg/curl GET` 等）；不在白名单或含重定向、命令替换、后台运行等会降级为修改类需要确认。
- **这是防误操作保护而不是安全沙箱**：无法覆盖所有间接执行方式（如运行自定义脚本/二进制），完全访问模式下命令拥有当前用户全部权限；重要机器建议先用只读或询问模式。

---

## 内置诊断工具

共 11 个工具，由模型按需调用，输出写入会话和审计日志：

| 工具 | 说明 |
|---|---|
| `get_system_info` | 发行版、内核、架构、主机名、用户、CPU、内存、Swap、负载、运行时间、磁盘使用 |
| `get_services` | systemd 失败单元列表 + 正在运行的服务（最多 60 条） |
| `get_processes` | 按 CPU 或内存排序的进程列表，支持关键字过滤 |
| `get_network_info` | 网卡与 IP、路由表、监听端口、`/etc/resolv.conf`、代理环境变量 |
| `get_logs` | `journalctl`（支持 unit / since）、`dmesg`、任意日志文件末尾 N 行 |
| `read_file` | 读取文本文件（带行号，offset/limit 分段，二进制检测，超大文件保护） |
| `list_dir` | 列出目录内容（类型、大小、隐藏项开关） |
| `search_files` | 在目录内按正则逐行搜索文本文件，支持文件名通配符过滤、忽略大小写 |
| `run_shell` | 用 bash 执行非交互命令（超时、进程组终止、输出首尾截断） |
| `write_file` | 创建/覆盖写入文本文件（写入前展示内容预览，需确认或按模式放行） |
| `write_report` | 把 Markdown 诊断报告保存到 `data/reports/<时间>-<标题>.md` |

系统提示会告知模型当前环境（主机名、系统、内核、当前用户、数据目录、权限模式），并要求先只读排查、修改前备份、报告写入 U 盘。

---

## 数据存储与隐私

```
数据根目录（-home 指向的目录）           # 单文件版：<脚本目录>/.usb-ai-agent/
├─ config.json                           # 接口设置（权限 600，包含 API Key，请妥善保管）
└─ data/
   ├─ sessions/
   │  └─ 20261221-174901-df30.jsonl     # 每会话一个 JSONL：meta + 逐条消息/工具调用/工具结果
   ├─ reports/
   │  └─ 20261221-174939-系统健康排查报告.md
   └─ audit.log                          # 工具执行审计：时间、会话、工具、参数摘要、决策、耗时
```

- 单文件版数据在 `.usb-ai-agent/` 中；目录版/源码版数据在 `launch.sh` 所在目录；把整个数据目录复制走即可带走全部上下文。
- 每条消息、每次工具调用结果都会**追加写入并 fsync**；U 盘突然拔出最多丢最后一条，半行 JSON 会在下次读取时忽略；会话中断未完成的工具调用下次自动补齐占位结果，避免接口报错。
- 会话列表可点击恢复历史会话；模型只接收最近若干轮（按当前模型 `contextWindow` 估算 tokens 裁剪，自动预留 `maxTokens`、系统提示与工具定义），完整历史始终保留在 U 盘。
- 报告文件自带生成时间、主机名、会话 ID、系统版本头部。

**隐私提醒**：对话内容、系统信息和命令输出会发送给你配置的大模型服务商；会话与审计日志以明文存放在 U 盘中。排查完成后可自行删除 `data/` 下的会话与报告。API Key 以明文保存在权限 600 的 `config.json` 中，**U 盘遗失等同于 Key 遗失**，建议使用单独的、设置额度上限的 Key。

---

## 配置参考（`config.json`）

`config.json` 位于数据根目录，权限 `600`；可在界面/终端向导中修改，也可手工编辑。缺省字段会自动按默认值补齐并校验范围。

| 字段 | 默认值 | 说明 / 范围 |
|---|---|---|
| `provider` | `deepseek` | 服务商预设 ID：`deepseek` / `glm` / `kimi` / `qwen` / `openai` / `grok` / `anthropic` / `ollama` / `custom` |
| `apiFormat` | `openai` | `openai`（OpenAI 兼容）或 `anthropic`（Anthropic Messages） |
| `baseUrl` | `https://api.deepseek.com/v1` | API 地址；需以 `http://` 或 `https://` 开头 |
| `model` | `deepseek-chat` | 模型名称 |
| `apiKey` | 空 | API Key；非本地地址时必填 |
| `proxy` | 空 | HTTP/HTTPS/SOCKS5 代理地址 |
| `skipTlsVerify` | `false` | 是否跳过 TLS 证书校验（仅可信内网网关） |
| `permissionMode` | `ask` | 权限模式：`readonly` / `ask` / `auto` / `full` |
| `theme` | `dark` | 界面主题：`dark` / `light` |
| `maxToolRounds` | `0` | 单次任务最大工具调用轮数（0–10000，0 表示不限制；默认 0，模型可持续调用工具直到完成任务或手动停止） |
| `requestTimeoutSec` | `180` | 单次模型请求超时秒数（10–1800） |
| `shellTimeoutSec` | `60` | `run_shell` 默认超时秒数（1–300） |
| `maxOutputChars` | `16000` | 单个工具输出上限字符数（1000–100000） |
| `contextWindow` | 按模型默认（如 `128000`） | 模型上下文窗口（tokens，4000–2000000）；发送请求前按估算 tokens 裁剪历史消息，自动扣除 `maxTokens`、系统提示与工具定义预留 |
| `maxTokens` | 按模型默认（如 `8192`） | 最大输出 tokens（256–65536）；Anthropic 与 OpenAI 兼容请求都会使用（OpenAI GPT-5 / o 系列自动改用 `max_completion_tokens`） |
| `reasoningMode` | `collapsed` | 思考过程显示：`collapsed`（折叠，点击展开 / 收起）、`expanded`（默认展开）、`hidden`（隐藏） |
| `reasoningEffort` | `default` | 模型思考强度：`default`（不附加参数）/ `low` / `medium` / `high` / `max`（最高）。OpenAI 兼容接口发送 `reasoning_effort`；Anthropic 接口启用 thinking（预算 1024 / 4096 / 8192 / 16384 tokens，受 `maxTokens` 限制）；模型不支持时请设为 `default` |
| `models` | 由旧字段自动生成 | 可配置多个模型档案（`id` / `name` / `provider` / `apiFormat` / `baseUrl` / `model` / `apiKey` / `contextWindow` / `maxTokens`），设置弹窗中可并列管理，右上角模型菜单可快速切换 |
| `activeModelId` | 第一个档案 | 当前激活模型档案的 ID；顶层的 `provider` / `baseUrl` / `model` / `apiKey` / `contextWindow` / `maxTokens` 始终与激活档案保持同步，兼容旧版配置、CLI 与现有接口 |

### 模型默认上下文与输出

`GET /api/providers`（以及 CLI 预设）为常见模型内置了上下文窗口与最大输出 tokens 默认值，覆盖 DeepSeek、智谱 GLM、Kimi、通义千问、OpenAI、xAI Grok、Anthropic Claude、Ollama 等：

- 在设置弹窗切换服务商 / 模型时，会自动填入“模型默认参数（上下文与输出）”中的“上下文窗口（tokens）”和“最大输出（tokens）”；可手动修改，点击“恢复模型默认”可重新填入；
- 当前模型设置保存在 `config.json` 的 `contextWindow` 与 `maxTokens`；旧配置里的 `contextCharBudget`（字符）仍可读取，并在首次升级时迁移为初始 `contextWindow`；
- 对话时后端按 `contextWindow` 估算 tokens 裁剪历史，自动预留 `maxTokens`、系统提示和工具定义占用；请求 Anthropic 发送 `max_tokens`，请求 OpenAI 兼容接口发送 `max_tokens`（OpenAI GPT-5 / o 系列使用 `max_completion_tokens`）。

---

## 界面与交互

- **桌面应用窗口**：优先 GTK 3 + WebKit2 内嵌前端（无 WebKit2 时为系统 Chromium/Firefox 独立应用窗口）；**默认 800×600**，可自由缩放，最小 640×480；宽度 ≥ 760px 显示固定侧边栏，小于 760px 折叠为抽屉菜单。
- **字体与字号**：CSS 全部使用 `rem` 相对单位；`desktop_app.py` 读取系统 GTK 字体族与字号（`gtk-font-name` / `gtk-xft-dpi`，以默认 10pt/96dpi 对应 16px 根字号为基准换算），在页面渲染前注入并在系统字体设置变化时实时刷新；浏览器模式跟随浏览器默认字号与页面缩放。
- **主题**：右上角太阳/月亮按钮一键切换深色/浅色；设置弹窗中也可选择并实时预览；主题保存到 `config.json` 的 `theme` 字段，下次启动自动沿用（窗口原生底色同步，避免启动闪黑/闪白）。
- **窗口快捷键**：`F5`/`Ctrl+R` 刷新，`F11` 全屏，`F12`/`Ctrl+Shift+I` 开发者工具；外部链接自动用默认浏览器打开，不会让应用窗口跳转离开。
- **思考过程显示**：每条回复的思考过程默认折叠，点击“思考过程”右侧的“展开 / 收起”可单独打开或关闭；设置弹窗“思考过程显示”可选择折叠显示（默认）、默认展开或隐藏思考过程，保存到 `config.json` 的 `reasoningMode`。
- **模型默认参数**：设置弹窗新增“模型默认参数（上下文与输出）”区域，切换服务商 / 模型自动填入模型默认的上下文窗口（tokens）与最大输出（tokens），支持手动修改和“恢复模型默认”。
- **多模型管理**：设置弹窗顶部以卡片并列展示已配置的多个模型，可添加、编辑、复制、删除并设置当前模型；卡片实时显示名称、服务商/模型、接口地址与“使用中”/“未填 Key”提示；右上角模型徽标展开模型菜单可查看全部模型并一键切换当前使用模型。每个模型可配置独立的服务商、API 格式、Base URL、API Key、模型名称与上下文/输出参数。设置弹窗会提示未保存修改，关闭前确认是否放弃；切换服务商/接口参数后会重置旧连接测试结果与已拉取模型列表。
- **会话与消息操作**：左侧历史会话支持标题搜索、右键重命名、删除；用户消息支持右击或点击“编辑”后修改并重新发送（会从该消息处截断后续回复重新生成），也可一键复制消息内容；助手回复支持复制与“重新生成”（会确认后重新发送本轮提问）。切换会话或新建对话时，会分别保留/恢复各自的输入框草稿与未发送附件。编辑消息会保留原消息的附件。
- **图片与文件附件**：输入框左侧回形针可选择图片或文本文件，也支持拖拽到输入区/消息区、按 Ctrl+V 直接粘贴剪贴板内容；桌面窗口可粘贴截图或浏览器复制的图片数据，以及从文件管理器复制的图片/文本/日志/代码文件（支持一次复制多个本地文件），浏览器模式支持浏览器提供的图片/文件剪贴板数据；在非设置弹窗的任意位置均可 Ctrl+V 粘贴附件。最多 5 个附件、总大小不超过 20MB。支持 PNG / JPG / GIF / WEBP 图片（单张 ≤ 8MB，通过 OpenAI `image_url` 或 Anthropic `image` 多模态块发送，需模型支持视觉）以及 UTF-8 文本/日志/配置/代码文件（单个 ≤ 1MB，内容随消息内联发送，超长会自动截断到约 120KB）；附件保存在 `data/attachments/`，会话历史可回看图片缩略图与文件卡片，删除会话会同步清理附件。
- **模型思考强度**：右上角“思考”下拉框和设置弹窗均可选择 `默认 / 低 / 中 / 高 / 最高（Max）`，实时保存到 `config.json` 的 `reasoningEffort`；OpenAI 兼容接口发送 `reasoning_effort`，Anthropic 接口按强度启用 `thinking` 预算，`默认` 不附加参数以兼容不支持该能力的模型。
- **多会话并行与后台运行**：发送第一条消息后当前会话会立即出现在左侧并高亮；任务执行中仍可点击“新对话”或切换到其他会话，原任务在后台继续运行，侧边栏显示“运行中”/“待确认”。切回后台会话可恢复实时输出并单独停止该会话任务；后台会话需要工具确认时会在侧边栏提示并弹窗提醒。
- **回答中排队与立即引导**：回答或任务执行过程中输入框仍可继续发送——按 Enter 或点击“排队”会把新问题按顺序加入当前会话的排队气泡（虚线“排队中”提示，可单独取消），当前回答结束后自动依次发送；按 Ctrl+Enter 或点击“立即引导”会强制中断当前回答/工具执行，并把引导消息优先于已有排队消息立即发送。切换到其他会话时排队消息仍在原会话后台继续执行；“停止”会中止当前任务并清空该会话的排队消息。
- **数据目录快捷打开**：侧边栏底部数据目录区域支持右键“打开数据目录 / 报告目录 / U 盘根目录”，调用系统文件管理器打开对应目录（需要图形桌面）。
- **工具调用轮数**：默认 0 表示不限制，模型可以持续调用工具直到完成任务或用户点击“停止”；高级设置中仍可填写正数上限（1–10000）。
- **界面功能**：左侧历史会话列表、标题搜索与新建对话；右上模型菜单、思考强度与权限选择；顶部权限模式提示条；欢迎页 2×2 排查任务卡片；图片/文件附件（按钮、拖拽、Ctrl+V 粘贴）；回答中排队消息与立即引导；消息区向上翻动时右下角“回到底部”箭头按钮（上翻阅读期间有新输出时显示新内容提示点，支持 End / Ctrl+End 快捷键，触控目标 44px）；助手消息复制与重新生成、按会话隔离的草稿保留；流式回复与思考过程折叠 / 展开 / 隐藏；工具调用状态卡片（可展开输出）；Markdown 渲染与代码块复制；操作确认弹窗；设置弹窗（多模型卡片管理、服务商预设、API 格式、可筛选的已拉取模型列表、测试连接、模型默认上下文与输出、思考过程显示与思考强度、代理、超时、主题等，修改后提示未保存并确认关闭）；保存/读取路径提示。
- **渲染兼容与性能**：启动时自动选择渲染模式——Wayland 会话 + 可用的 `/dev/dri/renderD*` GPU 节点 + WebKitGTK ≥ 2.42 时使用 Wayland 原生后端 + 硬件加速（性能模式），避免高分屏缩放时软件渲染/XWayland 卡顿；旧版 WebKitGTK 4.0/2.38 或 X11 环境使用 X11 + 软件渲染兼容模式，并自动关闭径向渐变、阴影、过渡与动画（`reduce-effects`）以规避闪烁/白块并降低 CPU 占用。可用环境变量 `USB_AI_AGENT_RENDER_MODE=auto|performance|compatible`、`USB_AI_AGENT_ENABLE_GPU=1/0`、`USB_AI_AGENT_WAYLAND_NATIVE=1/0` 强制覆盖，启动日志会输出实际渲染模式。
- **Linux 界面缩放适配**：自动读取系统界面缩放（支持 UKUI/Kylin 的 XSETTINGS 浮点缩放与 kylin-wlcom 输出缩放，覆盖 100% / 125% / 150% / 175% / 200% 等；兼容 GNOME/MATE 缩放设置、Xft DPI 与 GDK_SCALE）；当 GTK/WebKit 设备缩放与系统分数缩放不一致时，通过 WebView 页面缩放与窗口逻辑尺寸补偿，让文字、图标、边距、侧边栏与整体布局一起按系统比例缩放且不重复放大；启动时记录并归一 GTK 字体 DPI 为 96，避免 WebKitGTK 在 Xft.dpi=120/144 等环境下额外放大 CSS 字号造成文字与布局错位；系统缩放或字体设置变化时实时刷新（窗口最大化/全屏时不会强行改尺寸）；可用环境变量 `USB_AI_AGENT_UI_SCALE=auto|1.25|150%` 强制覆盖，启动日志会输出系统缩放、GTK 设备缩放与页面缩放。
- **窗口图标**：`app/icon.png`（盾牌图标），替代默认 Python 图标。窗口使用统一的应用 ID / WM_CLASS `usb-ai-agent` 并设置 `StartupWMClass=usb-ai-agent`；源码/U 盘运行时会在 `$XDG_DATA_HOME/applications/usb-ai-agent.desktop` 与用户 hicolor 图标目录补一份用户级桌面入口，并刷新 `hicolor/icon-theme.cache`（无更新工具时删除旧缓存让图标主题重新扫描），同时为 GTK 窗口设置 `icon-name` 与 `icon-from-file`，避免 Wayland/UKUI/GNOME 任务栏或窗口标题栏左上角因匹配不到 desktop 文件/旧图标缓存而显示 Python 图标。

---

## 构建、开发与测试

### 环境要求

- Go **1.13+**（仅从源码编译时需要；`go.mod` 为 `go 1.13`，已使用 Go 1.13.15 与 Go 1.24 实测编译和 Debian 打包；可直接使用麒麟 V10 SP1 的 `golang-go 2:1.13~1` 构建；目标机器无需安装 Go）
- 默认 `./build.sh` 直接使用 `prebuilt/` 下平台预编译好的 amd64 / arm64 / loong64 / mips64el / sw64 五架构静态二进制（无需本机安装 Go）；设置 `REBUILD_FROM_SOURCE=1` 时重新编译 amd64 / arm64 / loong64 / mips64el，sw64 仍使用 `prebuilt/` 或 `SW64_BIN`；打包 `desktop_app.py`、`app/` 等

### 常用命令

```bash
# 运行全部单元测试与端到端测试（覆盖 OpenAI/Anthropic 流式、工具调用、权限确认/拒绝/拦截、停止、API 持久化等）
go test ./...

# 静态检查 / 格式化
go vet ./...
gofmt -l .

# 本地开发运行：终端模式（数据写到 ./devhome）
go run . -cli -home ./devhome

# 本地开发运行：网页模式
go run . -home ./devhome -port 7788

# 本地开发运行：桌面窗口（先构建当前架构二进制；这里使用默认的预编译产物）
./build.sh
./launch.sh
# 或者只编译当前架构后直接启动桌面窗口：
ARCH="$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/' -e 's/loongarch64/loong64/' -e 's/^mips64.*/mips64el/' -e 's/sw_64/sw64/')"
go build -o "bin/usb-ai-agent-linux-$ARCH" .
python3 desktop_app.py --bin "bin/usb-ai-agent-linux-$ARCH" --home ./devhome

# 生成五架构发行产物（根目录 bin/、dist/ 目录版、tar.gz、单文件启动器）
./build.sh
# 如需用本地 Go 重新编译（amd64/arm64/loong64/mips64el；sw64 仍用 prebuilt）：
REBUILD_FROM_SOURCE=1 ./build.sh
```

### 构建产物

`./build.sh` 会生成：

```
bin/
├─ usb-ai-agent-linux-amd64
├─ usb-ai-agent-linux-arm64
├─ usb-ai-agent-linux-loong64
├─ usb-ai-agent-linux-mips64el
└─ usb-ai-agent-linux-sw64
dist/
├─ usb-ai-agent.sh                     # 【推荐】单文件自解压启动器（约 13MB）
├─ usb-ai-agent.desktop                # 【U 盘双击启动】便携桌面启动器，与脚本放在同一目录
├─ usb-ai-agent/                       # 目录版（约 34MB，已解压）
│  ├─ launch.sh
│  ├─ desktop_app.py
│  ├─ usb-ai-agent.desktop             # 目录版内置桌面启动器
│  ├─ app/{icon.png,typelibs/}
│  ├─ bin/{usb-ai-agent-linux-amd64,usb-ai-agent-linux-arm64,usb-ai-agent-linux-loong64,usb-ai-agent-linux-mips64el,usb-ai-agent-linux-sw64}
│  ├─ README.md
│  └─ config.example.json
└─ usb-ai-agent-<VERSION>-linux.tar.gz  # 目录版压缩包（约 13MB）
```

单文件版由 `packaging/selfextract.sh.in` 模板生成：脚本末尾追加 `__PAYLOAD_BELOW__` 标记和 `tar -czf` 压缩 payload；首次运行按行号定位标记并用 `tail | tar -xzf -` 解压到 `.usb-ai-agent/`。隐藏目录内的 `.version` 记录 payload 标记（当前为 `0.1.5-5arch-window7`），旧版解压目录即使主版本号相同也会自动重新解压，补齐最新二进制与脚本。`bin/`、`dist/` 已在 `.gitignore` 中排除，`prebuilt/` 中的五架构预编译二进制随仓库提交（amd64 / arm64 / loong64 / sw64 来自平台 0.1.5-8 `.deb`，mips64el 暂为平台 0.1.5-7 `.deb`）；克隆后运行 `./build.sh`（无需安装 Go）即可重新生成单文件版。

### 本地 Mock 模型

`dev/mockllm.py` 监听本地 `18080` 端口，仅用 Python 标准库；会依次模拟 `get_system_info` → `run_shell` → 可选 `write_report` → 最终 Markdown 文本总结，用于无真实 API Key 时联调与测试。

---

## Debian / 麒麟平台打包

仓库根目录包含完整的 `debian/` 打包目录，可用于 Debian / Ubuntu / 麒麟 / UOS 的 Debian 打包平台按各架构（amd64、arm64、loong64、mips64el、sw64）构建 `.deb` 或源码包；当前源码包版本为 `0.1.5-15`（见 `debian/changelog`）：

```bash
# 在目标架构（或装有对应交叉 Go 工具链）的构建环境中：
sudo apt install debhelper golang-go dpkg-dev   # golang-go 需 >= 1.13（SP1 自带 2:1.13~1 即可）
# 可选桌面运行时依赖（Recommends，不装也能使用 CLI / 网页模式）：
# sudo apt install python3 python3-gi gir1.2-gtk-3.0 libwebkit2gtk-4.1-0

# 构建二进制 deb（产物在上一级目录）
dpkg-buildpackage -us -uc -b

# 只生成源码包（.dsc + .orig.tar.gz + .debian.tar.xz + .changes）
dpkg-buildpackage -S -us -uc
```

打包要点：

- **Build-Depends**：`debhelper (>= 11)`、`golang-go (>= 1.13~)`；SP1 的 `2:1.13~1` 满足要求；平台若使用不同 Go 包名/版本请相应调整 `debian/control`。
- `debian/rules` 在原生架构下直接调用平台 `go build`（不强制 `GOARCH`，兼容申威等移植工具链）；交叉构建时按 Debian 架构传入 `GOARCH`（`loongarch64 → loong64`、`mips64el → mips64le`），`launch.sh` 安装名映射 `loongarch64 → loong64`、`sw_64 → sw64`、`mips64/mips64le → mips64el`。
- `0.1.5-3` 修复了 `launch.sh`/`desktop_app.py`/单文件启动器对龙芯 MIPS64el 的 `uname -m`（通常为 `mips64`）识别；此前平台导出的 `0.1.5-2` 的 mips64el `.deb` 若在目标机提示不支持的 CPU 架构，请用新源码包重新构建，或直接使用五架构单文件脚本 `dist/usb-ai-agent.sh`。
- `0.1.5-4` 起，系统缺少 WebKit2GTK 或 Python3 时，启动器会自动改用系统 Chromium/Firefox 的独立应用窗口模式（Chromium `--app` 无标签栏/地址栏窗口；Firefox 专用 profile 隐藏工具栏），关闭窗口后自动停止本地服务；单文件 payload 标记已更新，旧 `.usb-ai-agent/` 会自动重新解压更新脚本。
- `0.1.5-5` 新增思考过程显示开关（折叠/展开/隐藏，可逐条点击打开关闭）；按模型默认提供上下文窗口与最大输出 tokens 配置（设置弹窗自动填入、可手动修改/恢复默认，CLI `/model` 同步更新），并按模型上下文窗口裁剪历史与向 OpenAI 兼容接口发送最大输出 tokens。
- `0.1.5-6` 补齐随包 WebKit2GTK 4.0 typelib（`WebKit2-4.0`、`WebKit2WebExtension-4.0`、`JavaScriptCore-4.0`、`Soup-2.4`、`SoupGNOME-2.4`），并让 `desktop_app.py` 按本机实际 WebKit2 运行库版本分别检查对应 typelib；修复麒麟 V10 SP1 等只有 `libwebkit2gtk-4.0` 运行库、未装 `gir1.2-webkit2-4.0` 时无法打开 GTK/WebKit2 原生窗口的问题。单文件 payload 标记再次递增，旧 `.usb-ai-agent/` 会自动重新解压补齐 typelib。
- `0.1.5-7` 新增多模型管理（设置弹窗卡片并列展示 / 添加 / 编辑 / 删除 / 设为当前，右上角模型菜单快速切换）；历史会话支持右键重命名 / 删除；用户消息支持编辑后重新发送与复制；数据目录支持右键打开文件管理器；工具调用轮数默认改为 0（不限制）；高分屏 Wayland 设备自动启用 Wayland 原生 + 硬件加速渲染（旧版 WebKitGTK 仍自动回退 X11 + 软件兼容模式，软件模式下减少界面特效）；修复部分桌面任务栏显示 Python 图标的问题。
- `0.1.5-8` 修复当前会话在运行开始时未立即出现在左侧列表的问题；支持任务运行中新建对话或切换会话，当前任务在后台继续运行，切回可恢复实时输出并单独停止；后端允许不同会话并行运行，`/api/stop` 支持按 `sessionId` 定向停止，后台会话待确认时在侧边栏高亮提示；新增图片与文本/日志/代码文件附件（回形针选择、拖拽、粘贴，最多 5 个 / 20MB，图片以多模态发送、文本内联并截断，保存在 `data/attachments/` 且删除会话时清理）；新增模型思考强度设置（默认 / 低 / 中 / 高 / 最高（Max），OpenAI 发送 `reasoning_effort`，Anthropic 按强度启用 thinking 预算）；修复从 U 盘/源码启动时窗口左上角仍显示 Python 图标的问题（自动刷新用户图标缓存并设置 GTK 窗口图标名）。本轮 mips64el 二进制暂沿用 0.1.5-7，其余四个架构已更新为 0.1.5-8。
- `0.1.5-9` 新增回答/任务执行中继续发送：Enter 或“排队”将追问按顺序加入当前会话排队气泡（虚线“排队中”、可取消），当前回答结束后自动依次发送，切换会话后仍在后台继续执行；Ctrl+Enter 或“立即引导”会强制中断当前回答/工具执行并优先发送引导消息，随后继续处理剩余排队消息；“停止”会中止当前任务并清空排队消息。当前 `prebuilt/` 仍为平台 0.1.5-7 / 0.1.5-8 产物，0.1.5-9 需在平台重新编译 `.deb` 后更新二进制。
- `0.1.5-10` 桌面窗口适配 Linux 系统界面缩放（读取 UKUI/Kylin XSETTINGS 浮点缩放与 kylin-wlcom 输出缩放，覆盖 125/150/175/200% 等，兼容 GNOME/MATE、Xft DPI 与 GDK_SCALE；通过 WebView 页面缩放与窗口逻辑尺寸补偿分数缩放，文字、图标、边距与整体布局同步缩放且不重复放大，系统设置变更实时生效）；支持 Ctrl+V 直接粘贴剪贴板图片（截图/复制图片）和文件管理器复制的本地文件（支持多个文件），浏览器模式同步增强粘贴图片/文件；`prebuilt/` 仍为 0.1.5-8 平台产物，0.1.5-9/0.1.5-10 需在平台重新编译 `.deb` 后更新二进制。
- `0.1.5-11` 消息区向上翻动上下文时显示右下角悬浮向下箭头按钮，点击可快速回到底部最新消息；仍在底部时自动隐藏。`prebuilt/` 仍为 0.1.5-8 平台产物，0.1.5-9/0.1.5-10/0.1.5-11 均需在平台重新编译 `.deb` 后更新二进制。
- `0.1.5-12` 完善消息滚动交互：用户上翻阅读历史期间流式输出/新消息到达时，回到底部箭头显示脉冲“新内容”提示点且不强行抢滚动；统一自动跟随与按钮显示阈值，回到阈值内自动清除提示；支持焦点不在输入框时按 `End` / `Ctrl+End` 快速回到底部，补充键盘焦点样式与移动端 44px 触控尺寸。`prebuilt/` 仍为 0.1.5-8 平台产物，0.1.5-9～0.1.5-12 均需在平台重新编译 `.deb` 后更新二进制。
- `0.1.5-13` 完善模型配置交互：拉取模型后显示可筛选的搜索选择列表（支持关键字过滤、点击选择、Enter 选择首项、Esc/点击外部收起、重新拉取与按钮展开/收起），模型输入/卡片/参数实时联动并在修改地址、API 格式或 Key 后重置旧模型列表；新增模型配置复制、远程接口“未填 Key”卡片提醒、编辑连接参数后清除过期测试结果、服务商切换清空 Key 的提示（含自定义接口）；设置弹窗新增“有未保存的修改”提示，点击取消/关闭/遮罩或按 Esc 时弹窗确认是否放弃修改，保存成功后正常关闭。`prebuilt/` 仍为 0.1.5-8 平台产物，0.1.5-9～0.1.5-13 均需在平台重新编译 `.deb` 后更新二进制。
- `0.1.5-14` 新增 U 盘 `.desktop` 桌面启动器：`build.sh` 生成便携 `dist/usb-ai-agent.desktop`（通过 `%k` 定位自身目录，自动调用同目录的 `usb-ai-agent.sh` 或 `launch.sh`，适配任意 U 盘挂载路径），目录版内置同名启动器，单文件版与 `launch.sh` 均支持 `--install-desktop` 生成/重写并尝试标记信任（单文件版首次运行缺少启动器时自动补全）；聊天交互补充助手回复复制与带确认的“重新生成”、按会话隔离的输入框草稿及附件恢复、侧边栏历史会话标题搜索。`prebuilt/` 仍为 0.1.5-8 平台产物，0.1.5-9～0.1.5-14 均需在平台重新编译 `.deb` 后更新二进制。
- `0.1.5-15` 修复桌面窗口界面缩放问题：在 Xft/GTK 字体 DPI 非 96（如 Xft.dpi=120/144）的系统上，WebKitGTK 会把 CSS 字号额外按 DPI 放大（实测 16px 变成 24px），与页面缩放叠加后导致文字过大、与布局错位；现启动时记录原始 DPI 比例作为界面缩放回退值并统一把 `gtk-xft-dpi` 归一为 96，页面缩放统一承担整体缩放，同时监听运行时 DPI 变化；窗口最大化/全屏时缩放刷新不再强行改变窗口尺寸。另将流式自动跟随与“回到底部”改为即时滚动，避免 CSS smooth 动画在连续输出时产生滚动滞后。`prebuilt/` 仍为 0.1.5-8 平台产物，0.1.5-9～0.1.5-15 均需在平台重新编译 `.deb` 后更新二进制。
- `debian/source/options` 将 `prebuilt/`、`.git/`、`dist/`、`bin/` 排除在 Debian 源码包之外，打包平台始终从源码编译，源码包保持约 300KB。
- 安装布局：
  - `/usr/lib/usb-ai-agent/bin/usb-ai-agent-linux-<arch>`：静态 Go 二进制；
  - `/usr/lib/usb-ai-agent/launch.sh`、`desktop_app.py`、`app/`：桌面窗口与 WebKit typelib；
  - `/usr/bin/usb-ai-agent`：启动包装脚本，配置与数据默认存放到 `$XDG_DATA_HOME/usb-ai-agent`（通常为 `~/.local/share/usb-ai-agent/`），可用 `USB_AGENT_HOME` 覆盖；
  - `/usr/share/applications/usb-ai-agent.desktop`、图标和 man 手册。
- 运行时桌面依赖放在 `Recommends`，核心 CLI/网页服务没有额外动态库依赖；可选 `python3`、`python3-gi`、`gir1.2-gtk-3.0`、`libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37`。即使这些 WebKit2/Python 依赖未安装，只要有 Chromium 系或 Firefox 浏览器，也能以独立应用窗口运行。
- `desktop_app.py` 已支持 WebKit2GTK 4.1 / 4.0 自动探测，并随包携带两套 GI typelib；系统只有 4.0 运行库时无需再安装 `gir1.2-webkit2-4.0`（`desktop_app.py` 会按运行库版本检查对应 typelib，缺失时启用随包 `app/typelibs/`）。

## 项目结构

| 文件 / 目录 | 职责 |
|---|---|
| `main.go` | 启动参数解析、CLI/网页模式分流、随机端口监听、浏览器打开、信号退出 |
| `desktop_app.py` | 桌面应用窗口（GTK WebKit2）：启动本地 Go 服务并嵌入 WebKit2，自动选择 Wayland+GPU 性能模式或 X11+软件渲染兼容模式，注入系统字体与减少特效脚本，处理外链/快捷键/退出清理；缺少 WebKit2 时返回退出码 3 交给 `launch.sh` 回退 |
| `web/` | 内嵌前端（原生 HTML/CSS/JS，无外部依赖、无 CDN）：`index.html`、`style.css`、`app.js`、`theme-init.js` |
| `web.go` / `web_assets.go` | `webAsset()` 从 `web_assets.go` 的生成映射中读取内嵌前端资源（适配 Go 1.13，无需 `embed`） |
| `config.go` / `providers.go` | 配置结构、默认值、校验与归一化；服务商预设、模型建议与各模型默认上下文窗口/最大输出 tokens |
| `llm.go` | OpenAI 兼容 / Anthropic 流式客户端、工具调用解析、max_tokens 处理、连接测试、模型列表拉取 |
| `agent.go` | Agent 循环、权限决策、确认流程、消息清洗、按模型上下文窗口估算 tokens 裁剪、系统提示 |
| `shellclass.go` | shell 词法分析、只读白名单、灾难性命令检测 |
| `tools.go` | 11 个诊断工具的实现、参数校验与执行 |
| `session.go` | 会话 JSONL 落盘与恢复、Markdown 报告、审计日志 |
| `server.go` | 本地 HTTP API、SSE 事件流、并发布局与安全响应头 |
| `cli.go` | 终端交互模式：配置向导、REPL 命令、流式渲染、y/N 确认、单次执行 |
| `launch.sh` | 架构检测、二进制定位、窗口后端选择（WebKit2 → 系统 Chromium `--app` / Firefox 专用窗口 → 普通浏览器）、日志过滤 |
| `app/icon.png` | 窗口图标 |
| `app/typelibs/` | 随包携带的 WebKit2 GI typelib：4.1（`WebKit2-4.1`、`WebKit2WebExtension-4.1`、`JavaScriptCore-4.1`、`Soup-3.0`）与 4.0（`WebKit2-4.0`、`WebKit2WebExtension-4.0`、`JavaScriptCore-4.0`、`Soup-2.4`、`SoupGNOME-2.4`） |
| `packaging/selfextract.sh.in` | 单文件自解压启动器模板 |
| `prebuilt/` | 五架构静态二进制及 `SHA256SUMS` / 说明（amd64/arm64/loong64/sw64 来自平台 0.1.5-8 `.deb`，mips64el 暂为平台 0.1.5-7 `.deb` 提取）；`./build.sh` 默认直接打包它们，不进入 Debian 源码包 |
| `debian/` | Debian/Ubuntu/麒麟打包目录（control、rules、changelog、source/options、desktop、man 等）；当前版本 `0.1.5-15` |
| `packaging/gen_web_assets.py` / `web_assets.go` | 由 `web/` 生成 Go 1.13 兼容的内嵌前端资源（修改前端后需重新运行生成脚本） |
| `build.sh` | 收集/编译五架构静态二进制（默认 `prebuilt/`，`REBUILD_FROM_SOURCE=1` 可从源码重编）、tar.gz 与单文件版打包 |
| `dev/mockllm.py` | 本地 Mock 模型服务（自测/演示） |
| `*_test.go` | Go 单元测试与端到端测试（agent、LLM、CLI、工具、权限、shell 分类等） |
| `web/theme-init.js` | 启动早期读取 localStorage 缓存主题，避免主题闪变 |

---

## 安全设计与已知限制

### 安全设计

- 本地 HTTP 服务只监听 `127.0.0.1`，设置 `X-Content-Type-Options`、`X-Frame-Options`、`Referrer-Policy`、`Content-Security-Policy` 等响应头；静态资源只提供内嵌白名单文件；桌面窗口禁止外部链接在应用内导航。
- 灾难性命令检测覆盖 `rm -rf` 根/系统目录、磁盘格式化、dd 写块设备、分区改写、fork 炸弹、递归修改系统目录权限、嵌套 shell/eval/命令替换等常见形式。
- 支持多个会话并行运行；同一会话同一时间只允许一个任务，可在界面按会话点击“停止”或终端中断全部任务；后台运行任务仅在用户主动切换到对应会话时恢复展示实时输出。
- 所有工具调用及决策写入 `data/audit.log`，可事后追溯。
- 附件接口 `/api/attachments/<id>` 仅按服务端生成的 `att_` 随机 ID 读取文件，拒绝路径穿越；新附件按类型/大小校验（图片 ≤ 8MB、文本 ≤ 1MB、最多 5 个/总计 ≤ 20MB），保存到 `data/attachments/` 且文件权限 600，仅在调用你配置的模型接口时随消息发送，不会上传到其他服务。
- 配置权限 600；所有数据本地保存，不上传到除你配置的模型 API 之外的任何服务。

### 已知限制

- 权限/命令分类是静态启发式，**不是安全沙箱**；无法阻止运行自定义脚本、解释器代码或利用合法命令的副作用；不要在生产关键机器上无条件使用完全访问模式。
- 不会自动提权；`sudo` 需要交互输入密码，模型执行 `sudo` 可能失败，需要用户手动处理。
- 未签名二进制可能在启用安全启动/安全加固的系统上被拦截；需要以当前用户权限运行。
- 目前提供 Linux amd64 / arm64 / loong64 / mips64el / sw64 五架构静态二进制（平台最低 Go 版本预编译并集成在 `prebuilt/`）；未提供 Windows / macOS 版本。
- 桌面窗口优先依赖系统 GTK3 + WebKit2GTK；缺失时自动使用系统 Chromium/Firefox 独立应用窗口（无需 WebKit2，但需要至少安装一种可用浏览器）；纯 SSH 或完全没有图形/浏览器的环境请使用 CLI 或浏览器模式。
- 单文件自解压依赖基础 shell 工具（`awk`/`tail`/`tar`/`gzip` 等）和 U 盘可写、可执行挂载权限。
- 会话与审计日志为明文；API Key 以明文保存于权限 600 的 `config.json`，不适合多人共享同一 U 盘或不受信任的物理环境。
- 无内置自动更新/签名校验；升级请替换新版 `usb-ai-agent.sh` 并自行确认来源可靠。

---

## 常见问题 FAQ

**Q：`usb-ai-agent.sh` 可以全架构共用吗？会不会有依赖问题？**
A：脚本本身是架构无关的 bash 自解压器，内置 `linux/amd64`、`linux/arm64`、`linux/loong64`（龙芯）、`linux/mips64el`（龙芯 MIPS64el）、`linux/sw64`（申威）五套 Go 静态二进制，同一份脚本可在这些架构的 Linux 上直接运行，按 `uname -m` 自动选择（`mips64`/`mips64el`/`mips64le` 均映射到 mips64el，`sw_64`/`sw64`/`sunway` 均映射到 sw64）；其他架构（armv7、riscv64 等）以及 Windows/macOS 暂不支持。依赖方面：CLI 与本地 HTTP 服务只依赖 Linux 内核，不需要 Go/Python/glibc 动态库；单文件解压需要基础命令 `awk/tail/tar/gzip/readlink` 等以及可写可执行的 U 盘目录；桌面窗口优先使用系统的 Python3 + PyGObject + GTK3 + WebKit2GTK 4.1/4.0（项目自带 WebKit2 typelib，但不含 `.so` 运行库）；系统没有 WebKit2 或 Python3 时，自动改用系统浏览器的独立应用窗口模式：Chromium 系浏览器使用 `--app` 独立窗口，只有 Firefox 时用专用 profile 隐藏工具栏打开独立窗口，**无需安装 WebKit2**；只有图形桌面和可用浏览器都没有时，才回退普通浏览器模式或 `-cli` / `-web -no-open`。详细矩阵见[支持架构与依赖说明](#支持架构与依赖说明)。

**Q：五个架构的二进制从哪来？本机需要安装 Go 才能构建单文件脚本吗？**
A：不需要。`prebuilt/` 已放入 amd64/arm64/loong64/mips64el/sw64 的平台预编译静态二进制（amd64/arm64/loong64/sw64 来自 0.1.5-8 `.deb`，mips64el 暂为 0.1.5-7 `.deb`；Go 版本分别为 amd64/arm64/mips64el go1.13.8、loong64 go1.15.6、sw64 go1.18.7 sw1.0.0-SP.1），并附 `prebuilt/SHA256SUMS` 校验值；直接执行 `./build.sh` 即会打包它们生成 `dist/usb-ai-agent.sh`。如需重新从源码编译，可执行 `REBUILD_FROM_SOURCE=1 ./build.sh`（需要本地 Go ≥ 1.13，支持 amd64/arm64/loong64/mips64el；sw64 仍需平台预编译产物或 `SW64_BIN` 指定）。

**Q：怎么在 U 盘里直接双击 .desktop 启动？提示“不受信任的启动器”怎么办？**
A：把 `dist/usb-ai-agent.sh` 和 `dist/usb-ai-agent.desktop` 复制到 U 盘同一目录，确保 `usb-ai-agent.desktop` 有可执行权限（`chmod +x usb-ai-agent.desktop`），然后双击即可；它用 `%k` 自动定位自身目录，不依赖 U 盘挂载路径。若文件管理器首次提示“不受信任的启动器”，请右键选择“允许启动 / 信任并启动”（Kylin/UKUI/GNOME/Peony 等可能提示一次）；也可以在终端执行 `./usb-ai-agent.sh --install-desktop`（目录版为 `./launch.sh --install-desktop`），脚本会重写启动器、设置可执行位并尝试通过 `gio set metadata::trusted true` 标记信任。U 盘需可写且不能以 `noexec` 挂载；exFAT/FAT32 若无法保留权限，请按上述方式在目标机器上执行一次 `--install-desktop` 或重新 `chmod +x`。

**Q：需要把整个项目文件夹放到 U 盘吗？会不会太大？**
A：不需要。U 盘只需要放 `dist/usb-ai-agent.sh` 一个文件（约 13MB），它内置 amd64/arm64/loong64/mips64el/sw64 五架构程序、桌面窗口脚本和 WebKit2 typelib；首次运行自动在同目录生成隐藏目录 `.usb-ai-agent/`（解压后约 34MB，含程序、配置与会话数据）。也可以改用目录版 `dist/usb-ai-agent/`（约 34MB）。源码、测试、`dev/`、`web/`、打包中间文件都不需要放。

**Q：单文件版第一次运行后 U 盘上多了 `.usb-ai-agent/` 隐藏目录？**
A：这是正常运行文件和解压目录：`config.json`（接口配置）与 `data/`（会话、报告、审计）都在里面。不要删除它，否则配置和历史会话会丢失；升级时直接用新版 `usb-ai-agent.sh` 覆盖旧脚本再运行即可，版本号变化会自动重新解压程序文件，配置和数据保留。

**Q：终端运行 `./launch.sh` 报“找不到对应架构的程序”？**
A：`launch.sh` 会在脚本所在目录的 `bin/` 下找二进制（兼容源码目录回退到 `dist/usb-ai-agent/bin/`）。在源码目录请先执行 `./build.sh`；复制到 U 盘时要把整个 `usb-ai-agent` 目录（含 `bin/`）一起复制。另外确认可执行权限：`chmod +x launch.sh desktop_app.py bin/*`。

**Q：U 盘挂载为 `noexec` / 提示权限不足？**
A：执行 `chmod +x launch.sh desktop_app.py bin/*`。如果 U 盘挂载为 `noexec`（部分系统的默认安全策略），需要重新挂载加 `exec`，或把 `usb-ai-agent` 目录/单文件版复制到本地磁盘运行（数据仍可通过 `-home` 指回 U 盘）。

**Q：`./launch.sh` 默认打开什么？怎么切换终端模式或浏览器模式？**
A：默认打开独立桌面应用窗口（优先 GTK WebKit2 内嵌对话界面，不是浏览器标签页）；系统没有 WebKit2 时自动使用系统 Chromium/Firefox 的独立应用窗口（同样不是浏览器标签页）。`./launch.sh -cli` 进入纯终端模式，`./launch.sh -web` 使用普通浏览器打开。只有无图形界面或没有任何可用浏览器时才回退普通浏览器模式。

**Q：设备没装 WebKit2，还能直接打开独立窗口吗？**
A：可以。`./launch.sh` 在检测到 WebKit2 不可用时会自动切换到系统浏览器的应用窗口模式：
1. **Chromium 系浏览器**（Chrome / Chromium / Edge / Brave / Vivaldi / 360 / 奇安信 / 统信 / QQ / 搜狗等）：使用 `--app=http://127.0.0.1:<随机端口>` 打开没有标签栏/地址栏的独立窗口，使用独立 profile，不干扰默认浏览器；
2. **Firefox / Firefox ESR**：自动创建专用 profile 并通过 `userChrome.css` 隐藏标签栏/菜单栏/地址栏，保留系统标题栏，以独立窗口打开（存在 `DISPLAY` 时优先 X11/XWayland）；
3. 关闭窗口后本地服务自动停止；不需要安装 WebKit2 或 Python3。只有图形桌面和可用浏览器都没有时，才回退普通浏览器模式（`xdg-open`）或 `-cli` / `-web -no-open`。

**Q：桌面窗口打不开 / 提示回退到浏览器？**
A：桌面窗口按顺序选择后端：
- 首选 WebKit2：需要 Python3、PyGObject（`python3-gi`）、GTK3（`gir1.2-gtk-3.0`）和 WebKit2GTK 运行库及图形桌面。优先使用 WebKit2GTK 4.1（`libwebkit2gtk-4.1-0`）；也兼容 4.0（含 WebKitGTK 2.28.x 旧系统，如麒麟 V10 SP1/V10.1 的 `libwebkit2gtk-4.0-37`）。项目自带 4.1 与 4.0 两套 typelib，`desktop_app.py` 会按本机实际运行库版本检查并自动启用随包 typelib，无需系统安装 `gir1.2-webkit2-4.1` / `gir1.2-webkit2-4.0`（运行库 `.so` 和 GTK3 仍需系统提供）；
- 无 WebKit2 / Python3 时自动改用系统 Chromium 系浏览器 `--app` 独立窗口或 Firefox 专用窗口（见上一条）；
- 都没有时回退普通浏览器网页模式；无桌面环境可用 `./launch.sh -cli` 或 `./launch.sh -web -no-open`。可用 `USB_AI_AGENT_WINDOW_BACKEND=webkit|chromium|firefox|browser` 强制指定后端，或用 `USB_AI_AGENT_BROWSER=/path/to/browser` 指定浏览器。

**Q：界面老是闪烁、出现白块或花屏？**
A：这是部分国产 ARM 设备（如飞腾 + UKUI/Wayland）下 GTK3 + WebKitGTK 的 GL/DMABUF 加速合成兼容性问题。程序会自动判断：
- Wayland 会话 + 可用 GPU 渲染节点（`/dev/dri/renderD*`）+ WebKitGTK ≥ 2.42：默认使用 Wayland 原生后端 + 硬件加速（性能模式，高分屏下更流畅）；
- 旧版 WebKitGTK 4.0（2.28/2.38 等）或 X11 环境：默认走 X11（XWayland）+ 软件渲染兼容模式（禁用 DMABUF 渲染器、加速合成、WebGL 与加速 2D 画布，令 GTK 不走 GL，并关闭阴影/过渡/动画），规避闪烁与白块；
- 窗口底色与当前主题一致，避免加载时闪白/闪黑。

启动日志会打印当前渲染模式。若出现异常可显式指定：`USB_AI_AGENT_RENDER_MODE=compatible ./launch.sh` 强制 X11 软件兼容模式；`USB_AI_AGENT_RENDER_MODE=performance ./launch.sh` 强制 Wayland 原生 + 硬件加速；也支持 `USB_AI_AGENT_ENABLE_GPU=1/0`、`USB_AI_AGENT_WAYLAND_NATIVE=1/0`。若仍有异常，可临时用 `./launch.sh -web` 在浏览器中打开同一界面。

**Q：怎么切换浅色背景 / 深色主题？**
A：在桌面窗口或网页界面右上角点击太阳/月亮图标即可一键切换；也可以在“接口与模型设置”弹窗中选择“界面主题”（深色/浅色），保存后写入 `config.json` 的 `"theme": "light"` 或 `"dark"`，下次启动自动沿用。终端模式可手动编辑 `config.json` 里的 `theme` 字段：

```json
{
  "theme": "light"
}
```

**Q：默认窗口多大？字体能跟随系统字体大小吗？**
A：桌面窗口默认 800×600（窗口内容区，缩放时布局自适应；宽度小于 760px 时侧边栏折叠为抽屉），最小 640×480。界面文字采用 `rem` 相对字号，WebKit2 桌面窗口启动时读取系统 GTK 字体族与字号（`gtk-font-name` / `gtk-xft-dpi`，以默认 10pt/96dpi 对应 16px 根字号）并注入页面，系统调大/调小字体后界面文字会同步缩放并实时更新；Chromium/Firefox 独立窗口同样按 800×600 打开，字体跟随系统/浏览器设置；浏览器模式跟随浏览器默认字号与页面缩放。WebKit2 窗口默认大小也可用 `desktop_app.py --size 1000x700` 手动指定。

**Q：网页/桌面窗口模式下怎么重新配置？**
A：点击窗口右上角的模型徽标（或左下角“接口与模型设置”），修改后点“测试连接”再保存；终端模式输入 `/settings`。

**Q：提示“API Key 无效（HTTP 401）”或“接口地址或模型不存在（HTTP 404）”？**
A：在设置里检查：Base URL 是否要带 `/v1`（不同服务商规则不同）、API 格式是否选对、模型名是否可用（可点“拉取模型”验证）、Key 是否有该模型权限/余额。设置里的“测试连接”可快速定位。

**Q：思考过程怎么打开 / 关闭？**
A：对话里每条思考过程默认折叠，点击“思考过程”后的“展开 / 收起”即可逐条打开或关闭；设置弹窗的“思考过程显示”可选择“折叠显示（默认）”“默认展开”或“隐藏思考过程”，保存后写入 `config.json` 的 `reasoningMode`。

**Q：上下文窗口和最大输出 tokens 怎么按模型配置？**
A：内置服务商预设为常见模型配置了默认上下文窗口（tokens）与最大输出（tokens）。在设置弹窗选择服务商 / 模型时会自动填入“模型默认参数”，可手动修改并保存，也可点击“恢复模型默认”；`config.json` 中对应 `contextWindow` 与 `maxTokens`。后端按 `contextWindow` 估算裁剪历史（预留最大输出、系统提示和工具定义占用），并将 `maxTokens` 发送给 Anthropic / OpenAI 兼容接口（OpenAI GPT-5 / o 系列用 `max_completion_tokens`）。

**Q：回复很慢或超时？**
A：推理型模型（如 `deepseek-reasoner`）或长上下文会变慢；可在 `config.json` 里调大 `requestTimeoutSec`（或在设置 → 高级设置里修改）。如果目标机器需要代理才能访问外网，在设置/向导里填写代理地址，或设置 `HTTP_PROXY` / `HTTPS_PROXY` 环境变量。

**Q：怎么彻底重置？**
A：删除 U 盘上的 `.usb-ai-agent/`（或目录版的 `config.json` 与 `data/`）即可；下次启动回到首次配置状态。单文件版也可保留脚本只删隐藏数据目录。

---

## 仓库地址

- Gitee：`git@gitee.com:shang-xiaoyang/usb-ai-call-the-tools.git`（[网页](https://gitee.com/shang-xiaoyang/usb-ai-call-the-tools)）
- GitHub：`git@github.com:shang-xiaoyang/Usb-AI-call-the-tools.git`（[网页](https://github.com/shang-xiaoyang/Usb-AI-call-the-tools)）

```bash
# SSH 克隆
git clone git@gitee.com:shang-xiaoyang/usb-ai-call-the-tools.git
git clone git@github.com:shang-xiaoyang/Usb-AI-call-the-tools.git

# 或 HTTPS 克隆
git clone https://gitee.com/shang-xiaoyang/usb-ai-call-the-tools.git
git clone https://github.com/shang-xiaoyang/Usb-AI-call-the-tools.git
```

仓库不包含二进制产物（`bin/`、`dist/` 已被 `.gitignore` 忽略）；克隆后执行 `./build.sh` 即可生成 `dist/usb-ai-agent.sh` 单文件版和目录版发行包。
