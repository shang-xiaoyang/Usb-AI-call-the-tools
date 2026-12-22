# U 盘 AI 诊断助手（usb-ai-agent）

一款可以放进 U 盘的 Linux 现场排查工具：插到有问题但能联网（或可访问内网模型/本机 Ollama）的 Linux 机器上，运行一个脚本弹出一个**独立桌面应用窗口**（不需要浏览器，窗口内嵌完整对话界面），接入任意兼容的大模型 API，让 AI 读取系统信息、分析日志、检查服务与网络并执行诊断命令；会话、诊断报告和审计日志自动保存回 U 盘。

- **U 盘只需放一个文件**：`dist/usb-ai-agent.sh`（约 13MB）是自解压单文件启动器，内置 **Linux amd64 + arm64 + loong64（龙芯）+ mips64el（龙芯 MIPS64el）+ sw64（申威）** 五套程序和桌面窗口脚本，**同一份脚本可在这些架构上直接运行**。
- **默认独立桌面窗口**：GTK 3 + WebKit2 嵌入现有网页界面，默认 800×600、可自由缩放；支持深色 / 浅色主题一键切换；字体与字号跟随系统 GTK 设置。
- **三种使用方式**：桌面应用窗口（默认，`-app`）、终端 CLI（`-cli`）、浏览器网页（`-web`）；桌面窗口不可用时自动回退到浏览器模式。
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
| 运行形态 | 独立桌面应用窗口（GTK 3 + WebKit2）、终端 CLI、浏览器网页界面；三种模式共用配置与数据 |
| 模型接入 | 9 个服务商预设 + 自定义接口；OpenAI 兼容 / Anthropic 两种 API 格式；流式输出；工具调用；测试连接；拉取模型列表 |
| 网络能力 | 支持 HTTP/HTTPS/SOCKS5 代理、环境变量代理、自签名 TLS 网关跳过校验；支持本地 Ollama 离线兜底 |
| 权限控制 | 只读诊断 / 询问模式 / 自主模式 / 完全访问；只读命令白名单；危险命令确认弹窗；灾难性命令强制拦截 |
| 诊断工具 | 系统信息、服务状态、进程、网络、日志、文件读取/写入/列举/搜索、Shell 命令、Markdown 报告 |
| 会话与上下文 | 每会话一个 JSONL、追加写入 + fsync、历史会话列表与恢复、上下文预算裁剪、中断工具调用占位修复 |
| 报告与审计 | 通过 `write_report` 生成 Markdown 报告到 `data/reports/`；工具执行写入 `data/audit.log` |
| 界面 | 深色/浅色主题、跟随系统字体与字号、响应式布局、工具调用卡片、思考过程折叠、代码块复制、确认弹窗 |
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
| Linux loongarch64（loong64，龙芯） | ✅ | 自动选择 `usb-ai-agent-linux-loong64`；来自平台预编译（Go 1.15.6）；桌面窗口依赖目标系统 GTK3/WebKit2GTK |
| Linux mips64el（龙芯 MIPS64el） | ✅ | `uname -m` 为 `mips64` / `mips64el` / `mips64le` 均可识别，自动选择 `usb-ai-agent-linux-mips64el`；来自平台预编译（Go 1.13.8）；桌面窗口依赖目标系统 GTK3/WebKit2GTK |
| Linux sw_64（申威） | ✅ | `uname -m` 为 `sw_64` / `sw64` / `sunway` 均可识别，自动选择 `usb-ai-agent-linux-sw64`；来自平台预编译（Go 1.18.7 sw1.0.0-SP.1）；桌面窗口依赖目标系统 GTK3/WebKit2GTK |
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

Go 官方工具链（截至 Go 1.24）不包含申威 `sw_64` 后端，且不同目标平台的 Go 版本差异较大。项目已将打包平台按各系统最低 Go 版本构建的 5 个静态二进制提取并放入 `prebuilt/`，**默认打包直接使用它们**，本机不需要安装 Go：

| 文件 | 目标架构 | 平台 Go 版本 | 来源 |
|---|---|---|---|
| `prebuilt/usb-ai-agent-linux-amd64` | x86_64 | go1.13.8 | 平台 `.deb`（0.1.5-2） |
| `prebuilt/usb-ai-agent-linux-arm64` | aarch64 | go1.13.8 | 平台 `.deb`（0.1.5-2） |
| `prebuilt/usb-ai-agent-linux-loong64` | loongarch64 | go1.15.6 | 平台 `.deb`（0.1.5-2） |
| `prebuilt/usb-ai-agent-linux-mips64el` | mips64el | go1.13.8 | 平台 `.deb`（0.1.5-2） |
| `prebuilt/usb-ai-agent-linux-sw64` | sw_64 | go1.18.7 sw1.0.0-SP.1 | 平台 `.deb`（0.1.5-2） |

- 5 个二进制均为 `CGO_ENABLED=0` 静态 ELF 可执行文件，版本号 0.1.5，不依赖目标系统动态库；校验值见 `prebuilt/SHA256SUMS`（在项目根目录执行 `sha256sum -c prebuilt/SHA256SUMS`）。
- 默认 `./build.sh` 直接打包 `prebuilt/` 中的产物（优先于源码编译）；需要从源码重新编译时执行 `REBUILD_FROM_SOURCE=1 ./build.sh`，会编译 amd64 / arm64 / loong64 / mips64el 四个架构，sw64 仍使用预编译产物（也可用 `SW64_BIN=/path/to/usb-ai-agent-linux-sw64` 覆盖）。
- 若后续代码更新需要重新生成某架构二进制，可在对应架构/平台重新打 `.deb` 后从包内 `/usr/lib/usb-ai-agent/bin/` 取出替换 `prebuilt/` 中对应文件，或使用支持该架构的 Go 工具链；替换后执行 `./build.sh` 即可重新生成五架构单文件脚本。

### 2. 依赖情况

核心程序是纯 Go 标准库实现、`CGO_ENABLED=0` 静态编译的二进制，**目标机不需要安装 Go、glibc 开发库或 Python 即可运行 CLI 与网页/HTTP 服务**。不同使用方式的依赖如下：

| 组件 / 模式 | 依赖 | 缺失时的表现 |
|---|---|---|
| 单文件自解压 `usb-ai-agent.sh` | Linux + bash + 常见基础命令：`readlink`、`dirname`、`uname`、`awk`、`tail`、`tar`、`gzip`、`mkdir`、`chmod`、`cat`；脚本所在目录可写且允许执行（非 `noexec`），可用空间约 40MB | 解压失败并给出提示；极少数组件缺失的 initramfs/嵌入式系统可改用目录版或自行解压 |
| 核心二进制（CLI / 本地服务） | 仅 Linux 内核（amd64/arm64/loong64/mips64el/sw64）；无外部动态库、无 Go 运行时、无网络资源（前端 HTML/CSS/JS 已内嵌） | — |
| 桌面应用窗口（默认） | Python 3.6+ + PyGObject（`python3-gi`）+ GTK 3（含 `Gtk 3.0` typelib，常见包名 `gir1.2-gtk-3.0`）+ WebKit2GTK 运行库：优先 **4.1**（`libwebkit2gtk-4.1-0` / `libwebkit2gtk-4.1.so.0`），兼容 **4.0**（含 2.28.x 版本，如 `libwebkit2gtk-4.0-37` / `libwebkit2gtk-4.0.so.37`，需要 `gir1.2-webkit2-4.0` typelib）+ 图形桌面（X11 或 Wayland，推荐有 XWayland） | `desktop_app.py` 退出码 3，`launch.sh` 自动回退到浏览器网页模式；也可直接用 `-cli` 或 `-web -no-open` |
| 浏览器网页模式 | 一个可用的现代浏览器；`xdg-open`（用于自动打开，非必需，可加 `-no-open` 手动访问 127.0.0.1 地址） | 服务仍会启动并在终端打印地址，可手动打开或 SSH 端口转发 |
| 桌面窗口的 WebKit2 GI 绑定 | 项目已随包携带 `app/typelibs/`（`WebKit2-4.1`、`WebKit2WebExtension-4.1`、`JavaScriptCore-4.1`、`Soup-3.0` typelib，约 400KB） | 4.1 系统无需单独安装 `gir1.2-webkit2-4.1`；但 **`libwebkit2gtk-*.so` 运行库和 GTK3 必须由系统提供**（typelib 只是 GI 元数据，不含 `.so` 共享库）。4.0（含 2.28.1 旧系统）需系统已安装 `gir1.2-webkit2-4.0`（Debian 包推荐依赖会自动安装）或把对应 typelib 放入 `app/typelibs/` |
| 模型 API 访问 | 能访问所填 API Base URL 的网络（或本机/内网模型服务/Ollama）；需要代理时可在设置或环境变量中配置 | 连接测试/对话会返回网络错误提示 |

#### 桌面窗口依赖安装参考（Debian / Ubuntu / 麒麟等 apt 系）

```bash
# 大多数桌面发行版已预装；精简系统缺失时可安装：
sudo apt install python3 python3-gi gir1.2-gtk-3.0 libwebkit2gtk-4.1-0
# 项目已自带 WebKit2 typelib；若系统包可用，也可安装：
# sudo apt install gir1.2-webkit2-4.1
```

> 说明：麒麟/UOS/Ubuntu 等带桌面的系统通常已经具备 Python3 + PyGObject + GTK3 + WebKit2GTK 4.1。若目标机没有 Python3 或桌面环境（如 SSH 服务器、最小化容器），可直接用 `./usb-ai-agent.sh -cli`，或在服务器上 `./usb-ai-agent.sh -web -no-open` 后通过 SSH 端口转发访问。

#### 没有依赖冲突的设计

- Go 二进制静态编译（`CGO_ENABLED=0 -tags netgo`），不依赖目标机的 glibc 版本，也不要求系统安装 Go；
- 前端全部内嵌在二进制中，不使用 CDN、在线字体或外部 JS/CSS；
- 桌面窗口仅使用系统已有 GTK3/WebKit2 运行库，并把所需的 GI typelib 随包携带，降低系统缺少 `gir1.2-webkit2-4.1` 时的失败概率；
- 单文件版和目录版共用同一套 `launch.sh`、配置文件与数据格式，切换运行方式或架构不需要转换数据。

---

## 快速开始

### 方式 A：单文件版（推荐，U 盘只放一个文件）

把构建产物 `dist/usb-ai-agent.sh` 复制到 U 盘任意目录（例如 U 盘根目录），直接执行：

```bash
cd /media/kylin/USB        # 替换为你的 U 盘挂载目录
chmod +x usb-ai-agent.sh   # 如果复制后丢失执行权限
./usb-ai-agent.sh          # 默认：打开桌面应用窗口
./usb-ai-agent.sh -cli     # 终端交互模式
./usb-ai-agent.sh -cli "检查网络"   # 终端单次执行一句话后退出
./usb-ai-agent.sh -web     # 浏览器网页模式
./usb-ai-agent.sh -version # 查看版本号
./usb-ai-agent.sh -h       # 查看帮助
```

首次运行（或更新版本后再次运行）会在脚本同级目录自动生成隐藏目录 `.usb-ai-agent/`：

```
U盘目录/
├─ usb-ai-agent.sh              # 只需要复制这一个文件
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

- **升级**：用新版 `usb-ai-agent.sh` 覆盖旧文件后运行即可，版本标记不一致时自动重新解压程序文件，原有 `config.json` 和 `data/` 保留。
- **卸载 / 重置**：删除 `usb-ai-agent.sh` 与 `.usb-ai-agent/` 即可；只删 `data/` 可清空历史会话和报告，保留配置。
- **U 盘要求**：建议 exFAT（Windows/macOS/Linux 通用）或 FAT32；挂载需可写且允许执行（不能是 `noexec`）；解压后运行文件约 34MB，建议预留 40MB 以上空间。
- **注意事项**：脚本依赖 `awk`、`tail`、`tar`、`gzip` 等基础命令，极简系统若缺少这些命令，可改用目录版解压后直接运行 `bin/` 下的二进制。

### 方式 B：目录版 / 源码目录运行

复制整个 `dist/usb-ai-agent/` 到 U 盘根目录（约 34MB），进入该目录执行：

```bash
cd /path/to/usb-ai-agent
chmod +x launch.sh desktop_app.py bin/*   # 若权限丢失
./launch.sh                               # 默认打开桌面应用窗口
./launch.sh -cli                          # 终端交互模式
./launch.sh -cli "检查网络"                # 终端单次执行
./launch.sh -web                          # 浏览器网页模式
```

在源码目录（`/home/kylin/code/usb-ai-agent`）也可执行 `./build.sh` 后直接运行 `./launch.sh`。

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
| 无参数 / `-app` / `--desktop` / `-gui` | 打开独立桌面应用窗口（默认方式） |
| `-cli` / `--cli` | 终端交互模式；后面可跟一句话做单次执行 |
| `-web` / `--web` / `-browser` / `--browser` | 浏览器网页模式；可追加二进制参数 `-port`、`-no-open` |
| `-version` / `--version` | 打印版本号并退出 |
| `-h` / `--help` | 显示帮助 |

桌面窗口模式不接受额外参数；终端/网页模式的参数会透传给二进制。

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

> 桌面窗口兼容性：`desktop_app.py` 会按本机运行库自动选择 WebKit2GTK 4.1 或 4.0，并兼容 WebKit2GTK 2.28.x（WebKit2 4.0）的旧 API（没有 `evaluate_javascript` 时回退 `run_javascript`，缺少硬件加速策略等属性时自动跳过）；前端也做了旧内核回退（无 Fetch 流 / `AbortController` 时使用 XHR 流式读取，无 flex gap 时用 margin 间距回退）。旧系统缺少 Python3/GTK3/WebKit 或没有图形桌面时，仍会自动回退浏览器模式或直接使用 CLI。

### 首次配置流程

- **桌面窗口 / 网页模式**：首次打开会自动弹出“接口与模型设置”，选择服务商预设、填写 API Key、点击“测试连接”，保存即可开始对话。
- **终端模式（`-cli`）**：首次运行进入配置向导（服务商 → API 格式 → Base URL → 模型名 → API Key 不回显输入 → 代理 → 默认权限模式 → 测试连接）；之后可随时输入 `/settings` 重新配置。
- 所有模式共用同一份 `config.json`（权限 `600`），换一种方式打开无需重配。

配置项要点：

- 选择服务商预设会自动填入 **API 格式 / Base URL / 建议模型名**，均可手动修改；
- 切换服务商会清空已填 Key，需填写新服务商的 Key；
- 可点击“拉取模型”调用 `/models` 获取可用模型（部分服务商或网关可能不支持该接口）；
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
- 会话列表可点击恢复历史会话；模型只接收最近若干轮（受 `contextCharBudget` 限制，默认 10 万字符），完整历史始终保留在 U 盘。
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
| `maxToolRounds` | `25` | 单次任务最大工具调用轮数（1–100） |
| `requestTimeoutSec` | `180` | 单次模型请求超时秒数（10–1800） |
| `shellTimeoutSec` | `60` | `run_shell` 默认超时秒数（1–300） |
| `maxOutputChars` | `16000` | 单个工具输出上限字符数（1000–100000） |
| `contextCharBudget` | `100000` | 发送给模型的历史上下文预算字符数（4000–2000000） |
| `maxTokens` | `8192` | 最大输出 tokens（主要用于 Anthropic 请求，256–65536） |

---

## 界面与交互

- **桌面应用窗口**：GTK 3 + WebKit2 内嵌前端；**默认 800×600**，可自由缩放，最小 640×480；宽度 ≥ 760px 显示固定侧边栏，小于 760px 折叠为抽屉菜单。
- **字体与字号**：CSS 全部使用 `rem` 相对单位；`desktop_app.py` 读取系统 GTK 字体族与字号（`gtk-font-name` / `gtk-xft-dpi`，以默认 10pt/96dpi 对应 16px 根字号为基准换算），在页面渲染前注入并在系统字体设置变化时实时刷新；浏览器模式跟随浏览器默认字号与页面缩放。
- **主题**：右上角太阳/月亮按钮一键切换深色/浅色；设置弹窗中也可选择并实时预览；主题保存到 `config.json` 的 `theme` 字段，下次启动自动沿用（窗口原生底色同步，避免启动闪黑/闪白）。
- **窗口快捷键**：`F5`/`Ctrl+R` 刷新，`F11` 全屏，`F12`/`Ctrl+Shift+I` 开发者工具；外部链接自动用默认浏览器打开，不会让应用窗口跳转离开。
- **界面功能**：左侧历史会话列表与新建对话；右上模型徽标/权限选择；顶部权限模式提示条；欢迎页 2×2 排查任务卡片；流式回复与思考过程折叠；工具调用状态卡片（可展开输出）；Markdown 渲染与代码块复制；操作确认弹窗；设置弹窗（服务商预设、API 格式、模型拉取、测试连接、代理、超时、上下文预算、主题等）；保存/读取路径提示。
- **渲染兼容**：默认软件渲染，规避国产 ARM + UKUI/Wayland 下 GTK3/WebKitGTK 的 GL/DMABUF 合成闪烁与白块；存在 `DISPLAY` 时优先 X11（XWayland）后端。如需尝试硬件加速或 Wayland 原生后端，可设环境变量 `USB_AI_AGENT_ENABLE_GPU=1` 或 `USB_AI_AGENT_WAYLAND_NATIVE=1`。
- **窗口图标**：`app/icon.png`（盾牌图标），替代默认 Python 图标。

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
├─ usb-ai-agent/                       # 目录版（约 34MB，已解压）
│  ├─ launch.sh
│  ├─ desktop_app.py
│  ├─ app/{icon.png,typelibs/}
│  ├─ bin/{usb-ai-agent-linux-amd64,usb-ai-agent-linux-arm64,usb-ai-agent-linux-loong64,usb-ai-agent-linux-mips64el,usb-ai-agent-linux-sw64}
│  ├─ README.md
│  └─ config.example.json
└─ usb-ai-agent-<VERSION>-linux.tar.gz  # 目录版压缩包（约 13MB）
```

单文件版由 `packaging/selfextract.sh.in` 模板生成：脚本末尾追加 `__PAYLOAD_BELOW__` 标记和 `tar -czf` 压缩 payload；首次运行按行号定位标记并用 `tail | tar -xzf -` 解压到 `.usb-ai-agent/`。隐藏目录内的 `.version` 记录 payload 标记（当前为 `0.1.5-5arch`），旧版 3 架构解压目录即使主版本号相同也会自动重新解压，补齐五架构二进制与脚本。`bin/`、`dist/` 已在 `.gitignore` 中排除，`prebuilt/` 中的五架构预编译二进制随仓库提交；克隆后运行 `./build.sh`（无需安装 Go）即可重新生成单文件版。

### 本地 Mock 模型

`dev/mockllm.py` 监听本地 `18080` 端口，仅用 Python 标准库；会依次模拟 `get_system_info` → `run_shell` → 可选 `write_report` → 最终 Markdown 文本总结，用于无真实 API Key 时联调与测试。

---

## Debian / 麒麟平台打包

仓库根目录包含完整的 `debian/` 打包目录，可用于 Debian / Ubuntu / 麒麟 / UOS 的 Debian 打包平台按各架构（amd64、arm64、loong64、mips64el、sw64）构建 `.deb` 或源码包；当前源码包版本为 `0.1.5-3`（见 `dist/deb/`）：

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
- `debian/source/options` 将 `prebuilt/`、`.git/`、`dist/`、`bin/` 排除在 Debian 源码包之外，打包平台始终从源码编译，源码包保持约 300KB。
- 安装布局：
  - `/usr/lib/usb-ai-agent/bin/usb-ai-agent-linux-<arch>`：静态 Go 二进制；
  - `/usr/lib/usb-ai-agent/launch.sh`、`desktop_app.py`、`app/`：桌面窗口与 WebKit typelib；
  - `/usr/bin/usb-ai-agent`：启动包装脚本，配置与数据默认存放到 `$XDG_DATA_HOME/usb-ai-agent`（通常为 `~/.local/share/usb-ai-agent/`），可用 `USB_AGENT_HOME` 覆盖；
  - `/usr/share/applications/usb-ai-agent.desktop`、图标和 man 手册。
- 运行时桌面依赖放在 `Recommends`，核心 CLI/网页服务没有额外动态库依赖；可选 `python3`、`python3-gi`、`gir1.2-gtk-3.0`、`libwebkit2gtk-4.1-0 | libwebkit2gtk-4.0-37`。
- `desktop_app.py` 已支持 WebKit2GTK 4.1 / 4.0 自动探测；若系统只有 4.0，需要目标系统安装 `gir1.2-webkit2-4.0` 或把对应 typelib 放入 `app/typelibs/`。

## 项目结构

| 文件 / 目录 | 职责 |
|---|---|
| `main.go` | 启动参数解析、CLI/网页模式分流、随机端口监听、浏览器打开、信号退出 |
| `desktop_app.py` | 桌面应用窗口：启动本地 Go 服务并嵌入 WebKit2，注入系统字体/软件渲染设置，处理外链/快捷键/退出清理 |
| `web/` | 内嵌前端（原生 HTML/CSS/JS，无外部依赖、无 CDN）：`index.html`、`style.css`、`app.js`、`theme-init.js` |
| `web.go` / `web_assets.go` | `webAsset()` 从 `web_assets.go` 的生成映射中读取内嵌前端资源（适配 Go 1.13，无需 `embed`） |
| `config.go` / `providers.go` | 配置结构、默认值、校验与归一化；服务商预设与模型建议 |
| `llm.go` | OpenAI 兼容 / Anthropic 流式客户端、工具调用解析、连接测试、模型列表拉取 |
| `agent.go` | Agent 循环、权限决策、确认流程、消息清洗、上下文裁剪、系统提示 |
| `shellclass.go` | shell 词法分析、只读白名单、灾难性命令检测 |
| `tools.go` | 11 个诊断工具的实现、参数校验与执行 |
| `session.go` | 会话 JSONL 落盘与恢复、Markdown 报告、审计日志 |
| `server.go` | 本地 HTTP API、SSE 事件流、并发布局与安全响应头 |
| `cli.go` | 终端交互模式：配置向导、REPL 命令、流式渲染、y/N 确认、单次执行 |
| `launch.sh` | 架构检测、二进制定位、桌面窗口启动与浏览器回退、日志过滤 |
| `app/icon.png` | 窗口图标 |
| `app/typelibs/` | 随包携带的 WebKit2 GI typelib（`WebKit2-4.1`、`WebKit2WebExtension-4.1`、`JavaScriptCore-4.1`、`Soup-3.0`） |
| `packaging/selfextract.sh.in` | 单文件自解压启动器模板 |
| `prebuilt/` | 平台按最低 Go 版本预编译的五架构静态二进制及 `SHA256SUMS` / 说明；`./build.sh` 默认直接打包它们，不进入 Debian 源码包 |
| `debian/` | Debian/Ubuntu/麒麟打包目录（control、rules、changelog、source/options、desktop、man 等）；当前版本 `0.1.5-3` |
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
- 一次只允许一个任务执行；可在界面点击“停止”或终端中断当前任务。
- 所有工具调用及决策写入 `data/audit.log`，可事后追溯。
- 配置权限 600；所有数据本地保存，不上传到除你配置的模型 API 之外的任何服务。

### 已知限制

- 权限/命令分类是静态启发式，**不是安全沙箱**；无法阻止运行自定义脚本、解释器代码或利用合法命令的副作用；不要在生产关键机器上无条件使用完全访问模式。
- 不会自动提权；`sudo` 需要交互输入密码，模型执行 `sudo` 可能失败，需要用户手动处理。
- 未签名二进制可能在启用安全启动/安全加固的系统上被拦截；需要以当前用户权限运行。
- 目前提供 Linux amd64 / arm64 / loong64 / mips64el / sw64 五架构静态二进制（平台最低 Go 版本预编译并集成在 `prebuilt/`）；未提供 Windows / macOS 版本。
- 桌面窗口依赖系统 GTK3 + WebKit2GTK 4.1 运行库；纯 SSH 或缺少依赖的环境请使用 CLI 或浏览器模式。
- 单文件自解压依赖基础 shell 工具（`awk`/`tail`/`tar`/`gzip` 等）和 U 盘可写、可执行挂载权限。
- 会话与审计日志为明文；API Key 以明文保存于权限 600 的 `config.json`，不适合多人共享同一 U 盘或不受信任的物理环境。
- 无内置自动更新/签名校验；升级请替换新版 `usb-ai-agent.sh` 并自行确认来源可靠。

---

## 常见问题 FAQ

**Q：`usb-ai-agent.sh` 可以全架构共用吗？会不会有依赖问题？**
A：脚本本身是架构无关的 bash 自解压器，内置 `linux/amd64`、`linux/arm64`、`linux/loong64`（龙芯）、`linux/mips64el`（龙芯 MIPS64el）、`linux/sw64`（申威）五套 Go 静态二进制，同一份脚本可在这些架构的 Linux 上直接运行，按 `uname -m` 自动选择（`mips64`/`mips64el`/`mips64le` 均映射到 mips64el，`sw_64`/`sw64`/`sunway` 均映射到 sw64）；其他架构（armv7、riscv64 等）以及 Windows/macOS 暂不支持。依赖方面：CLI 与本地 HTTP 服务只依赖 Linux 内核，不需要 Go/Python/glibc 动态库；单文件解压需要基础命令 `awk/tail/tar/gzip/readlink` 等以及可写可执行的 U 盘目录；桌面窗口额外依赖系统的 Python3 + PyGObject + GTK3 + WebKit2GTK 4.1/4.0 运行库（项目自带 WebKit2 typelib，但不含 `.so` 运行库），缺失时自动回退浏览器模式，或直接用 `-cli` / `-web -no-open`；浏览器模式需要一个现代浏览器。详细矩阵见[支持架构与依赖说明](#支持架构与依赖说明)。

**Q：五个架构的二进制从哪来？本机需要安装 Go 才能构建单文件脚本吗？**
A：不需要。`prebuilt/` 已放入平台按最低 Go 版本（amd64/arm64/mips64el 为 go1.13.8、loong64 为 go1.15.6、sw64 为 go1.18.7 sw1.0.0-SP.1）构建并导出的 5 个静态二进制，并附 `prebuilt/SHA256SUMS` 校验值；直接执行 `./build.sh` 即会打包它们生成 `dist/usb-ai-agent.sh`。如需重新从源码编译，可执行 `REBUILD_FROM_SOURCE=1 ./build.sh`（需要本地 Go ≥ 1.13，支持 amd64/arm64/loong64/mips64el；sw64 仍需平台预编译产物或 `SW64_BIN` 指定）。

**Q：需要把整个项目文件夹放到 U 盘吗？会不会太大？**
A：不需要。U 盘只需要放 `dist/usb-ai-agent.sh` 一个文件（约 13MB），它内置 amd64/arm64/loong64/mips64el/sw64 五架构程序、桌面窗口脚本和 WebKit2 typelib；首次运行自动在同目录生成隐藏目录 `.usb-ai-agent/`（解压后约 34MB，含程序、配置与会话数据）。也可以改用目录版 `dist/usb-ai-agent/`（约 34MB）。源码、测试、`dev/`、`web/`、打包中间文件都不需要放。

**Q：单文件版第一次运行后 U 盘上多了 `.usb-ai-agent/` 隐藏目录？**
A：这是正常运行文件和解压目录：`config.json`（接口配置）与 `data/`（会话、报告、审计）都在里面。不要删除它，否则配置和历史会话会丢失；升级时直接用新版 `usb-ai-agent.sh` 覆盖旧脚本再运行即可，版本号变化会自动重新解压程序文件，配置和数据保留。

**Q：终端运行 `./launch.sh` 报“找不到对应架构的程序”？**
A：`launch.sh` 会在脚本所在目录的 `bin/` 下找二进制（兼容源码目录回退到 `dist/usb-ai-agent/bin/`）。在源码目录请先执行 `./build.sh`；复制到 U 盘时要把整个 `usb-ai-agent` 目录（含 `bin/`）一起复制。另外确认可执行权限：`chmod +x launch.sh desktop_app.py bin/*`。

**Q：U 盘挂载为 `noexec` / 提示权限不足？**
A：执行 `chmod +x launch.sh desktop_app.py bin/*`。如果 U 盘挂载为 `noexec`（部分系统的默认安全策略），需要重新挂载加 `exec`，或把 `usb-ai-agent` 目录/单文件版复制到本地磁盘运行（数据仍可通过 `-home` 指回 U 盘）。

**Q：`./launch.sh` 默认打开什么？怎么切换终端模式或浏览器模式？**
A：默认打开独立桌面应用窗口（GTK WebKit2 内嵌对话界面，不是浏览器标签页）；`./launch.sh -cli` 进入纯终端模式，`./launch.sh -web` 使用浏览器打开。桌面窗口不可用时（无图形界面或缺少 GTK/WebKit2）会自动回退到浏览器模式。

**Q：桌面窗口打不开 / 提示回退到浏览器？**
A：桌面窗口需要系统有 Python3、PyGObject（`python3-gi`）、GTK3（`gir1.2-gtk-3.0`）和 WebKit2GTK 运行库以及图形桌面（`DISPLAY` 或 `WAYLAND_DISPLAY`）。优先使用 WebKit2GTK 4.1（`libwebkit2gtk-4.1-0`）；也兼容 4.0（含 WebKitGTK 2.28.x 旧系统，如麒麟 V10.1 的 `libwebkit2gtk-4.0-37` + `gir1.2-webkit2-4.0`）。项目自带 4.1 typelib，4.0 系统请安装 `gir1.2-webkit2-4.0`（以及 `gir1.2-javascriptcoregtk-4.0` 等依赖）或把它们放入 `app/typelibs/`。无桌面环境或依赖缺失时请直接用 `./launch.sh -cli` 或 `./launch.sh -web -no-open`。

**Q：界面老是闪烁、出现白块或花屏？**
A：这是部分国产 ARM 设备（如飞腾 + UKUI/Wayland）下 GTK3 + WebKitGTK 的 GL/DMABUF 加速合成兼容性问题。程序现在默认：
- 存在 `DISPLAY` 时优先走 X11（XWayland）后端；
- 强制 WebKit 软件渲染（禁用 DMABUF 渲染器、加速合成、WebGL 与加速 2D 画布，并令 GTK 不走 GL）；
- 移除界面里的毛玻璃（backdrop blur）效果；
- 窗口底色与当前主题一致，避免加载时闪白/闪黑。

正常使用无需额外配置。若你的设备 GPU 加速正常、想尝试硬件渲染，可用 `USB_AI_AGENT_ENABLE_GPU=1 ./launch.sh`；想强制 Wayland 原生后端可用 `USB_AI_AGENT_WAYLAND_NATIVE=1 ./launch.sh`。若仍有异常，可临时用 `./launch.sh -web` 在浏览器中打开同一界面。

**Q：怎么切换浅色背景 / 深色主题？**
A：在桌面窗口或网页界面右上角点击太阳/月亮图标即可一键切换；也可以在“接口与模型设置”弹窗中选择“界面主题”（深色/浅色），保存后写入 `config.json` 的 `"theme": "light"` 或 `"dark"`，下次启动自动沿用。终端模式可手动编辑 `config.json` 里的 `theme` 字段：

```json
{
  "theme": "light"
}
```

**Q：默认窗口多大？字体能跟随系统字体大小吗？**
A：桌面窗口默认 800×600（窗口内容区，缩放时布局自适应；宽度小于 760px 时侧边栏折叠为抽屉），最小 640×480。界面文字采用 `rem` 相对字号，桌面窗口启动时读取系统 GTK 字体族与字号（`gtk-font-name` / `gtk-xft-dpi`，以默认 10pt/96dpi 对应 16px 根字号）并注入页面，系统调大/调小字体后界面文字会同步缩放并实时更新；浏览器模式跟随浏览器默认字号和页面缩放。默认窗口大小也可用 `desktop_app.py --size 1000x700` 手动指定。

**Q：网页/桌面窗口模式下怎么重新配置？**
A：点击窗口右上角的模型徽标（或左下角“接口与模型设置”），修改后点“测试连接”再保存；终端模式输入 `/settings`。

**Q：提示“API Key 无效（HTTP 401）”或“接口地址或模型不存在（HTTP 404）”？**
A：在设置里检查：Base URL 是否要带 `/v1`（不同服务商规则不同）、API 格式是否选对、模型名是否可用（可点“拉取模型”验证）、Key 是否有该模型权限/余额。设置里的“测试连接”可快速定位。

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
