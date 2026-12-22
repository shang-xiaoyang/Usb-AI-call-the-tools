package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

var version = "0.1.5"

func defaultHome() string {
	if env := os.Getenv("USB_AGENT_HOME"); env != "" {
		return env
	}
	exe, err := os.Executable()
	if err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		return filepath.Dir(exe)
	}
	wd, _ := os.Getwd()
	return wd
}

func openBrowser(url string) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return
	}
	for _, candidate := range []string{"xdg-open", "sensible-browser", "x-www-browser"} {
		if _, err := exec.LookPath(candidate); err != nil {
			continue
		}
		cmd := exec.Command(candidate, url)
		cmd.Stdout = nil
		cmd.Stderr = nil
		cmd.Stdin = nil
		if err := cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
			return
		}
	}
}

func main() {
	var (
		homeFlag = flag.String("home", "", "数据目录（默认：环境变量 USB_AGENT_HOME，否则为程序所在目录，即 U 盘根目录）")
		portFlag = flag.Int("port", 7788, "本地 Web 界面监听端口（127.0.0.1；0 表示随机空闲端口，桌面窗口模式使用）")
		noOpen   = flag.Bool("no-open", false, "不自动打开浏览器（仅网页模式）")
		cliMode  = flag.Bool("cli", false, "以终端 CLI 模式运行；在参数后附带一句话可单次执行，例如 -cli \"检查网络\"")
		showVer  = flag.Bool("version", false, "显示版本号并退出")
	)
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "U盘 AI 诊断助手 v%s\n\n", version)
		fmt.Fprintf(os.Stderr, "终端模式: %s -cli [一句话问题]\n", filepath.Base(os.Args[0]))
		fmt.Fprintf(os.Stderr, "网页模式: %s [-port 7788] [-no-open]\n\n选项:\n", filepath.Base(os.Args[0]))
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}
	home := *homeFlag
	if home == "" {
		home = defaultHome()
	}
	app, err := NewApp(home, version)
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动失败: %v\n", err)
		os.Exit(1)
	}
	if *cliMode {
		os.Exit(runCLI(app, flag.Args()))
	}

	var ln net.Listener
	basePort := *portFlag
	if basePort == 0 {
		// 桌面应用窗口模式：随机空闲端口，避免与已有服务冲突
		l, lerr := net.Listen("tcp", "127.0.0.1:0")
		if lerr != nil {
			fmt.Fprintf(os.Stderr, "无法监听本地随机端口: %v\n", lerr)
			os.Exit(1)
		}
		ln = l
	} else {
		if basePort < 0 || basePort > 65535 {
			basePort = 7788
		}
		for p := basePort; p <= basePort+20 && p <= 65535; p++ {
			l, lerr := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p))
			if lerr == nil {
				ln = l
				break
			}
		}
		if ln == nil {
			fmt.Fprintf(os.Stderr, "无法监听本地端口 %d~%d（可能被占用）\n", basePort, basePort+20)
			os.Exit(1)
		}
	}
	addr := ln.Addr().(*net.TCPAddr)
	url := fmt.Sprintf("http://127.0.0.1:%d", addr.Port)

	srv := &http.Server{
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	fmt.Printf("\n  U盘 AI 诊断助手 v%s\n", version)
	fmt.Printf("  ────────────────────────────────────────────\n")
	fmt.Printf("  界面地址: %s\n", url)
	fmt.Printf("  数据目录: %s\n", filepath.Join(app.home, "data"))
	fmt.Printf("  配置文件: %s\n", configPath(app.home))
	fmt.Printf("  当前模式: %s\n", modeLabel(app.getConfig().PermissionMode))
	fmt.Printf("  按 Ctrl+C 退出\n\n")

	if !*noOpen {
		openBrowser(url)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		fmt.Println("\n正在退出…")
		app.stopRun("")
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("服务运行失败: %v", err)
	}
}
