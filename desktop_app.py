#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""U盘 AI 诊断助手 —— 桌面应用窗口（GTK 3 + WebKit2 嵌入现有网页界面）。

由 launch.sh 默认调用：优先在 GTK3 + WebKit2 独立应用窗口中打开对话界面。
窗口本身只负责：
  1. 启动本地 Go 服务（随机空闲端口，仅监听 127.0.0.1）；
  2. 用 WebKit2.WebView 加载 http://127.0.0.1:<port>/ 并显示在桌面窗口里；
  3. 关闭窗口时自动停止本地服务。
接口配置、对话、工具确认、历史会话等全部沿用现有网页界面与 U 盘数据目录。

退出码约定（供 launch.sh 判断后续回退方案）：
  0   正常退出
  3   当前环境缺少图形界面或 WebKit2 运行库；launch.sh 会改用系统浏览器的
      独立应用窗口模式（Chromium --app / Firefox 专用窗口），无需安装 WebKit2
  4   本地服务启动失败
"""

import base64
import glob
import json
import mimetypes
import os
import re
import signal
import subprocess
import sys
import time
import urllib.parse
import urllib.request

EXIT_NO_GUI = 3
EXIT_SERVER = 4

APP_ID = "usb-ai-agent"
APP_NAME = "U盘 AI 诊断助手"

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
URL_RE = re.compile(r"http://127\.0\.0\.1:\d+")


RENDER_MODE = "compatible"
RENDER_GPU = False
RENDER_WAYLAND = False
# GTK 字体 DPI 归一前记录的系统 DPI 缩放（例如 Xft.dpi=144 -> 1.5），
# 在缺少 UKUI/GNOME 缩放设置的 X11 会话中作为界面缩放回退值。
SYSTEM_FONT_DPI_SCALE = 1.0


def _env_flag(name):
    """读取布尔环境变量：未设置返回 None；1/true/yes/on 为 True，0/false/no/off 为 False。"""
    raw = os.environ.get(name)
    if raw is None or not raw.strip():
        return None
    return raw.strip().lower() not in ("0", "false", "no", "off")


def _webkit_version():
    """不初始化 GTK 的情况下探测 WebKitGTK 运行库版本，用于决定默认渲染模式。"""
    try:
        import ctypes
        import ctypes.util

        for name in ("webkit2gtk-4.1", "webkit2gtk-4.0"):
            libname = ctypes.util.find_library(name)
            if not libname:
                continue
            try:
                lib = ctypes.CDLL(libname)
                major = lib.webkit_get_major_version()
                minor = lib.webkit_get_minor_version()
                return (int(major), int(minor))
            except Exception:
                continue
    except Exception:
        pass
    return (0, 0)


def _wayland_socket_available():
    display = os.environ.get("WAYLAND_DISPLAY")
    if not display:
        return False
    if os.path.isabs(display):
        return os.path.exists(display)
    runtime = os.environ.get("XDG_RUNTIME_DIR", "")
    return bool(runtime and os.path.exists(os.path.join(runtime, display)))


def _gpu_render_node_available():
    try:
        for node in glob.glob("/dev/dri/renderD*"):
            if os.access(node, os.R_OK | os.W_OK):
                return True
    except Exception:
        pass
    return False


def configure_rendering_env():
    """在初始化 GTK / WebKit 之前决定窗口渲染后端。

    历史兼容模式（compatible）强制 X11 + 软件渲染，用于规避旧版
    WebKitGTK/国产 ARM 桌面下 GL/DMABUF 合成出现的闪烁、白块或花屏；
    性能模式（performance）优先使用 Wayland 原生后端并启用硬件加速。

    默认自动选择：
      - Wayland 会话 + 可用的 GPU 渲染节点 + WebKitGTK >= 2.42：性能模式；
      - 其余情况（如旧版 WebKitGTK 4.0/2.38）：兼容模式（X11 + 软件渲染）。

    可用环境变量覆盖：
      USB_AI_AGENT_RENDER_MODE=auto|performance|compatible
      USB_AI_AGENT_ENABLE_GPU=1/0
      USB_AI_AGENT_WAYLAND_NATIVE=1/0
    """
    global RENDER_MODE, RENDER_GPU, RENDER_WAYLAND

    mode_opt = os.environ.get("USB_AI_AGENT_RENDER_MODE", "").strip().lower()
    gpu_opt = _env_flag("USB_AI_AGENT_ENABLE_GPU")
    wayland_opt = _env_flag("USB_AI_AGENT_WAYLAND_NATIVE")
    wayland_session = _wayland_socket_available()

    if mode_opt in ("performance", "gpu", "wayland"):
        performance = True
    elif mode_opt in ("compatible", "software", "safe"):
        performance = False
    elif gpu_opt is True:
        performance = True
    elif gpu_opt is False:
        performance = False
    else:
        version = _webkit_version()
        performance = (
            wayland_session
            and _gpu_render_node_available()
            and version >= (2, 42)
        )

    RENDER_GPU = bool(performance or gpu_opt is True)
    RENDER_WAYLAND = bool(wayland_session and (performance or wayland_opt is True))
    if RENDER_GPU:
        RENDER_MODE = "performance"
        # 清掉可能从桌面环境继承的禁用项，确保使用硬件加速与 DMABUF 合成
        for key in (
            "WEBKIT_DISABLE_DMABUF_RENDERER",
            "WEBKIT_DISABLE_COMPOSITING_MODE",
            "GDK_GL",
        ):
            os.environ.pop(key, None)
        if RENDER_WAYLAND:
            os.environ["GDK_BACKEND"] = "wayland"
        elif os.environ.get("DISPLAY") and wayland_opt is not True:
            os.environ["GDK_BACKEND"] = "x11"
    else:
        RENDER_MODE = "compatible"
        os.environ.setdefault("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
        os.environ.setdefault("WEBKIT_DISABLE_COMPOSITING_MODE", "1")
        os.environ.setdefault("GDK_GL", "disable")
        if RENDER_WAYLAND:
            # 显式使用 Wayland 原生后端时必须覆盖桌面环境继承的 GDK_BACKEND=x11
            os.environ["GDK_BACKEND"] = "wayland"
        elif os.environ.get("DISPLAY"):
            os.environ["GDK_BACKEND"] = "x11"


configure_rendering_env()


def read_theme(home):
    """读取 config.json 里的主题（dark / light），用于设置窗口底色，避免加载时闪白/闪黑。"""
    try:
        with open(os.path.join(home, "config.json"), "r", encoding="utf-8") as f:
            data = json.load(f)
        t = str(data.get("theme", "dark")).strip().lower()
        return "light" if t == "light" else "dark"
    except Exception:
        return "dark"


def _env_scale(name):
    """读取缩放比例环境变量，支持 1.5 或 150% 写法；auto/非法值返回 None。"""
    raw = os.environ.get(name)
    if raw is None:
        return None
    raw = raw.strip()
    if not raw or raw.lower() == "auto":
        return None
    try:
        if raw.endswith("%"):
            val = float(raw[:-1]) / 100.0
        else:
            val = float(raw)
        if 0.4 <= val <= 4.0:
            return val
    except Exception:
        pass
    return None


def _gsettings_unpack(schema, key):
    """读取 GSettings 值（不存在或读取失败返回 None）。"""
    try:
        import gi

        gi.require_version("Gio", "2.0")
        from gi.repository import Gio

        src = Gio.SettingsSchemaSource.get_default()
        if src is None or src.lookup(schema, True) is None:
            return None
        settings = Gio.Settings.new(schema)
        variant = settings.get_value(key)
        if variant is None:
            return None
        return variant.unpack()
    except Exception:
        return None


def _gsettings_number(schema, key):
    try:
        val = _gsettings_unpack(schema, key)
        if val is None or isinstance(val, bool):
            return None
        return float(val)
    except Exception:
        return None


def _gtk_xft_dpi():
    """读取 GTK 的 Xft DPI（96 为默认值）。"""
    try:
        import gi

        gi.require_version("Gtk", "3.0")
        from gi.repository import Gtk

        st = Gtk.Settings.get_default()
        if st is not None:
            raw = st.get_property("gtk-xft-dpi")
            if raw and raw > 0:
                dpi = float(raw) / 1024.0
                if 48.0 <= dpi <= 384.0:
                    return dpi
    except Exception:
        pass
    return None


def _kylin_wlcom_scale(Gdk=None):
    """读取 UKUI/Kylin Wayland 合成器保存的输出缩放比例（含 125/150/175%）。"""
    try:
        path = os.path.join(os.path.expanduser("~"), ".config", "kylin-wlcom", "config.json")
        with open(path, "r", encoding="utf-8") as f:
            data = json.load(f)
        outputs = data.get("outputs") or {}
        entries = []
        for item in outputs.values():
            if not isinstance(item, dict) or not item.get("enabled", True):
                continue
            try:
                sc = float(item.get("scale", 0))
            except Exception:
                continue
            if 0.5 <= sc <= 4.0:
                entries.append((item, sc))
        if not entries:
            return None
        # 尽量匹配主屏物理分辨率；匹配不到时取最大输出缩放
        if Gdk is not None:
            try:
                display = Gdk.Display.get_default()
                if display is not None and display.get_n_monitors() > 0:
                    mon = display.get_monitor(0)
                    geom = mon.get_geometry()
                    scale = float(mon.get_scale_factor() or 1.0)
                    phys_w = int(round(geom.width * scale))
                    phys_h = int(round(geom.height * scale))
                    matches = []
                    for item, sc in entries:
                        try:
                            if int(item.get("width") or 0) == phys_w and int(item.get("height") or 0) == phys_h:
                                matches.append(sc)
                        except Exception:
                            pass
                    if matches:
                        return max(matches)
            except Exception:
                pass
        return max(sc for _, sc in entries)
    except Exception:
        return None


def neutralize_font_dpi(Gdk=None):
    """把 GTK 字体 DPI 归一为 96，避免 WebKitGTK 再次按 DPI 放大网页字号。

    WebKitGTK 会根据 gtk-xft-dpi 额外放大 CSS 字号（例如 Xft.dpi=144 时
    显式 font-size:16px 会被按 24px 渲染），而窗口/布局仍按 CSS 像素排列，
    这会在 125%/150% 等 X11 缩放下造成文字与布局错位。这里先把原始 DPI
    比例记录到 SYSTEM_FONT_DPI_SCALE，供 system_ui_scale() 作为缩放回退值，
    再把 gtk-xft-dpi 归一为 96，让界面整体缩放统一由 WebView 页面缩放完成；
    同时监听系统 DPI 变化，避免其他组件重新写回非 96 的 DPI。
    """
    global SYSTEM_FONT_DPI_SCALE
    try:
        import gi

        gi.require_version("Gtk", "3.0")
        from gi.repository import Gtk

        st = Gtk.Settings.get_default()
        if st is None:
            return

        def raw_dpi_value():
            try:
                raw = st.get_property("gtk-xft-dpi")
                if raw and raw > 0:
                    return float(raw) / 1024.0
            except Exception:
                pass
            if Gdk is not None:
                try:
                    screen = Gdk.Screen.get_default()
                    res = screen.get_resolution() if screen is not None else 0
                    if res and res > 0:
                        return float(res)
                except Exception:
                    pass
            return 0.0

        state = {"busy": False, "suppress_until": 0.0}

        def apply_neutralized(*_args):
            global SYSTEM_FONT_DPI_SCALE
            if state["busy"]:
                return
            try:
                dpi = raw_dpi_value()
                if dpi < 48.0 or dpi > 384.0:
                    return
                if abs(dpi - 96.0) > 0.5:
                    ratio = max(0.5, min(dpi / 96.0, 4.0))
                    SYSTEM_FONT_DPI_SCALE = ratio
                    # GTK 在 set_property 后还会再派发一次 notify（此时读到 96），
                    # 短暂忽略这次内部写回产生的通知，避免误把已记录的缩放清回 1。
                    state["suppress_until"] = time.monotonic() + 0.5
                    state["busy"] = True
                    try:
                        st.set_property("gtk-xft-dpi", 96 * 1024)
                    finally:
                        state["busy"] = False
                    log("系统字体 DPI = %.0f，已归一为 96（由页面缩放统一处理，缩放 %.2fx）" % (dpi, ratio))
                elif time.monotonic() >= state["suppress_until"]:
                    SYSTEM_FONT_DPI_SCALE = 1.0
            except Exception:
                pass

        apply_neutralized()
        try:
            st.connect("notify::gtk-xft-dpi", apply_neutralized)
        except Exception:
            pass
    except Exception as exc:
        log("归一字体 DPI 失败：%s" % exc)


def _text_scaling_factor():
    """系统字体缩放（显示缩放由页面缩放单独处理，避免重复放大）。"""
    for schema, key in (
        ("org.gnome.desktop.interface", "text-scaling-factor"),
        ("org.mate.interface", "text-scaling-factor"),
        ("org.cinnamon.desktop.interface", "text-scaling-factor"),
    ):
        val = _gsettings_number(schema, key)
        if val is not None and 0.5 <= val <= 3.0:
            return val
    return 1.0


def system_ui_scale(device_scale=1.0, Gdk=None):
    """读取 Linux 桌面界面缩放比例（支持 UKUI/Kylin 等桌面的 125/150/175% 分数缩放）。

    返回值是相对 100% 的系统界面缩放，例如 1.25 / 1.5 / 1.75 / 2.0。
    页面最终缩放会再除以 GTK/WebKit 的设备缩放（device_scale），避免重复放大。
    """
    override = _env_scale("USB_AI_AGENT_UI_SCALE")
    if override is not None:
        return override
    gdk_env = _env_scale("GDK_SCALE")
    if gdk_env is not None:
        return gdk_env
    desktop = os.environ.get("XDG_CURRENT_DESKTOP", "").upper()
    # UKUI/Kylin 的 XSETTINGS 缩放因子是浮点数，能准确反映 125/150/175/200%
    ukui = _gsettings_number("org.ukui.SettingsDaemon.plugins.xsettings", "scaling-factor")
    if ukui is not None and 0.5 <= ukui <= 4.0:
        active = _gsettings_unpack("org.ukui.SettingsDaemon.plugins.xsettings", "active")
        if active is not False and ("UKUI" in desktop or "KYLIN" in desktop or abs(ukui - 1.0) > 0.001):
            return ukui
    wlcom = _kylin_wlcom_scale(Gdk)
    if wlcom is not None:
        return wlcom
    for schema, key in (
        ("org.gnome.desktop.interface", "scaling-factor"),
        ("org.mate.interface", "window-scaling-factor"),
    ):
        val = _gsettings_number(schema, key)
        if val is not None and 0.5 <= val <= 4.0:
            return val
    dpi_ratio = SYSTEM_FONT_DPI_SCALE
    if dpi_ratio and 0.5 <= dpi_ratio <= 4.0 and abs(dpi_ratio - 1.0) > 0.02:
        return float(dpi_ratio)
    if device_scale and device_scale > 0:
        return max(0.5, min(float(device_scale), 4.0))
    return 1.0


def compute_page_zoom(ui_scale, device_scale):
    """计算补偿分数缩放所需的 WebView 页面缩放（与 WebKit 设备缩放相乘=系统缩放）。"""
    try:
        dscale = float(device_scale or 1.0)
        if dscale <= 0:
            dscale = 1.0
        zoom = float(ui_scale or 1.0) / dscale
        return round(max(0.4, min(zoom, 3.0)), 4)
    except Exception:
        return 1.0


def device_scale_for_webview(webview, Gdk=None):
    try:
        val = float(webview.get_scale_factor() or 0)
        if val > 0:
            return val
    except Exception:
        pass
    if Gdk is not None:
        try:
            display = Gdk.Display.get_default()
            if display is not None and display.get_n_monitors() > 0:
                return max(1.0, float(display.get_monitor(0).get_scale_factor() or 1.0))
        except Exception:
            pass
    return 1.0


def system_font_info():
    """读取系统 GTK 字体族与字号，换算成界面根字号（CSS 像素）。

    只处理系统字体族、字号与辅助功能字体缩放；显示缩放/DPI 缩放统一由
    WebView 页面缩放处理，从而让文字、图标、边距、侧边栏等所有 px/rem 尺寸
    一起跟随 Linux 系统界面缩放，且不会与 GTK/WebKit 的设备缩放重复放大。
    """
    family = ""
    pt = 10.0
    try:
        import gi

        gi.require_version("Gtk", "3.0")
        from gi.repository import Gtk

        st = Gtk.Settings.get_default()
        if st is not None:
            raw = str(st.get_property("gtk-font-name") or "").strip()
            m = re.match(r"^(.*?)\s+(\d+(?:\.\d+)?)$", raw)
            if m:
                family = m.group(1).strip().strip('"')
                pt = float(m.group(2))
            elif raw:
                family = raw.strip('"')
    except Exception:
        pass
    pt = max(6.0, min(pt, 32.0))
    root_px = 1.6 * pt * _text_scaling_factor()
    root_px = max(12.0, min(root_px, 48.0))
    return family, round(root_px, 2)


def font_css_script(family, root_px):
    """生成在页面文档开始时设置根字号/系统字体 CSS 变量的脚本。"""
    root_val = ("%.2f" % root_px).rstrip("0").rstrip(".") + "px"
    parts = ["r.style.setProperty('--sys-root-font-size','%s');" % root_val]
    if family:
        css_family = '"' + family.replace("\\", "\\\\").replace('"', '\\"') + '"'
        parts.append("r.style.setProperty('--sys-font-family',%s);" % json.dumps(css_family, ensure_ascii=False))
    return "(function(){try{var r=document.documentElement;" + "".join(parts) + "}catch(e){}})();"


def software_effect_script():
    """软件渲染模式下减少重绘开销（关闭渐变背景、阴影、过渡/弹窗动画）。"""
    return (
        "(function(){try{"
        "var add=function(){if(document.documentElement){document.documentElement.classList.add('reduce-effects');}};"
        "if(document.documentElement){add();}else{document.addEventListener('DOMContentLoaded',add,{once:true});}"
        "}catch(e){}})();"
    )


# 与前端/后端附件限制保持一致，用于桌面窗口原生剪贴板读取前的快速筛选
_CLIPBOARD_MIME_BY_EXT = {
    "png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "webp": "image/webp",
    "txt": "text/plain", "md": "text/markdown", "markdown": "text/markdown", "log": "text/plain",
    "json": "application/json", "yaml": "application/yaml", "yml": "application/yaml", "xml": "application/xml",
    "csv": "text/csv", "tsv": "text/tab-separated-values", "ini": "text/plain", "conf": "text/plain", "cfg": "text/plain",
    "sh": "text/x-shellscript", "bash": "text/x-shellscript", "zsh": "text/x-shellscript",
    "py": "text/x-python", "js": "text/javascript", "ts": "text/typescript", "tsx": "text/typescript", "jsx": "text/javascript",
    "go": "text/x-go", "java": "text/x-java-source", "c": "text/x-c", "h": "text/x-c", "cpp": "text/x-c++", "hpp": "text/x-c++",
    "cs": "text/x-csharp", "php": "text/x-php", "rb": "text/x-ruby", "rs": "text/x-rust", "sql": "application/sql",
    "html": "text/html", "htm": "text/html", "css": "text/css", "toml": "application/toml",
    "properties": "text/plain", "env": "text/plain", "service": "text/plain", "desktop": "text/plain",
}
_CLIPBOARD_MAX_ATTACHMENTS = 5
_CLIPBOARD_MAX_IMAGE_BYTES = 8 * 1024 * 1024
_CLIPBOARD_MAX_TEXT_BYTES = 1 * 1024 * 1024
_CLIPBOARD_MAX_TOTAL_BYTES = 20 * 1024 * 1024


def _clipboard_attachment_info(name):
    """按扩展名/MIME 判断剪贴板文件类型；返回 (mime, kind) 或 (None, None)。"""
    ext = name.rsplit(".", 1)[-1].lower() if "." in name else ""
    mime = _CLIPBOARD_MIME_BY_EXT.get(ext)
    if not mime:
        guessed, _ = mimetypes.guess_type(name)
        if guessed:
            mime = guessed.lower().split(";")[0]
    if mime == "image/jpg":
        mime = "image/jpeg"
    if mime in ("image/png", "image/jpeg", "image/gif", "image/webp"):
        return mime, "image"
    if mime and (mime.startswith("text/") or mime in (
        "application/json", "application/xml", "application/yaml", "application/x-yaml",
        "application/toml", "application/sql", "application/javascript", "application/x-sh",
    )):
        return mime, "text"
    return None, None


def _uri_to_local_path(uri):
    if not isinstance(uri, str):
        return None
    uri = uri.strip()
    if not uri or uri.startswith("#"):
        return None
    try:
        parsed = urllib.parse.urlsplit(uri)
    except Exception:
        return None
    if parsed.scheme == "file":
        if parsed.netloc not in ("", "localhost"):
            return None
        try:
            return urllib.request.url2pathname(parsed.path)
        except Exception:
            return None
    if not parsed.scheme and uri.startswith("/"):
        return urllib.parse.unquote(uri)
    return None


def _clipboard_file_entry(path):
    """读取本地剪贴板文件并生成可注入网页的附件条目。"""
    name = os.path.basename(path.rstrip("/")) or "文件"
    if not os.path.isfile(path):
        return None, "暂不支持粘贴文件夹或非本地文件「%s」" % name
    mime, kind = _clipboard_attachment_info(name)
    if not kind:
        return None, "暂不支持文件「%s」（仅支持常见图片和文本/日志/代码文件）" % name
    limit = _CLIPBOARD_MAX_IMAGE_BYTES if kind == "image" else _CLIPBOARD_MAX_TEXT_BYTES
    try:
        size = os.path.getsize(path)
    except Exception:
        return None, "无法读取文件「%s」" % name
    if size == 0:
        return None, "文件「%s」是空文件" % name
    if size > limit:
        if kind == "image":
            return None, "图片「%s」超过 8MB 大小限制" % name
        return None, "文本文件「%s」超过 1MB 大小限制" % name
    try:
        with open(path, "rb") as f:
            data = f.read(limit + 1)
    except Exception:
        return None, "读取文件「%s」失败" % name
    if len(data) > limit:
        return None, "文件「%s」超过大小限制" % name
    b64 = base64.b64encode(data).decode("ascii")
    return {
        "name": name,
        "mime": mime,
        "size": len(data),
        "dataUrl": "data:%s;base64,%s" % (mime, b64),
    }, None


def _encode_clipboard_image(pixbuf):
    """把剪贴板图片（GdkPixbuf）编码为 PNG；过大时尝试 JPEG/缩放至 8MB 以内。"""
    stamp = time.strftime("%Y%m%d-%H%M%S")

    def encode_image(pb, fmt, keys, vals, ext, mime):
        try:
            ok, buf = pb.save_to_bufferv(fmt, keys, vals)
            if not ok or not buf:
                return None
            raw = bytes(buf)
            if len(raw) > _CLIPBOARD_MAX_IMAGE_BYTES:
                return None
            return {
                "name": "剪贴板图片-%s.%s" % (stamp, ext),
                "mime": mime,
                "size": len(raw),
                "dataUrl": "data:%s;base64,%s" % (mime, base64.b64encode(raw).decode("ascii")),
            }
        except Exception:
            return None

    pb = pixbuf
    for _attempt in range(5):
        entry = encode_image(pb, "png", [], [], "png", "image/png")
        if entry is not None:
            return entry, None
        entry = encode_image(pb, "jpeg", ["quality"], ["90"], "jpg", "image/jpeg")
        if entry is not None:
            return entry, None
        try:
            w, h = pb.get_width(), pb.get_height()
            if w <= 16 or h <= 16:
                break
            import gi

            gi.require_version("GdkPixbuf", "2.0")
            from gi.repository import GdkPixbuf

            nw = max(1, int(round(w * 0.75)))
            nh = max(1, int(round(h * 0.75)))
            pb = pb.scale_simple(nw, nh, GdkPixbuf.InterpType.BILINEAR)
            if pb is None:
                break
        except Exception:
            break
    return None, "剪贴板图片过大或无法编码（最大 8MB）"


def _clipboard_payload_from_clipboard(clipboard):
    """读取剪贴板：优先本地文件列表（文件管理器复制），其次图片数据（截图复制）。

    返回 (payload_dict_or_None, handled)。只有确认剪贴板包含文件或图片时才
    handled=True，普通文本粘贴仍交给 WebView 默认处理。
    """
    errors = []
    try:
        has_uris = bool(clipboard.wait_is_uris_available())
    except Exception:
        has_uris = False
    if has_uris:
        try:
            uris = list(clipboard.wait_for_uris() or [])
        except Exception:
            uris = []
        if uris:
            files = []
            total = 0
            local_uri_seen = False
            for uri in uris:
                path = _uri_to_local_path(uri)
                if not path:
                    continue
                local_uri_seen = True
                if len(files) >= _CLIPBOARD_MAX_ATTACHMENTS:
                    errors.append("一次最多添加 %d 个附件" % _CLIPBOARD_MAX_ATTACHMENTS)
                    break
                entry, err = _clipboard_file_entry(path)
                if err:
                    errors.append(err)
                    continue
                if total + entry["size"] > _CLIPBOARD_MAX_TOTAL_BYTES:
                    errors.append("附件总大小超过限制（最大 20MB）")
                    break
                total += entry["size"]
                files.append(entry)
            if local_uri_seen:
                if not files and not errors:
                    errors.append("剪贴板中的文件无法读取")
                return {"files": files, "errors": errors}, True
            # 只有 http(s) 等非本地 URI 时继续尝试图片剪贴板，否则交给网页默认粘贴

    try:
        has_image = bool(clipboard.wait_is_image_available())
    except Exception:
        has_image = False
    if has_image:
        try:
            pixbuf = clipboard.wait_for_image()
        except Exception:
            pixbuf = None
        if pixbuf is not None:
            entry, err = _encode_clipboard_image(pixbuf)
            if entry is not None:
                return {"files": [entry], "errors": []}, True
            if err:
                errors.append(err)
        else:
            errors.append("读取剪贴板图片失败")
        return {"files": [], "errors": errors}, True
    return None, False


def _eval_webview_js(webview, script):
    def on_done(w, res, *_cbargs):
        try:
            if hasattr(w, "evaluate_javascript_finish"):
                w.evaluate_javascript_finish(res)
            elif hasattr(w, "run_javascript_finish"):
                w.run_javascript_finish(res)
        except Exception:
            pass

    try:
        if hasattr(webview, "evaluate_javascript"):
            webview.evaluate_javascript(script, -1, None, None, None, on_done)
        else:
            webview.run_javascript(script, None, on_done, None)
        return True
    except Exception:
        return False


def _send_clipboard_payload(webview, payload):
    script = "window.__usbAgentAddClipboardFiles && window.__usbAgentAddClipboardFiles(%s);" % (
        json.dumps(payload, ensure_ascii=True)
    )
    return _eval_webview_js(webview, script)


def attach_font_sync(webview, WebKit2, Gtk, Gdk=None, window=None):
    """把系统字体/字号与界面缩放注入 WebView，并在系统设置变化时实时刷新。"""
    applied = {"zoom": None, "ui_scale": None, "device_scale": None, "root_px": None}

    def current_metrics():
        family, root_px = system_font_info()
        dscale = device_scale_for_webview(webview, Gdk)
        uscale = system_ui_scale(dscale, Gdk)
        zoom = compute_page_zoom(uscale, dscale)
        return family, root_px, uscale, dscale, zoom

    def apply_zoom(zoom):
        try:
            webview.set_zoom_level(zoom)
        except Exception:
            pass

    try:
        family, root_px, uscale, dscale, zoom = current_metrics()
        apply_zoom(zoom)
        applied.update({"zoom": zoom, "ui_scale": uscale, "device_scale": dscale, "root_px": root_px})
        log("界面缩放：系统 %.2fx，GTK %.2fx，页面缩放 %.3gx（根字号 %.1fpx）" % (
            uscale, dscale, zoom, root_px))
        font_script = font_css_script(family, root_px)
        ucm = webview.get_user_content_manager()
        ucm.add_script(
            WebKit2.UserScript.new(
                font_script,
                WebKit2.UserContentInjectedFrames.TOP_FRAME,
                WebKit2.UserScriptInjectionTime.START,
                None,
                None,
            )
        )
    except Exception as exc:
        log("注入系统字体/缩放设置失败：%s" % exc)

    def refresh_font_vars(*_args):
        try:
            prev_zoom = applied.get("zoom")
            family, root_px, uscale, dscale, zoom = current_metrics()
            apply_zoom(zoom)
            if (
                window is not None
                and prev_zoom
                and abs(float(prev_zoom) - float(zoom)) > 0.001
            ):
                try:
                    gdkwin = window.get_window()
                    state = gdkwin.get_state() if gdkwin is not None else 0
                    skip_resize = bool(
                        Gdk is not None
                        and state & (Gdk.WindowState.MAXIMIZED | Gdk.WindowState.FULLSCREEN)
                    )
                    if not skip_resize:
                        cw, ch = window.get_size()
                        if cw > 0 and ch > 0:
                            ratio = float(zoom) / float(prev_zoom)
                            nw = max(320, int(round(cw * ratio)))
                            nh = max(240, int(round(ch * ratio)))
                            window.resize(nw, nh)
                except Exception:
                    pass
            script = font_css_script(family, root_px)

            def on_done(w, res, *_cbargs):
                try:
                    if hasattr(w, "evaluate_javascript_finish"):
                        w.evaluate_javascript_finish(res)
                    elif hasattr(w, "run_javascript_finish"):
                        w.run_javascript_finish(res)
                except Exception:
                    pass

            if hasattr(webview, "evaluate_javascript"):
                webview.evaluate_javascript(script, -1, None, None, None, on_done)
            else:
                webview.run_javascript(script, None, on_done, None)
            changed = (
                applied.get("zoom") != zoom
                or applied.get("ui_scale") != uscale
                or applied.get("device_scale") != dscale
                or applied.get("root_px") != root_px
            )
            applied.update({"zoom": zoom, "ui_scale": uscale, "device_scale": dscale, "root_px": root_px})
            if changed:
                log("界面缩放已更新：系统 %.2fx，GTK %.2fx，页面缩放 %.3gx（根字号 %.1fpx）" % (
                    uscale, dscale, zoom, root_px))
        except Exception:
            pass

    try:
        gtk_settings = Gtk.Settings.get_default()
        if gtk_settings is not None:
            gtk_settings.connect("notify::gtk-font-name", refresh_font_vars)
            gtk_settings.connect("notify::gtk-xft-dpi", refresh_font_vars)
    except Exception:
        pass

    # 监听 UKUI/GNOME/MATE 的缩放与字体设置变化，实时刷新页面缩放
    gio_keepalive = []
    try:
        import gi

        gi.require_version("Gio", "2.0")
        from gi.repository import Gio

        src = Gio.SettingsSchemaSource.get_default()
        for schema, keys in (
            ("org.ukui.SettingsDaemon.plugins.xsettings", ("scaling-factor", "active")),
            ("org.ukui.style", ("system-font", "system-font-size")),
            ("org.gnome.desktop.interface", ("scaling-factor", "text-scaling-factor", "font-name")),
            ("org.mate.interface", ("window-scaling-factor", "font-name")),
        ):
            if src is None or src.lookup(schema, True) is None:
                continue
            try:
                settings = Gio.Settings.new(schema)
                for key in keys:
                    try:
                        settings.connect("changed::" + key, refresh_font_vars)
                    except Exception:
                        pass
                gio_keepalive.append(settings)
            except Exception:
                pass
    except Exception:
        pass

    try:
        if Gdk is not None:
            screen = Gdk.Screen.get_default()
            if screen is not None:
                screen.connect("monitors-changed", refresh_font_vars)
    except Exception:
        pass
    try:
        webview.connect("notify::scale-factor", refresh_font_vars)
    except Exception:
        pass
    return refresh_font_vars


def log(msg):
    sys.stderr.write("[desktop] " + msg + "\n")
    sys.stderr.flush()


def _desktop_exec_arg(path):
    """按 Desktop Entry 规范给 Exec= 的参数加引号并转义字段码。"""
    if re.match(r"^[A-Za-z0-9_./:+-]+$", path):
        arg = path
    else:
        arg = '"' + re.sub(r'(["`$\\])', r"\\\1", path) + '"'
    return arg.replace("%", "%%")


def _system_desktop_entry_exists():
    """检查系统级安装（deb）是否已有 usb-ai-agent.desktop。"""
    data_home = os.path.abspath(
        os.environ.get("XDG_DATA_HOME") or os.path.join(os.path.expanduser("~"), ".local", "share")
    )
    data_dirs = os.environ.get("XDG_DATA_DIRS") or "/usr/local/share:/usr/share"
    for base in data_dirs.split(os.pathsep):
        if not base:
            continue
        base = os.path.abspath(base)
        if base == data_home:
            continue
        if os.path.isfile(os.path.join(base, "applications", APP_ID + ".desktop")):
            return True
    return False


def refresh_icon_cache(icons_root, icon_path):
    """更新用户 hicolor 图标缓存，避免 GTK/桌面环境仍读取旧的缓存而找不到新图标。"""
    cache = os.path.join(icons_root, "icon-theme.cache")
    try:
        need = (not os.path.exists(cache)) or (os.path.getmtime(cache) < os.path.getmtime(icon_path))
    except Exception:
        need = True
    if not need:
        return
    try:
        proc = subprocess.run(
            ["gtk-update-icon-cache", "-f", "-t", icons_root],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            timeout=5,
        )
        if proc.returncode == 0:
            return
    except Exception:
        pass
    # 没有更新工具或执行失败时，删除旧缓存让 GTK 直接扫描图标目录
    try:
        if os.path.exists(cache):
            os.remove(cache)
    except Exception:
        pass


def ensure_desktop_integration():
    """确保任务栏能按 usb-ai-agent 识别窗口和图标。

    Wayland 以及 GNOME/UKUI 等桌面的任务栏不会读取 X11 的 _NET_WM_ICON，
    而是用 WM_CLASS / app_id 匹配 .desktop 文件并读取其中的 Icon=。
    deb 包已经安装了系统级 desktop 文件与图标；U 盘/源码运行时这里补一份
    用户级 desktop 文件并把图标安装到用户 hicolor 主题，避免匹配到 python3
    的 desktop 文件而显示 Python 图标。
    """
    try:
        icon_path = os.path.join(SCRIPT_DIR, "app", "icon.png")
        if not os.path.isfile(icon_path) or _system_desktop_entry_exists():
            return
        data_home = os.environ.get("XDG_DATA_HOME") or os.path.join(
            os.path.expanduser("~"), ".local", "share"
        )
        apps_dir = os.path.join(data_home, "applications")
        icons_root = os.path.join(data_home, "icons", "hicolor")
        icon_dir = os.path.join(icons_root, "256x256", "apps")
        os.makedirs(apps_dir, exist_ok=True)
        os.makedirs(icon_dir, exist_ok=True)

        installed_icon = os.path.join(icon_dir, APP_ID + ".png")
        try:
            with open(icon_path, "rb") as src:
                icon_data = src.read()
            same_icon = False
            try:
                with open(installed_icon, "rb") as old:
                    same_icon = old.read() == icon_data
            except Exception:
                pass
            if not same_icon:
                with open(installed_icon, "wb") as dst:
                    dst.write(icon_data)
            refresh_icon_cache(icons_root, installed_icon)
            icon_value = APP_ID
        except Exception:
            icon_value = icon_path

        launcher = os.path.join(SCRIPT_DIR, "launch.sh")
        if os.path.isfile(launcher) and os.access(launcher, os.X_OK):
            exec_value = _desktop_exec_arg(launcher)
        else:
            exec_value = _desktop_exec_arg(sys.executable) + " " + _desktop_exec_arg(
                os.path.abspath(__file__)
            )

        content = (
            "[Desktop Entry]\n"
            "Type=Application\n"
            "Version=1.0\n"
            "Name=" + APP_NAME + "\n"
            "Name[en_US]=USB AI Diagnostic Assistant\n"
            "Comment=Portable Linux AI troubleshooting assistant\n"
            "Comment[zh_CN]=U盘 Linux AI 现场排查助手\n"
            "Exec=" + exec_value + "\n"
            "Icon=" + icon_value + "\n"
            "Terminal=false\n"
            "Categories=System;Utility;Monitor;\n"
            "StartupNotify=true\n"
            "StartupWMClass=" + APP_ID + "\n"
        )
        target = os.path.join(apps_dir, APP_ID + ".desktop")
        try:
            with open(target, "r", encoding="utf-8") as f:
                if f.read() == content:
                    return
        except Exception:
            pass
        tmp = target + ".tmp.%d" % os.getpid()
        with open(tmp, "w", encoding="utf-8") as f:
            f.write(content)
        try:
            os.chmod(tmp, 0o644)
        except Exception:
            pass
        os.replace(tmp, target)
    except Exception:
        pass


def default_bin():
    import platform

    machine = platform.machine().lower()
    if machine in ("aarch64", "arm64"):
        arch = "arm64"
    elif machine in ("x86_64", "amd64"):
        arch = "amd64"
    elif machine in ("loongarch64", "loong64"):
        arch = "loong64"
    elif machine in ("mips64", "mips64el", "mips64le"):
        arch = "mips64el"
    elif machine in ("sw_64", "sw64", "sunway"):
        arch = "sw64"
    else:
        arch = machine
    return os.path.join(SCRIPT_DIR, "bin", "usb-ai-agent-linux-" + arch)


# 每个 WebKit2GTK 分支对应的 GI typelib 文件；4.0 与 4.1 的命名空间/依赖不同，
# 必须按本机实际运行库版本分别检查，不能只看系统里有没有任意一个 WebKit2 typelib。
TYPELIB_FILES = {
    "4.1": (
        "WebKit2-4.1.typelib",
        "WebKit2WebExtension-4.1.typelib",
        "JavaScriptCore-4.1.typelib",
        "Soup-3.0.typelib",
    ),
    "4.0": (
        "WebKit2-4.0.typelib",
        "WebKit2WebExtension-4.0.typelib",
        "JavaScriptCore-4.0.typelib",
        "Soup-2.4.typelib",
        "SoupGNOME-2.4.typelib",
    ),
}


def _missing_typelibs(dirs, names):
    """返回在给定目录集合中找不到的 typelib 文件列表。"""
    missing = []
    for name in names:
        found = False
        for d in dirs:
            if d and os.path.exists(os.path.join(d, name)):
                found = True
                break
        if not found:
            missing.append(name)
    return missing


def prepare_gi_typelibs():
    """按本机 WebKit2 运行库版本检查系统 typelib；对应版本缺失时启用随包 typelibs。"""
    system_dirs = [
        "/usr/lib/aarch64-linux-gnu/girepository-1.0",
        "/usr/lib/x86_64-linux-gnu/girepository-1.0",
        "/usr/lib/loongarch64-linux-gnu/girepository-1.0",
        "/usr/lib/loong64-linux-gnu/girepository-1.0",
        "/usr/lib/mips64el-linux-gnuabi64/girepository-1.0",
        "/usr/lib/mips64-linux-gnuabi64/girepository-1.0",
        "/usr/lib/sw64-linux-gnu/girepository-1.0",
        "/usr/lib/sw_64-linux-gnu/girepository-1.0",
        "/usr/lib64/girepository-1.0",
        "/usr/lib/girepository-1.0",
        "/usr/lib/arm-linux-gnueabihf/girepository-1.0",
        "/usr/lib/riscv64-linux-gnu/girepository-1.0",
    ]
    extra = os.environ.get("GI_TYPELIB_PATH", "")
    extra_dirs = [d for d in extra.split(os.pathsep) if d]
    if extra_dirs:
        system_dirs = extra_dirs + system_dirs
    # 自动发现 Debian multiarch 目录（loongarch64 / sw_64 / loong64 等）
    for pat in ("/usr/lib/*/girepository-1.0", "/usr/lib64/girepository-1.0"):
        for d in glob.glob(pat):
            if d not in system_dirs:
                system_dirs.append(d)

    bundled = os.path.join(SCRIPT_DIR, "app", "typelibs")
    need_bundled = []
    for ver in webkit_runtime_versions():
        names = TYPELIB_FILES.get(ver)
        if not names:
            continue
        missing = _missing_typelibs(system_dirs, names)
        if not missing:
            continue
        if not os.path.isdir(bundled):
            log("系统缺少 WebKit2 %s typelib：%s" % (ver, ", ".join(missing)))
            continue
        bundled_missing = _missing_typelibs([bundled], names)
        if bundled_missing:
            log("系统缺少 WebKit2 %s typelib（%s），随包目录也缺少：%s" % (
                ver, ", ".join(missing), ", ".join(bundled_missing)))
            continue
        need_bundled.append(ver)
    if need_bundled:
        if bundled not in extra_dirs:
            os.environ["GI_TYPELIB_PATH"] = bundled + ((os.pathsep + extra) if extra else "")
        log("系统缺少 WebKit2 %s typelib，使用随包 app/typelibs" % "/".join(need_bundled))


def webkit_runtime_versions():
    """按本机实际存在的 WebKitGTK 运行库排序：优先 4.1（libsoup3），兼容 4.0（libsoup2）。"""
    try:
        import ctypes.util

        found = []
        if ctypes.util.find_library("webkit2gtk-4.1"):
            found.append("4.1")
        if ctypes.util.find_library("webkit2gtk-4.0"):
            found.append("4.0")
        if found:
            return found
    except Exception:
        pass
    return ["4.1", "4.0"]


def import_gui():
    try:
        import gi

        gi.require_version("Gtk", "3.0")
        gi.require_version("Gdk", "3.0")
        last_exc = None
        for ver in webkit_runtime_versions():
            try:
                gi.require_version("WebKit2", ver)
                from gi.repository import Gdk, GLib, Gtk, WebKit2

                return gi, Gtk, Gdk, GLib, WebKit2
            except Exception as exc:
                last_exc = exc
        if last_exc is not None:
            raise last_exc
        raise RuntimeError("未找到可用的 WebKit2GTK 运行库")
    except Exception as exc:  # ValueError: namespace missing / ImportError: libs missing
        log("当前环境无法加载 GTK/WebKit2：%s" % exc)
        return None


def set_pdeathsig():
    """让本地服务在窗口进程意外退出时也收到 SIGTERM，避免残留进程。"""
    try:
        import ctypes

        libc = ctypes.CDLL("libc.so.6", use_errno=True)
        libc.prctl(1, signal.SIGTERM, 0, 0, 0)  # PR_SET_PDEATHSIG = 1
    except Exception:
        pass


class ServerProcess:
    def __init__(self, bin_path, home):
        self.proc = None
        self.url = None
        self.tail = []  # 保留最近几行服务输出用于报错
        self._start(bin_path, home)

    def _start(self, bin_path, home):
        if not os.path.exists(bin_path) or not os.access(bin_path, os.X_OK):
            raise RuntimeError("找不到可执行程序: %s" % bin_path)
        cmd = [bin_path, "-home", home, "-port", "0", "-no-open"]
        try:
            self.proc = subprocess.Popen(
                cmd,
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
                stdin=subprocess.DEVNULL,
                universal_newlines=True,
                bufsize=1,
                preexec_fn=set_pdeathsig,
            )
        except Exception as exc:
            raise RuntimeError("启动程序失败: %s" % exc)

        # 读取 stdout，找到 "界面地址: http://127.0.0.1:PORT" 这一行
        deadline = time.time() + 10.0
        import select

        fd = self.proc.stdout.fileno()
        buf = ""
        while time.time() < deadline:
            if self.proc.poll() is not None:
                break
            ready, _, _ = select.select([fd], [], [], 0.2)
            if not ready:
                continue
            chunk = os.read(fd, 4096)
            if not chunk:
                break
            buf += chunk.decode("utf-8", "replace")
            m = URL_RE.search(buf)
            if m:
                self.url = m.group(0)
                break
            while "\n" in buf:
                line, buf = buf.split("\n", 1)
                self._remember(line)
        if self.url is None:
            self.stop()
            detail = "\n".join(self.tail[-8:]) if self.tail else "（无输出）"
            raise RuntimeError("本地服务未能启动：\n" + detail)

        # 等待 /healthz 就绪
        health = self.url + "/healthz"
        while time.time() < deadline:
            if self.proc.poll() is not None:
                self.stop()
                raise RuntimeError("本地服务已退出，无法连接 %s" % health)
            try:
                with urllib.request.urlopen(health, timeout=0.5) as resp:
                    if resp.status == 200:
                        return
            except Exception:
                time.sleep(0.1)
        self.stop()
        raise RuntimeError("本地服务启动超时：%s" % health)

    def _remember(self, line):
        line = line.rstrip()
        if line:
            self.tail.append(line)
            if len(self.tail) > 20:
                self.tail = self.tail[-20:]

    def alive(self):
        return self.proc is not None and self.proc.poll() is None

    def stop(self):
        if self.proc is None:
            return
        if self.proc.poll() is None:
            try:
                self.proc.terminate()
            except Exception:
                pass
            try:
                self.proc.wait(timeout=3)
            except Exception:
                try:
                    self.proc.kill()
                except Exception:
                    pass
        self.proc = None


def parse_args(argv):
    opts = {
        "bin": default_bin(),
        "home": SCRIPT_DIR,
        "probe": False,
        "screenshot": "",
        "size": (800, 600),
    }
    i = 0
    while i < len(argv):
        a = argv[i]
        if a == "--bin" and i + 1 < len(argv):
            opts["bin"] = argv[i + 1]
            i += 2
        elif a == "--home" and i + 1 < len(argv):
            opts["home"] = argv[i + 1]
            i += 2
        elif a == "--probe":
            opts["probe"] = True
            i += 1
        elif a == "--screenshot" and i + 1 < len(argv):
            opts["screenshot"] = argv[i + 1]
            i += 2
        elif a == "--size" and i + 1 < len(argv):
            try:
                w, h = argv[i + 1].lower().split("x")
                opts["size"] = (int(w), int(h))
            except Exception:
                pass
            i += 2
        elif a in ("-h", "--help"):
            print("用法: desktop_app.py [--bin 程序路径] [--home 数据目录] [--probe] [--screenshot out.png]")
            sys.exit(0)
        else:
            i += 1
    return opts


def main():
    opts = parse_args(sys.argv[1:])

    # 无图形环境（SSH/纯终端）直接返回 3，让 launch.sh 回退到浏览器模式
    if not (os.environ.get("DISPLAY") or os.environ.get("WAYLAND_DISPLAY")):
        log("未检测到图形桌面（DISPLAY / WAYLAND_DISPLAY 均未设置）")
        return EXIT_NO_GUI
    if not os.environ.get("XDG_RUNTIME_DIR"):
        # 部分精简桌面环境需要，缺失时给个安全默认值（不影响正常桌面）
        pass
    backend_label = "Wayland 原生" if RENDER_WAYLAND else ("X11/XWayland" if os.environ.get("GDK_BACKEND") == "x11" else "系统默认")
    log("渲染模式：%s（%s，%s）" % (
        RENDER_MODE,
        backend_label,
        "硬件加速" if RENDER_GPU else "软件渲染",
    ))

    if not opts["probe"] and not opts["screenshot"]:
        ensure_desktop_integration()

    prepare_gi_typelibs()
    gui = import_gui()
    if gui is None:
        return EXIT_NO_GUI
    gi, Gtk, Gdk, GLib, WebKit2 = gui

    # 统一应用身份：X11 的 WM_CLASS / Wayland 的 app_id 都使用 usb-ai-agent，
    # 与 usb-ai-agent.desktop（及 StartupWMClass）对应，避免任务栏回退成 Python 图标。
    try:
        GLib.set_prgname(APP_ID)
        GLib.set_application_name(APP_NAME)
    except Exception:
        pass
    try:
        Gdk.set_program_class(APP_ID)
    except Exception:
        pass

    # 先确认显示连接可用（Wayland / X11）
    try:
        ok = Gtk.init_check(sys.argv)
        if isinstance(ok, tuple):
            ok = ok[0]
        if not ok:
            log("无法连接到桌面显示服务")
            return EXIT_NO_GUI
    except Exception as exc:
        log("初始化图形界面失败：%s" % exc)
        return EXIT_NO_GUI

    # 归一 GTK 字体 DPI（WebKitGTK 会按 gtk-xft-dpi 额外放大 CSS 字号），
    # 系统界面缩放统一通过页面缩放处理，避免文字与布局双重放大/错位。
    neutralize_font_dpi(Gdk)

    # 启动本地服务（随机空闲端口）
    try:
        server = ServerProcess(opts["bin"], opts["home"])
    except Exception as exc:
        log(str(exc))
        return EXIT_SERVER

    state = {"exit_code": 0, "cleaning": False}

    def cleanup():
        if state["cleaning"]:
            return
        state["cleaning"] = True
        server.stop()

    # ------------------------------------------------------------------ window
    theme = read_theme(opts["home"])
    bg_hex = "#f3f6fa" if theme == "light" else "#0b1015"

    # 按系统界面缩放补偿窗口逻辑尺寸：页面缩放变化时保持相同 CSS 布局宽度，
    # 同时窗口物理尺寸跟随系统缩放（兼容 125/150/175% 分数缩放）。
    try:
        display = Gdk.Display.get_default()
        mon = display.get_monitor(0) if display is not None and display.get_n_monitors() > 0 else None
        init_dscale = float(mon.get_scale_factor() or 1.0) if mon is not None else 1.0
    except Exception:
        init_dscale = 1.0
    init_ui_scale = system_ui_scale(init_dscale, Gdk)
    init_zoom = compute_page_zoom(init_ui_scale, init_dscale)
    base_w, base_h = opts["size"]
    win_w = max(360, int(round(base_w * init_zoom)))
    win_h = max(280, int(round(base_h * init_zoom)))
    win = Gtk.Window(title=APP_NAME)
    win.set_default_size(win_w, win_h)
    win.set_size_request(
        max(320, int(round(640 * init_zoom))),
        max(240, int(round(480 * init_zoom))),
    )
    win.set_position(Gtk.WindowPosition.CENTER)

    icon_path = os.path.join(SCRIPT_DIR, "app", "icon.png")
    # 同时设置图标名称（主题/窗口装饰按名称查找）与图标文件（X11 fallback）。
    # 注意顺序：set_icon_name 会清空已有 icon list，因此先设置名称再加载 PNG。
    try:
        Gtk.Window.set_default_icon_name(APP_ID)
    except Exception:
        pass
    try:
        win.set_icon_name(APP_ID)
    except Exception:
        pass
    if os.path.exists(icon_path):
        try:
            Gtk.Window.set_default_icon_from_file(icon_path)
        except Exception:
            pass
        try:
            win.set_icon_from_file(icon_path)
        except Exception:
            pass

    # 窗口底色与应用主题保持一致，避免加载/缩放时露出白底或黑底造成闪烁感
    try:
        provider = Gtk.CssProvider()
        css = "window { background-color: %s; }" % bg_hex
        try:
            provider.load_from_data(css.encode("utf-8"))
        except TypeError:
            provider.load_from_data(css)
        win.get_style_context().add_provider(provider, Gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)
        win._usb_agent_bg_provider = provider
    except Exception:
        pass

    webview = WebKit2.WebView()
    # 在页面渲染前注入系统字体/字号变量与界面缩放，避免启动时文字大小跳变
    refresh_font_vars = attach_font_sync(webview, WebKit2, Gtk, Gdk, window=win)
    if not RENDER_GPU:
        try:
            ucm = webview.get_user_content_manager()
            ucm.add_script(
                WebKit2.UserScript.new(
                    software_effect_script(),
                    WebKit2.UserContentInjectedFrames.TOP_FRAME,
                    WebKit2.UserScriptInjectionTime.START,
                    None,
                    None,
                )
            )
        except Exception:
            pass
    try:
        settings = webview.get_settings()
        for prop, val in (
            ("enable-developer-extras", True),
            ("enable-smooth-scrolling", bool(RENDER_GPU)),
            ("enable-page-cache", False),
        ):
            try:
                settings.set_property(prop, val)
            except Exception:
                pass
        if not RENDER_GPU:
            # 软件渲染：不使用硬件加速合成 / WebGL / 加速画布，彻底规避白块与闪烁
            # WebKit2GTK 2.28（4.0）没有 HardwareAccelerationPolicy，低版本逐项忽略
            try:
                settings.set_property("hardware-acceleration-policy", WebKit2.HardwareAccelerationPolicy.NEVER)
            except Exception:
                pass
            for prop in ("enable-webgl", "enable-accelerated-2d-canvas"):
                try:
                    settings.set_property(prop, False)
                except Exception:
                    pass
    except Exception:
        pass
    try:
        rgba = Gdk.RGBA()
        rgba.parse(bg_hex)
        webview.set_background_color(rgba)
    except Exception:
        pass

    base_url = server.url.rstrip("/")

    def open_external(uri):
        try:
            Gtk.show_uri_on_window(win, uri, getattr(Gdk, "CURRENT_TIME", 0))
        except Exception:
            try:
                Gtk.show_uri(None, uri, getattr(Gdk, "CURRENT_TIME", 0))
            except Exception:
                pass

    def on_decide_policy(wv, decision, decision_type):
        try:
            if decision_type == WebKit2.PolicyDecisionType.NAVIGATION_ACTION:
                uri = decision.get_navigation_action().get_request().get_uri() or ""
                if uri and not (uri.startswith(base_url) or uri.startswith("about:") or uri.startswith("data:")):
                    decision.ignore()
                    open_external(uri)
                    return True
            if decision_type == WebKit2.PolicyDecisionType.NEW_WINDOW_ACTION:
                uri = decision.get_navigation_action().get_request().get_uri() or ""
                if uri:
                    decision.ignore()
                    if uri.startswith("http://") or uri.startswith("https://"):
                        open_external(uri)
                    return True
        except Exception:
            pass
        return False

    webview.connect("decide-policy", on_decide_policy)

    def on_create(wv, navigation_action):
        try:
            uri = navigation_action.get_request().get_uri() or ""
            if uri.startswith("http://") or uri.startswith("https://"):
                open_external(uri)
        except Exception:
            pass
        return None

    webview.connect("create", on_create)

    def on_load_changed(wv, event):
        try:
            if event == WebKit2.LoadEvent.FINISHED:
                refresh_font_vars()
                title = wv.get_title() or "U盘 AI 诊断助手"
                win.set_title(title)
                if opts["probe"]:
                    print("LOADED title=%s url=%s" % (title, server.url))
                    sys.stdout.flush()
                    GLib.idle_add(Gtk.main_quit)
                if opts["screenshot"]:
                    take_snapshot(wv, opts["screenshot"])
        except Exception as exc:
            log("load-changed 处理失败：%s" % exc)

    def take_snapshot(wv, out_path):
        def cb(widget, result, _data=None):
            try:
                pix = widget.get_snapshot_finish(result)
                if pix is not None:
                    pix.savev(out_path, "png", [], [])
                    print("SCREENSHOT %s" % out_path)
                else:
                    print("SCREENSHOT_FAILED empty")
            except Exception as exc:
                print("SCREENSHOT_FAILED %s" % exc)
            sys.stdout.flush()
            GLib.idle_add(Gtk.main_quit)

        try:
            region = WebKit2.SnapshotRegion.VISIBLE
            options = WebKit2.SnapshotOptions.NONE
            wv.get_snapshot(region, options, None, cb)
        except Exception as exc:
            log("截图失败：%s" % exc)
            GLib.idle_add(Gtk.main_quit)

    webview.connect("load-changed", on_load_changed)

    def handle_key(widget, event):
        try:
            key = event.keyval
            ctrl = bool(event.state & Gdk.ModifierType.CONTROL_MASK)
            shift = bool(event.state & Gdk.ModifierType.SHIFT_MASK)
            alt = bool(event.state & Gdk.ModifierType.MOD1_MASK)
            # 桌面窗口内 Ctrl+V：若剪贴板是截图图片或文件管理器复制的文件，
            # 由原生 GTK 读取并注入前端附件栏；普通文本仍走 WebView 默认粘贴。
            if ctrl and not alt and key in (Gdk.KEY_v, Gdk.KEY_V):
                now = time.time()
                if now - state.get("last_clipboard_paste", 0.0) < 0.25:
                    return True
                try:
                    clipboard = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)
                    payload, handled = _clipboard_payload_from_clipboard(clipboard)
                except Exception:
                    payload, handled = None, False
                if handled:
                    state["last_clipboard_paste"] = now
                    if payload:
                        _send_clipboard_payload(webview, payload)
                        if payload.get("files"):
                            log("已从剪贴板导入 %d 个附件" % len(payload.get("files") or []))
                    return True
            if key == Gdk.KEY_F5 or (ctrl and key == Gdk.KEY_r):
                webview.reload()
                return True
            if key == Gdk.KEY_F11:
                fs = win.get_window()
                if fs is not None and fs.get_state() & Gdk.WindowState.FULLSCREEN:
                    win.unfullscreen()
                else:
                    win.fullscreen()
                return True
            if key == Gdk.KEY_F12 or (ctrl and shift and key == Gdk.KEY_I):
                try:
                    inspector = webview.get_inspector()
                    inspector.show()
                except Exception:
                    pass
                return True
            if key == Gdk.KEY_Escape and win.get_window() is not None:
                if win.get_window().get_state() & Gdk.WindowState.FULLSCREEN:
                    win.unfullscreen()
                    return True
        except Exception:
            pass
        return False

    win.connect("key-press-event", handle_key)
    webview.connect("key-press-event", handle_key)

    def on_delete(widget, event):
        GLib.idle_add(Gtk.main_quit)
        return True

    win.connect("delete-event", on_delete)

    # 本地服务异常退出时关闭窗口，避免显示一个无法使用的空壳
    def watchdog():
        if not server.alive() and not opts["probe"] and not opts["screenshot"]:
            log("本地服务已退出，关闭窗口。")
            Gtk.main_quit()
            return False
        return True

    GLib.timeout_add(1500, watchdog)

    for sig in (signal.SIGINT, signal.SIGTERM):
        try:
            GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, sig, lambda *_: Gtk.main_quit() or False)
        except Exception:
            pass

    win.add(webview)
    win.show_all()
    webview.load_uri(server.url + "/")

    try:
        Gtk.main()
    finally:
        cleanup()

    if opts["probe"] or opts["screenshot"]:
        # 这两种情况下用 stdout 输出结果，退出码保持 0
        return 0
    return 0


if __name__ == "__main__":
    sys.exit(main())
