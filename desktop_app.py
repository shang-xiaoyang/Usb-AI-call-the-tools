#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""U盘 AI 诊断助手 —— 桌面应用窗口（GTK 3 + WebKit2 嵌入现有网页界面）。

由 launch.sh 默认调用：在独立应用窗口中打开对话界面，不依赖浏览器。
窗口本身只负责：
  1. 启动本地 Go 服务（随机空闲端口，仅监听 127.0.0.1）；
  2. 用 WebKit2.WebView 加载 http://127.0.0.1:<port>/ 并显示在桌面窗口里；
  3. 关闭窗口时自动停止本地服务。
接口配置、对话、工具确认、历史会话等全部沿用现有网页界面与 U 盘数据目录。

退出码约定（供 launch.sh 判断是否回退到浏览器模式）：
  0   正常退出
  3   当前环境缺少图形界面或 WebKit2 运行库（无法创建窗口）
  4   本地服务启动失败
"""

import glob
import json
import os
import re
import signal
import subprocess
import sys
import time
import urllib.request

EXIT_NO_GUI = 3
EXIT_SERVER = 4

SCRIPT_DIR = os.path.dirname(os.path.abspath(__file__))
URL_RE = re.compile(r"http://127\.0\.0\.1:\d+")


def configure_rendering_env():
    """在初始化 GTK / WebKit 之前设置软件渲染环境。

    部分国产 ARM 设备 + UKUI/Wayland 环境下，GTK3 + WebKitGTK 的 GL/DMABUF
    加速合成会出现界面闪烁、白块或花屏。默认：
      1) 优先使用 X11（XWayland）后端；需要 Wayland 原生后端可设 USB_AI_AGENT_WAYLAND_NATIVE=1
      2) 强制 WebKit 软件渲染（禁用 DMABUF 渲染器与加速合成），并让 GTK 不走 GL；
         需要硬件加速可设 USB_AI_AGENT_ENABLE_GPU=1
    """
    if not os.environ.get("USB_AI_AGENT_ENABLE_GPU"):
        os.environ.setdefault("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
        os.environ.setdefault("WEBKIT_DISABLE_COMPOSITING_MODE", "1")
        os.environ.setdefault("GDK_GL", "disable")
    if os.environ.get("DISPLAY") and not os.environ.get("USB_AI_AGENT_WAYLAND_NATIVE"):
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


def system_font_info():
    """读取系统 GTK 字体族与字号，换算成界面根字号（像素）。

    以系统默认 10pt / 96dpi 对应 16px 根字号为基准，按比例缩放整个界面：
      - 系统字体调大/调小，界面文字与间距按 rem 同步缩放；
      - 同时把系统字体族注入界面，优先使用系统字体。
    """
    family = ""
    pt = 10.0
    dpi = 96.0
    have_dpi = False
    try:
        import gi

        gi.require_version("Gtk", "3.0")
        gi.require_version("Gdk", "3.0")
        from gi.repository import Gdk, Gtk

        st = Gtk.Settings.get_default()
        if st is not None:
            raw = str(st.get_property("gtk-font-name") or "").strip()
            m = re.match(r"^(.*?)\s+(\d+(?:\.\d+)?)$", raw)
            if m:
                family = m.group(1).strip().strip('"')
                pt = float(m.group(2))
            elif raw:
                family = raw.strip('"')
            xft = st.get_property("gtk-xft-dpi")
            if xft and xft > 0:
                d = float(xft) / 1024.0
                if 48.0 <= d <= 384.0:
                    dpi = d
                    have_dpi = True
        if not have_dpi:
            screen = Gdk.Screen.get_default()
            if screen is not None:
                res = screen.get_resolution()
                if res and 48.0 <= float(res) <= 384.0:
                    dpi = float(res)
    except Exception:
        pass
    pt = max(6.0, min(pt, 32.0))
    root_px = 1.6 * pt * (dpi / 96.0)
    root_px = max(12.0, min(root_px, 36.0))
    return family, round(root_px, 2)


def font_css_script(family, root_px):
    """生成在页面文档开始时设置根字号/系统字体 CSS 变量的脚本。"""
    root_val = ("%.2f" % root_px).rstrip("0").rstrip(".") + "px"
    parts = ["r.style.setProperty('--sys-root-font-size','%s');" % root_val]
    if family:
        css_family = '"' + family.replace("\\", "\\\\").replace('"', '\\"') + '"'
        parts.append("r.style.setProperty('--sys-font-family',%s);" % json.dumps(css_family, ensure_ascii=False))
    return "(function(){try{var r=document.documentElement;" + "".join(parts) + "}catch(e){}})();"


def attach_font_sync(webview, WebKit2, Gtk):
    """把系统字体/字号注入 WebView，并在系统字体设置变化时实时刷新。"""
    refresh = lambda *_args: None
    try:
        font_script = font_css_script(*system_font_info())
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
        log("注入系统字体设置失败：%s" % exc)

    def refresh_font_vars(*_args):
        try:
            script = font_css_script(*system_font_info())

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
        except Exception:
            pass

    try:
        gtk_settings = Gtk.Settings.get_default()
        if gtk_settings is not None:
            gtk_settings.connect("notify::gtk-font-name", refresh_font_vars)
            gtk_settings.connect("notify::gtk-xft-dpi", refresh_font_vars)
    except Exception:
        pass
    return refresh_font_vars


def log(msg):
    sys.stderr.write("[desktop] " + msg + "\n")
    sys.stderr.flush()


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


def prepare_gi_typelibs():
    """系统有 WebKit2 typelib 时优先用系统自带；没有则使用随包携带的 typelibs。"""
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
    if extra:
        system_dirs = extra.split(os.pathsep) + system_dirs
    # 自动发现 Debian multiarch 目录（loongarch64 / sw_64 / loong64 等）
    for pat in ("/usr/lib/*/girepository-1.0", "/usr/lib64/girepository-1.0"):
        for d in glob.glob(pat):
            if d not in system_dirs:
                system_dirs.append(d)
    for d in system_dirs:
        if d and (
            os.path.exists(os.path.join(d, "WebKit2-4.1.typelib"))
            or os.path.exists(os.path.join(d, "WebKit2-4.0.typelib"))
        ):
            return
    bundled = os.path.join(SCRIPT_DIR, "app", "typelibs")
    if os.path.isdir(bundled):
        os.environ["GI_TYPELIB_PATH"] = bundled + ((os.pathsep + extra) if extra else "")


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

    prepare_gi_typelibs()
    gui = import_gui()
    if gui is None:
        return EXIT_NO_GUI
    gi, Gtk, Gdk, GLib, WebKit2 = gui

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

    win = Gtk.Window(title="U盘 AI 诊断助手")
    win.set_default_size(opts["size"][0], opts["size"][1])
    win.set_size_request(640, 480)
    win.set_position(Gtk.WindowPosition.CENTER)

    icon_path = os.path.join(SCRIPT_DIR, "app", "icon.png")
    if os.path.exists(icon_path):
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
    # 在页面渲染前注入系统字体/字号变量，避免启动时文字大小跳变
    refresh_font_vars = attach_font_sync(webview, WebKit2, Gtk)
    try:
        settings = webview.get_settings()
        for prop, val in (
            ("enable-developer-extras", True),
            ("enable-smooth-scrolling", True),
            ("enable-page-cache", False),
        ):
            try:
                settings.set_property(prop, val)
            except Exception:
                pass
        if not os.environ.get("USB_AI_AGENT_ENABLE_GPU"):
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
