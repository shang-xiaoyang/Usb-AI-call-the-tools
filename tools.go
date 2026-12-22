package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
)

// RunEnv 是一次 Agent 运行的环境上下文。
type RunEnv struct {
	App            *App
	SessionID      string
	PermissionMode string
	Config         Config
	WorkDir        string
	// Confirm 非空时用于确认需要许可的操作（终端 CLI 模式使用）；为空时使用网页模式的弹窗确认。
	Confirm func(ctx context.Context, req ConfirmRequest) bool
}

// Tool 是 Agent 可调用的一个工具。Kind: read | write | report | shell
type Tool struct {
	Name        string
	Description string
	Parameters  map[string]interface{}
	Kind        string
	Run         func(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error)
}

// ---------------------------------------------------------------------------
// JSON Schema 小工具
// ---------------------------------------------------------------------------

func objSchema(props map[string]interface{}, required ...string) map[string]interface{} {
	s := map[string]interface{}{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strProp(desc string) map[string]interface{} {
	return map[string]interface{}{"type": "string", "description": desc}
}

func intProp(desc string) map[string]interface{} {
	return map[string]interface{}{"type": "integer", "description": desc}
}

func boolProp(desc string) map[string]interface{} {
	return map[string]interface{}{"type": "boolean", "description": desc}
}

func argString(args map[string]interface{}, key string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func argInt(args map[string]interface{}, key string, def int) int {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return int(i)
		}
	case string:
		if i, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return i
		}
	}
	return def
}

func argBool(args map[string]interface{}, key string, def bool) bool {
	v, ok := args[key]
	if !ok || v == nil {
		return def
	}
	switch b := v.(type) {
	case bool:
		return b
	case string:
		s := strings.ToLower(strings.TrimSpace(b))
		return s == "true" || s == "1" || s == "yes"
	case float64:
		return b != 0
	}
	return def
}

// ---------------------------------------------------------------------------
// 工具注册
// ---------------------------------------------------------------------------

func toolRegistry() []*Tool {
	return []*Tool{
		{
			Name:        "get_system_info",
			Description: "获取当前 Linux 系统的整体信息：发行版、内核、架构、主机名、当前用户、CPU、内存、系统负载、磁盘使用、时间。只读操作，排查问题时的第一步。",
			Parameters:  objSchema(map[string]interface{}{}),
			Kind:        "read",
			Run:         toolSystemInfo,
		},
		{
			Name:        "run_shell",
			Description: "在目标机器上用 bash 执行一条非交互式 shell 命令，返回退出码和合并后的输出（stdout+stderr，过长会截断）。不要执行 vim/top/less 等需要交互终端的程序；查看日志/进程/服务/网络优先用对应的专用只读工具。是否允许执行取决于当前权限模式，必要时用户会在界面弹窗确认。",
			Parameters: objSchema(map[string]interface{}{
				"command":     strProp("要执行的完整 bash 命令，必须是非交互式的（例如加 --no-pager、-n 参数）"),
				"cwd":         strProp("可选，命令的工作目录；默认使用程序当前目录"),
				"timeout_sec": intProp("可选，超时秒数（1-300），默认 60"),
			}, "command"),
			Kind: "shell",
			Run:  toolRunShell,
		},
		{
			Name:        "read_file",
			Description: "读取指定文本文件的内容（带行号），支持从指定行开始并限制行数。适合查看配置文件、应用日志片段。大文件请用 offset/limit 分段读取，或配合 run_shell 里的 grep/tail。",
			Parameters: objSchema(map[string]interface{}{
				"path":   strProp("文件路径（绝对路径，或相对于当前工作目录；支持 ~/）"),
				"offset": intProp("可选，起始行号（从 1 开始），默认 1"),
				"limit":  intProp("可选，最多读取的行数（1-1000），默认 300"),
			}, "path"),
			Kind: "read",
			Run:  toolReadFile,
		},
		{
			Name:        "write_file",
			Description: "创建或覆盖写入一个文本文件（会按需创建父目录）。修改系统配置前建议先用 run_shell 备份原文件。需要写权限，在只读模式下会被拒绝，在询问/自主模式下需要用户确认。",
			Parameters: objSchema(map[string]interface{}{
				"path":    strProp("要写入的文件路径"),
				"content": strProp("完整的文件内容"),
				"reason":  strProp("可选，本次写入的简短原因说明"),
			}, "path", "content"),
			Kind: "write",
			Run:  toolWriteFile,
		},
		{
			Name:        "list_dir",
			Description: "列出目录内容（类型、大小、名称）。只读操作。",
			Parameters: objSchema(map[string]interface{}{
				"path":        strProp("目录路径；默认当前工作目录"),
				"show_hidden": boolProp("可选，是否显示以 . 开头的隐藏项，默认 false"),
			}),
			Kind: "read",
			Run:  toolListDir,
		},
		{
			Name:        "search_files",
			Description: "在指定目录下递归搜索文本文件内容（正则表达式，逐行匹配），可按文件名通配符过滤。适合在配置目录或日志目录里查找关键字。只读操作，会自动跳过 .git/node_modules、二进制文件以及超大文件。",
			Parameters: objSchema(map[string]interface{}{
				"path":        strProp("要搜索的目录或文件路径"),
				"query":       strProp("要匹配的正则表达式（RE2 语法）"),
				"filename":    strProp("可选，文件名通配符，如 *.conf 或 nginx*"),
				"ignore_case": boolProp("可选，是否忽略大小写，默认 true"),
				"max_results": intProp("可选，最多返回的匹配条数（1-200），默认 50"),
			}, "path", "query"),
			Kind: "read",
			Run:  toolSearchFiles,
		},
		{
			Name:        "get_processes",
			Description: "查看当前占用资源最多的进程列表（PID、父 PID、用户、状态、CPU%、内存%、RSS、运行时长、命令）。只读操作。",
			Parameters: objSchema(map[string]interface{}{
				"sort_by": strProp("可选，排序依据：cpu 或 mem，默认 cpu"),
				"limit":   intProp("可选，返回条数（1-100），默认 25"),
				"filter":  strProp("可选，只显示命令行中包含该关键字的进程"),
			}),
			Kind: "read",
			Run:  toolGetProcesses,
		},
		{
			Name:        "get_network_info",
			Description: "查看网络配置与状态：网卡地址、路由表、DNS 配置、监听端口、代理环境变量。只读操作，适合排查断网、DNS、端口占用问题。",
			Parameters:  objSchema(map[string]interface{}{}),
			Kind:        "read",
			Run:         toolNetworkInfo,
		},
		{
			Name:        "get_services",
			Description: "查看 systemd 服务状态：失败的单元列表以及正在运行的服务列表。只读操作，适合排查服务起不来、开机自启异常。",
			Parameters: objSchema(map[string]interface{}{
				"filter": strProp("可选，只显示名称或描述中包含该关键字的服务"),
			}),
			Kind: "read",
			Run:  toolGetServices,
		},
		{
			Name:        "get_logs",
			Description: "读取系统日志：source=journal 读取 systemd journal（可指定 unit 与 since，例如 since='10 minutes ago'）；source=dmesg 读取内核环形缓冲区（适合排查硬件/驱动/磁盘错误）；source=file 读取指定日志文件的最后若干行。只读操作。",
			Parameters: objSchema(map[string]interface{}{
				"source": strProp("日志来源：journal（默认）、dmesg 或 file"),
				"lines":  intProp("可选，返回最后多少行（1-500），默认 80"),
				"unit":   strProp("可选，systemd 服务名，例如 NetworkManager 或 nginx（仅 journal 有效）"),
				"since":  strProp("可选，起始时间，例如 '10 minutes ago' 或 '2026-01-01 08:00:00'（仅 journal 有效）"),
				"path":   strProp("可选，日志文件路径（source=file 时必填）"),
			}),
			Kind: "read",
			Run:  toolGetLogs,
		},
		{
			Name:        "write_report",
			Description: "把一份 Markdown 诊断报告保存到 U 盘的 data/reports/ 目录。当用户明确要求生成报告，或完成一次较完整的排查时调用。内容应包含：问题现象、排查过程与关键证据、根因分析、处理措施、后续建议。",
			Parameters: objSchema(map[string]interface{}{
				"title":   strProp("报告标题，例如：网络无法连接排查报告"),
				"content": strProp("报告正文（Markdown 格式）"),
			}, "title", "content"),
			Kind: "report",
			Run:  toolWriteReport,
		},
	}
}

func toolSpecs(tools []*Tool) []ToolSpec {
	specs := make([]ToolSpec, 0, len(tools))
	for _, t := range tools {
		specs = append(specs, ToolSpec{Name: t.Name, Description: t.Description, Parameters: t.Parameters})
	}
	return specs
}

// ---------------------------------------------------------------------------
// 通用辅助
// ---------------------------------------------------------------------------

func expandPath(p, workDir string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return p
	}
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
		return p
	}
	if !filepath.IsAbs(p) {
		return filepath.Join(workDir, p)
	}
	return p
}

func friendlyFileErr(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, os.ErrNotExist) {
		return "文件或目录不存在"
	}
	if errors.Is(err, os.ErrPermission) {
		return "权限不足（可能需要 sudo 或更高的用户权限）"
	}
	return err.Error()
}

func validPrefix(s string, n int) string {
	if n >= len(s) {
		return s
	}
	cut := n
	for cut > 0 && cut < len(s) && s[cut]&0xc0 == 0x80 {
		cut--
	}
	return s[:cut]
}

func validSuffix(s string, n int) string {
	if n >= len(s) {
		return s
	}
	start := len(s) - n
	for start < len(s) && s[start]&0xc0 == 0x80 {
		start++
	}
	return s[start:]
}

func truncateMiddle(s string, max int) string {
	s = strings.ToValidUTF8(s, "")
	if len(s) <= max {
		return s
	}
	head := max * 3 / 5
	tail := max - head
	return validPrefix(s, head) + "\n... [中间内容已省略] ...\n" + validSuffix(s, tail)
}

func truncateForDisplay(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return truncateUTF8Bytes(s, max) + "…"
}

type cappedBuffer struct {
	limit int
	buf   bytes.Buffer
	total int
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.total += len(p)
	if c.buf.Len() < c.limit {
		remain := c.limit - c.buf.Len()
		if len(p) > remain {
			c.buf.Write(p[:remain])
		} else {
			c.buf.Write(p)
		}
	}
	return len(p), nil
}

func (c *cappedBuffer) Len() int { return c.buf.Len() }

func (c *cappedBuffer) StringTruncated(maxChars int) string {
	s := strings.ToValidUTF8(c.buf.String(), "")
	if c.total <= maxChars && len(s) <= maxChars {
		return s
	}
	if len(s) <= maxChars {
		return s
	}
	head := maxChars * 3 / 5
	tail := maxChars - head
	prefix := validPrefix(s, head)
	suffix := validSuffix(s, tail)
	omitted := c.total - len(prefix) - len(suffix)
	if omitted < 0 {
		omitted = 0
	}
	return prefix + fmt.Sprintf("\n... [输出过长，中间已省略约 %d 字节，共 %d 字节] ...\n", omitted, c.total) + suffix
}

// runSimple 执行固定的系统查询命令（不经过 shell），返回合并输出。
func runSimple(parent context.Context, timeout time.Duration, maxOut int, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), "PAGER=cat", "SYSTEMD_PAGER=cat", "GIT_PAGER=cat", "TERM=dumb")
	buf := &cappedBuffer{limit: maxOut*2 + 1024}
	cmd.Stdout = buf
	cmd.Stderr = buf
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return buf.StringTruncated(maxOut), fmt.Errorf("命令执行超时")
	}
	return buf.StringTruncated(maxOut), err
}

func runShell(parent context.Context, command, cwd string, timeout time.Duration, maxOut int) (string, error) {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	shell := "/bin/bash"
	if _, err := os.Stat(shell); err != nil {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.Command(shell, "-c", command)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = append(os.Environ(),
		"PAGER=cat", "SYSTEMD_PAGER=cat", "GIT_PAGER=cat", "TERM=dumb", "DEBIAN_FRONTEND=noninteractive",
	)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	buf := &cappedBuffer{limit: maxOut*2 + 1024}
	cmd.Stdout = buf
	cmd.Stderr = buf
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动命令失败: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	var waitErr error
	timedOut := false
	select {
	case waitErr = <-done:
	case <-ctx.Done():
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		waitErr = <-done
		if parent.Err() != nil {
			return "", parent.Err()
		}
		timedOut = true
	}

	exitCode := 0
	if waitErr != nil {
		var ee *exec.ExitError
		if errors.As(waitErr, &ee) {
			exitCode = ee.ExitCode()
		} else {
			exitCode = -1
		}
	}
	out := buf.StringTruncated(maxOut)
	if strings.TrimSpace(out) == "" {
		out = "(无输出)"
	}
	header := fmt.Sprintf("退出码: %d", exitCode)
	if timedOut {
		header += fmt.Sprintf("（命令超时 %s，已强制终止）", timeout)
	}
	return header + "\n" + out, nil
}

// ---------------------------------------------------------------------------
// get_system_info
// ---------------------------------------------------------------------------

func readOSRelease() string {
	data, err := ioutil.ReadFile("/etc/os-release")
	if err != nil {
		return "未知系统"
	}
	vals := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "="); i > 0 {
			vals[line[:i]] = strings.Trim(line[i+1:], `"'`)
		}
	}
	if p := vals["PRETTY_NAME"]; p != "" {
		return p
	}
	name := strings.TrimSpace(vals["NAME"] + " " + vals["VERSION"])
	if name == "" {
		return "未知系统"
	}
	return name
}

func readFirstLine(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	if sc.Scan() {
		return strings.TrimSpace(sc.Text())
	}
	return ""
}

func formatDuration(seconds float64) string {
	d := time.Duration(seconds) * time.Second
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	mins := int(d.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%d 天 %d 小时 %d 分钟", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%d 小时 %d 分钟", hours, mins)
	}
	return fmt.Sprintf("%d 分钟", mins)
}

func toolSystemInfo(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	var sb strings.Builder
	hostname, _ := os.Hostname()
	fmt.Fprintf(&sb, "主机名: %s\n", hostname)
	if u, err := user.Current(); err == nil {
		fmt.Fprintf(&sb, "当前用户: %s (uid=%s, gid=%s)\n", u.Username, u.Uid, u.Gid)
	}
	if os.Geteuid() == 0 {
		sb.WriteString("运行权限: root\n")
	} else {
		sb.WriteString("运行权限: 普通用户（部分日志和操作可能受权限限制）\n")
	}
	kernel := readFirstLine("/proc/sys/kernel/osrelease")
	if kernel == "" {
		if out, err := runSimple(ctx, 2*time.Second, 1024, "uname", "-sr"); err == nil {
			kernel = strings.TrimSpace(out)
		}
	}
	fmt.Fprintf(&sb, "系统发行版: %s\n", readOSRelease())
	fmt.Fprintf(&sb, "内核版本: %s\n", kernel)
	fmt.Fprintf(&sb, "CPU 架构: %s\n", runtime.GOARCH)
	fmt.Fprintf(&sb, "当前时间: %s\n", time.Now().Format("2006-01-02 15:04:05 MST"))

	if data, err := ioutil.ReadFile("/proc/uptime"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 0 {
			if up, err := strconv.ParseFloat(fields[0], 64); err == nil {
				fmt.Fprintf(&sb, "已运行: %s\n", formatDuration(up))
			}
		}
	}
	if data, err := ioutil.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			fmt.Fprintf(&sb, "系统负载(1/5/15分钟): %s %s %s\n", fields[0], fields[1], fields[2])
		}
	}

	// CPU 型号
	cpuModel := ""
	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "model name") || strings.HasPrefix(line, "Hardware") || strings.HasPrefix(line, "Model") {
				if i := strings.Index(line, ":"); i >= 0 {
					cpuModel = strings.TrimSpace(line[i+1:])
					break
				}
			}
		}
		f.Close()
	}
	if cpuModel == "" {
		cpuModel = "未知"
	}
	fmt.Fprintf(&sb, "CPU: %s（逻辑核心数 %d）\n", cpuModel, runtime.NumCPU())

	// 内存
	if data, err := ioutil.ReadFile("/proc/meminfo"); err == nil {
		mem := map[string]int64{}
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if v, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
					mem[strings.TrimSuffix(fields[0], ":")] = v // kB
				}
			}
		}
		total := mem["MemTotal"]
		avail := mem["MemAvailable"]
		if total > 0 {
			fmt.Fprintf(&sb, "内存: 总计 %.2f GiB，可用 %.2f GiB（使用率 %.1f%%）\n",
				float64(total)/1024/1024, float64(avail)/1024/1024,
				float64(total-avail)/float64(total)*100)
		}
		swapTotal := mem["SwapTotal"]
		if swapTotal > 0 {
			fmt.Fprintf(&sb, "Swap: 总计 %.2f GiB，空闲 %.2f GiB\n",
				float64(swapTotal)/1024/1024, float64(mem["SwapFree"])/1024/1024)
		}
	}

	sb.WriteString("\n## 磁盘使用情况\n")
	dfOut, dfErr := runSimple(ctx, 5*time.Second, 6000, "df", "-hT", "-x", "tmpfs", "-x", "devtmpfs", "-x", "squashfs", "-x", "overlay")
	if dfErr != nil {
		dfOut, dfErr = runSimple(ctx, 5*time.Second, 6000, "df", "-h")
	}
	if strings.TrimSpace(dfOut) != "" {
		sb.WriteString(strings.TrimRight(dfOut, "\n") + "\n")
	} else {
		fmt.Fprintf(&sb, "无法获取磁盘信息: %v\n", dfErr)
	}
	return sb.String(), nil
}

// ---------------------------------------------------------------------------
// run_shell
// ---------------------------------------------------------------------------

func toolRunShell(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	command := strings.TrimSpace(argString(args, "command"))
	if command == "" {
		return "", errors.New("缺少 command 参数")
	}
	timeoutSec := argInt(args, "timeout_sec", env.Config.ShellTimeoutSec)
	if timeoutSec <= 0 {
		timeoutSec = env.Config.ShellTimeoutSec
	}
	if timeoutSec <= 0 {
		timeoutSec = 60
	}
	if timeoutSec > 300 {
		timeoutSec = 300
	}
	cwd := ""
	if rawCwd := strings.TrimSpace(argString(args, "cwd")); rawCwd != "" {
		cwd = expandPath(rawCwd, env.WorkDir)
		st, err := os.Stat(cwd)
		if err != nil {
			return "", fmt.Errorf("工作目录不可用: %s（%s）", cwd, friendlyFileErr(err))
		}
		if !st.IsDir() {
			return "", fmt.Errorf("工作目录不是目录: %s", cwd)
		}
	}
	maxOut := env.Config.MaxOutputChars
	if maxOut <= 0 {
		maxOut = 16000
	}
	return runShell(ctx, command, cwd, time.Duration(timeoutSec)*time.Second, maxOut)
}

// ---------------------------------------------------------------------------
// read_file / write_file / list_dir
// ---------------------------------------------------------------------------

func toolReadFile(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	rawPath := strings.TrimSpace(argString(args, "path"))
	if rawPath == "" {
		return "", errors.New("缺少 path 参数")
	}
	path := expandPath(rawPath, env.WorkDir)
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("无法读取 %s：%s", path, friendlyFileErr(err))
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("无法读取文件信息: %w", err)
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s 是目录，请使用 list_dir", path)
	}
	if st.Mode()&os.ModeType != 0 && !st.Mode().IsRegular() {
		return fmt.Sprintf("文件: %s\n类型: 特殊文件（%s），大小 %d 字节，不按文本读取。", path, fileModeType(st.Mode()), st.Size()), nil
	}
	if st.Size() > 20*1024*1024 {
		return "", fmt.Errorf("文件过大（%.1f MB），请使用 run_shell 配合 head/tail/grep 分段查看", float64(st.Size())/1024/1024)
	}
	offset := argInt(args, "offset", 1)
	if offset < 1 {
		offset = 1
	}
	limit := argInt(args, "limit", 300)
	if limit < 1 {
		limit = 1
	}
	if limit > 1000 {
		limit = 1000
	}
	maxOut := env.Config.MaxOutputChars
	if maxOut <= 0 {
		maxOut = 16000
	}
	br := bufio.NewReaderSize(f, 64*1024)
	peek, _ := br.Peek(1024)
	if bytes.IndexByte(peek, 0) >= 0 {
		return fmt.Sprintf("文件: %s\n大小: %d 字节\n这是二进制文件，不显示文本内容。", path, st.Size()), nil
	}
	sc := bufio.NewScanner(br)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	lineNo := 0
	shown := 0
	var sb strings.Builder
	truncated := false
	scanErr := ""
	for sc.Scan() {
		lineNo++
		if lineNo < offset {
			continue
		}
		if shown >= limit {
			truncated = true
			break
		}
		line := sc.Text()
		if len(line) > 4000 {
			line = truncateUTF8Bytes(line, 4000) + "…"
		}
		fmt.Fprintf(&sb, "%5d\t%s\n", lineNo, line)
		shown++
		if sb.Len() >= maxOut {
			truncated = true
			break
		}
	}
	if err := sc.Err(); err != nil {
		scanErr = err.Error()
	}
	if shown == 0 {
		if scanErr != "" {
			return "", fmt.Errorf("读取文件失败: %s", scanErr)
		}
		return fmt.Sprintf("文件: %s\n（第 %d 行之后没有内容）", path, offset), nil
	}
	header := fmt.Sprintf("文件: %s（从第 %d 行开始，显示 %d 行）\n", path, offset, shown)
	out := header + sb.String()
	if truncated {
		out += fmt.Sprintf("...（内容已截断，可调整 offset=%d 继续读取）\n", offset+shown)
	}
	return out, nil
}

func toolWriteFile(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	rawPath := strings.TrimSpace(argString(args, "path"))
	if rawPath == "" {
		return "", errors.New("缺少 path 参数")
	}
	content, ok := args["content"]
	if !ok {
		return "", errors.New("缺少 content 参数")
	}
	contentStr, _ := content.(string)
	path := expandPath(rawPath, env.WorkDir)
	if st, err := os.Stat(path); err == nil && st.IsDir() {
		return "", fmt.Errorf("%s 是目录，不能作为文件写入", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("创建父目录失败: %s", friendlyFileErr(err))
	}
	perm := os.FileMode(0o644)
	if st, err := os.Stat(path); err == nil {
		perm = st.Mode().Perm()
	}
	if err := ioutil.WriteFile(path, []byte(contentStr), perm); err != nil {
		return "", fmt.Errorf("写入失败: %s", friendlyFileErr(err))
	}
	return fmt.Sprintf("已写入文件: %s（%d 字节）", path, len(contentStr)), nil
}

func toolListDir(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	rawPath := strings.TrimSpace(argString(args, "path"))
	path := env.WorkDir
	if rawPath != "" {
		path = expandPath(rawPath, env.WorkDir)
	}
	entries, err := ioutil.ReadDir(path)
	if err != nil {
		return "", fmt.Errorf("无法列出目录 %s：%s", path, friendlyFileErr(err))
	}
	showHidden := argBool(args, "show_hidden", false)
	limit := 300
	var lines []string
	total := 0
	for _, e := range entries {
		name := e.Name()
		if !showHidden && strings.HasPrefix(name, ".") {
			continue
		}
		total++
		if len(lines) >= limit {
			continue
		}
		kind := "-"
		size := int64(0)
		if e.IsDir() {
			kind = "d"
		} else {
			size = e.Size()
			if e.Mode()&os.ModeSymlink != 0 {
				kind = "l"
			}
		}
		suffix := ""
		if e.IsDir() {
			suffix = "/"
		}
		display := name
		if e.Mode()&os.ModeSymlink != 0 {
			if target, err := os.Readlink(filepath.Join(path, name)); err == nil {
				display = name + " -> " + target
			}
		}
		lines = append(lines, fmt.Sprintf("%s %10d  %s%s", kind, size, display, suffix))
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "目录: %s（共 %d 项）\n", path, total)
	if len(lines) == 0 {
		sb.WriteString("（空目录或没有可见项）\n")
		return sb.String(), nil
	}
	sb.WriteString(strings.Join(lines, "\n"))
	if total > len(lines) {
		fmt.Fprintf(&sb, "\n...（还有 %d 项未显示）", total-len(lines))
	}
	sb.WriteString("\n")
	return sb.String(), nil
}

// ---------------------------------------------------------------------------
// search_files
// ---------------------------------------------------------------------------

var errStopWalk = errors.New("stop walk")

func toolSearchFiles(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	rawPath := strings.TrimSpace(argString(args, "path"))
	query := argString(args, "query")
	if rawPath == "" {
		return "", errors.New("缺少 path 参数")
	}
	if strings.TrimSpace(query) == "" {
		return "", errors.New("缺少 query 参数")
	}
	root := expandPath(rawPath, env.WorkDir)
	st, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("路径不可用 %s：%s", root, friendlyFileErr(err))
	}
	pattern := query
	if argBool(args, "ignore_case", true) {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", fmt.Errorf("query 不是合法的正则表达式: %v（RE2 语法）", err)
	}
	nameGlob := strings.TrimSpace(argString(args, "filename"))
	maxResults := argInt(args, "max_results", 50)
	if maxResults < 1 {
		maxResults = 1
	}
	if maxResults > 200 {
		maxResults = 200
	}
	maxOut := env.Config.MaxOutputChars
	if maxOut <= 0 {
		maxOut = 16000
	}

	skipExactDirs := map[string]bool{"/proc": true, "/sys": true, "/dev": true, "/run": true}
	skipBaseDirs := map[string]bool{".git": true, "node_modules": true, ".cache": true}

	var results []string
	hitLimit := false
	searchFile := func(path string, info os.FileInfo) {
		if info == nil || info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return
		}
		if !info.Mode().IsRegular() {
			return
		}
		if info.Size() > 2*1024*1024 {
			return
		}
		if nameGlob != "" {
			if ok, _ := filepath.Match(nameGlob, filepath.Base(path)); !ok {
				return
			}
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		// 二进制文件跳过
		head := make([]byte, 512)
		n, _ := f.Read(head)
		if bytes.IndexByte(head[:n], 0) >= 0 {
			return
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64*1024), 256*1024)
		lineNo := 0
		for sc.Scan() {
			lineNo++
			line := sc.Text()
			if re.MatchString(line) {
				if len(results) >= maxResults {
					hitLimit = true
					return
				}
				trimmed := strings.TrimSpace(line)
				if len(trimmed) > 300 {
					trimmed = truncateUTF8Bytes(trimmed, 300) + "…"
				}
				results = append(results, fmt.Sprintf("%s:%d: %s", path, lineNo, trimmed))
				if len(results) >= maxResults {
					hitLimit = true
					return
				}
			}
		}
	}

	if !st.IsDir() {
		searchFile(root, st)
	} else {
		_ = filepath.Walk(root, func(path string, d os.FileInfo, werr error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if hitLimit {
				return errStopWalk
			}
			if werr != nil {
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				clean := filepath.Clean(path)
				if path != root {
					if skipExactDirs[clean] || skipBaseDirs[d.Name()] {
						return filepath.SkipDir
					}
				}
				return nil
			}
			searchFile(path, d)
			return nil
		})
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var sb strings.Builder
	if len(results) == 0 {
		fmt.Fprintf(&sb, "在 %s 中搜索 /%s/：未找到匹配内容。\n", root, query)
		return sb.String(), nil
	}
	fmt.Fprintf(&sb, "在 %s 中搜索 /%s/：找到 %d 条匹配", root, query, len(results))
	if hitLimit {
		fmt.Fprintf(&sb, "（已达到上限 %d，可能还有更多，请缩小搜索范围或增大 max_results）", maxResults)
	}
	sb.WriteString("\n")
	body := strings.Join(results, "\n")
	sb.WriteString(truncateMiddle(body, maxOut))
	sb.WriteString("\n")
	return sb.String(), nil
}

// ---------------------------------------------------------------------------
// get_processes
// ---------------------------------------------------------------------------

func toolGetProcesses(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	sortBy := strings.ToLower(strings.TrimSpace(argString(args, "sort_by")))
	if sortBy != "mem" {
		sortBy = "cpu"
	}
	limit := argInt(args, "limit", 25)
	if limit < 1 {
		limit = 1
	}
	if limit > 100 {
		limit = 100
	}
	filter := strings.ToLower(strings.TrimSpace(argString(args, "filter")))

	sortArg := "-pcpu"
	if sortBy == "mem" {
		sortArg = "-pmem"
	}
	out, err := runSimple(ctx, 8*time.Second, 60000, "ps", "-eo", "pid,ppid,user,stat,pcpu,pmem,rss,etime,args", "--sort="+sortArg)
	if err != nil || strings.TrimSpace(out) == "" {
		out, err = runSimple(ctx, 8*time.Second, 60000, "ps", "aux")
		if err != nil && strings.TrimSpace(out) == "" {
			return "", fmt.Errorf("无法获取进程列表: %v", err)
		}
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	var sb strings.Builder
	fmt.Fprintf(&sb, "进程列表（按 %s 排序", map[string]string{"cpu": "CPU", "mem": "内存"}[sortBy])
	if filter != "" {
		fmt.Fprintf(&sb, "，过滤关键字: %s", filter)
	}
	sb.WriteString("）\n")
	if len(lines) > 0 {
		sb.WriteString(lines[0] + "\n")
	}
	count := 0
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(line), filter) {
			continue
		}
		sb.WriteString(truncateUTF8Bytes(line, 500) + "\n")
		count++
		if count >= limit {
			break
		}
	}
	if count == 0 {
		sb.WriteString("（没有匹配的进程）\n")
	}
	if load, err := ioutil.ReadFile("/proc/loadavg"); err == nil {
		fields := strings.Fields(string(load))
		if len(fields) >= 3 {
			fmt.Fprintf(&sb, "\n系统负载(1/5/15分钟): %s %s %s\n", fields[0], fields[1], fields[2])
		}
	}
	return sb.String(), nil
}

// ---------------------------------------------------------------------------
// get_network_info
// ---------------------------------------------------------------------------

func toolNetworkInfo(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	var sb strings.Builder
	addSection := func(title, cmd string, cmdArgs ...string) {
		out, err := runSimple(ctx, 6*time.Second, 5000, cmd, cmdArgs...)
		sb.WriteString("\n## " + title + "\n")
		out = strings.TrimSpace(out)
		if out != "" {
			sb.WriteString(out + "\n")
			if err != nil {
				fmt.Fprintf(&sb, "（命令 %s 返回警告: %v）\n", cmd, err)
			}
		} else if err != nil {
			fmt.Fprintf(&sb, "（无法获取: %v）\n", err)
		} else {
			sb.WriteString("（无输出）\n")
		}
	}
	addSection("网卡与 IP 地址", "ip", "-br", "addr")
	addSection("路由表", "ip", "route")
	addSection("监听端口", "ss", "-tulnp")

	sb.WriteString("\n## DNS 配置（/etc/resolv.conf）\n")
	if data, err := ioutil.ReadFile("/etc/resolv.conf"); err == nil {
		var lines []string
		for _, line := range strings.Split(string(data), "\n") {
			t := strings.TrimSpace(line)
			if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, ";") {
				continue
			}
			lines = append(lines, t)
		}
		if len(lines) == 0 {
			sb.WriteString("（文件为空）\n")
		} else {
			sb.WriteString(strings.Join(lines, "\n") + "\n")
		}
	} else {
		fmt.Fprintf(&sb, "（无法读取: %s）\n", friendlyFileErr(err))
	}

	sb.WriteString("\n## 代理环境变量\n")
	proxyFound := false
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy"} {
		if v := os.Getenv(k); v != "" {
			fmt.Fprintf(&sb, "%s=%s\n", k, v)
			proxyFound = true
		}
	}
	if !proxyFound {
		sb.WriteString("（未设置代理环境变量）\n")
	}
	return strings.TrimLeft(sb.String(), "\n"), nil
}

// ---------------------------------------------------------------------------
// get_services
// ---------------------------------------------------------------------------

func toolGetServices(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	if _, err := exec.LookPath("systemctl"); err != nil {
		return "未找到 systemctl：当前系统可能不是 systemd 系统（如容器或 SysVinit）。可尝试用 list_dir 查看 /etc/init.d/ 或使用 run_shell 查看其他服务管理器。", nil
	}
	filter := strings.ToLower(strings.TrimSpace(argString(args, "filter")))
	var sb strings.Builder
	sb.WriteString("## 失败的 systemd 单元\n")
	failed, err := runSimple(ctx, 8*time.Second, 12000, "systemctl", "--failed", "--no-pager", "--plain", "--no-legend")
	failed = strings.TrimSpace(failed)
	if failed == "" {
		if err != nil && ctx.Err() != nil {
			return "", ctx.Err()
		}
		sb.WriteString("（没有失败的单元，或无权限读取）\n")
		if err != nil {
			fmt.Fprintf(&sb, "提示: %v\n", err)
		}
	} else {
		sb.WriteString(failed + "\n")
	}

	sb.WriteString("\n## 正在运行的服务（最多 60 条）\n")
	running, rerr := runSimple(ctx, 8*time.Second, 30000, "systemctl", "list-units", "--type=service", "--state=running", "--no-pager", "--plain", "--no-legend")
	if rerr != nil && strings.TrimSpace(running) == "" {
		fmt.Fprintf(&sb, "（无法获取: %v）\n", rerr)
		return sb.String(), nil
	}
	lines := strings.Split(strings.TrimRight(running, "\n"), "\n")
	count := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if filter != "" && !strings.Contains(strings.ToLower(line), filter) {
			continue
		}
		if count == 0 {
			// 默认无 --no-legend 时表头；这里最多显示前 60 行
		}
		sb.WriteString(line + "\n")
		count++
		if count >= 60 {
			sb.WriteString("...（已截断）\n")
			break
		}
	}
	if count == 0 {
		sb.WriteString("（没有匹配的运行中服务）\n")
	}
	return sb.String(), nil
}

// ---------------------------------------------------------------------------
// get_logs
// ---------------------------------------------------------------------------

func tailFile(path string, n int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("无法打开 %s：%s", path, friendlyFileErr(err))
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if st.IsDir() {
		return "", fmt.Errorf("%s 是目录", path)
	}
	const chunk = 128 * 1024
	const maxBytes = 4 * 1024 * 1024
	size := st.Size()
	readSize := int64(chunk)
	if readSize > size {
		readSize = size
	}
	offset := size - readSize
	var data []byte
	for {
		buf := make([]byte, readSize)
		nRead, rerr := f.ReadAt(buf, offset)
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return "", rerr
		}
		data = append(buf[:nRead], data...)
		if strings.Count(string(data), "\n") > n || offset == 0 || len(data) >= maxBytes {
			break
		}
		next := int64(chunk)
		if next > offset {
			next = offset
		}
		offset -= next
		readSize = next
	}
	s := strings.ToValidUTF8(string(data), "")
	if bytes.IndexByte(data, 0) >= 0 && len(data) > 0 {
		// 仅当头部有 NUL 时认为是二进制（日志里的 NUL 很少见）
		if bytes.IndexByte(data[:minInt(len(data), 512)], 0) >= 0 {
			return "（这是二进制文件，不适合按文本读取）", nil
		}
	}
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n"), nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func toolGetLogs(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	source := strings.ToLower(strings.TrimSpace(argString(args, "source")))
	if source == "" {
		source = "journal"
	}
	lines := argInt(args, "lines", 80)
	if lines < 1 {
		lines = 1
	}
	if lines > 500 {
		lines = 500
	}
	switch source {
	case "journal":
		cmdArgs := []string{"--no-pager", "-n", strconv.Itoa(lines)}
		if unit := strings.TrimSpace(argString(args, "unit")); unit != "" {
			cmdArgs = append(cmdArgs, "-u", unit)
		}
		if since := strings.TrimSpace(argString(args, "since")); since != "" {
			cmdArgs = append(cmdArgs, "--since", since)
		}
		out, err := runSimple(ctx, 12*time.Second, env.Config.MaxOutputChars, "journalctl", cmdArgs...)
		out = strings.TrimSpace(out)
		if out == "" && err != nil {
			return "", fmt.Errorf("journalctl 执行失败: %v（如果提示权限不足，可尝试切换到有权限的用户）", err)
		}
		header := fmt.Sprintf("journalctl 日志（最后 %d 行", lines)
		if u := argString(args, "unit"); strings.TrimSpace(u) != "" {
			header += "，单元=" + strings.TrimSpace(u)
		}
		if s := argString(args, "since"); strings.TrimSpace(s) != "" {
			header += "，since=" + strings.TrimSpace(s)
		}
		header += "）\n"
		if err != nil {
			header += fmt.Sprintf("（注意: %v）\n", err)
		}
		return header + out + "\n", nil
	case "dmesg":
		out, err := runSimple(ctx, 10*time.Second, 200000, "dmesg", "-T")
		if err != nil && strings.TrimSpace(out) == "" {
			out, err = runSimple(ctx, 10*time.Second, 200000, "dmesg")
		}
		if strings.TrimSpace(out) == "" && err != nil {
			return "", fmt.Errorf("dmesg 执行失败: %v（普通用户可能无权读取内核日志）", err)
		}
		ls := strings.Split(strings.TrimRight(out, "\n"), "\n")
		if len(ls) > lines {
			ls = ls[len(ls)-lines:]
		}
		return fmt.Sprintf("dmesg 内核日志（最后 %d 行）\n%s\n", lines, strings.Join(ls, "\n")), nil
	case "file":
		rawPath := strings.TrimSpace(argString(args, "path"))
		if rawPath == "" {
			return "", errors.New("source=file 时必须提供 path 参数")
		}
		path := expandPath(rawPath, env.WorkDir)
		out, err := tailFile(path, lines)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("文件 %s 的最后 %d 行\n%s\n", path, lines, out), nil
	default:
		return "", fmt.Errorf("不支持的 source: %s（可选 journal、dmesg、file）", source)
	}
}

// ---------------------------------------------------------------------------
// write_report
// ---------------------------------------------------------------------------

func sanitizeFilePart(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		out = "report"
	}
	rr := []rune(out)
	if len(rr) > 40 {
		out = string(rr[:40])
	}
	return out
}

func toolWriteReport(ctx context.Context, args map[string]interface{}, env *RunEnv) (string, error) {
	title := strings.TrimSpace(argString(args, "title"))
	content := argString(args, "content")
	if title == "" {
		title = "诊断报告"
	}
	if strings.TrimSpace(content) == "" {
		return "", errors.New("缺少 content 参数（报告正文不能为空）")
	}
	dir := env.App.reportsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建报告目录失败: %w", err)
	}
	now := time.Now()
	name := fmt.Sprintf("%s-%s.md", now.Format("20060102-150405"), sanitizeFilePart(title))
	path := filepath.Join(dir, name)
	hostname, _ := os.Hostname()
	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n", title)
	fmt.Fprintf(&sb, "- 生成时间：%s\n", now.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(&sb, "- 主机名：%s\n", hostname)
	fmt.Fprintf(&sb, "- 会话 ID：%s\n", env.SessionID)
	fmt.Fprintf(&sb, "- 系统：%s\n\n", readOSRelease())
	sb.WriteString("---\n\n")
	sb.WriteString(content)
	if !strings.HasSuffix(content, "\n") {
		sb.WriteString("\n")
	}
	if err := ioutil.WriteFile(path, []byte(sb.String()), 0o644); err != nil {
		return "", fmt.Errorf("保存报告失败: %s", friendlyFileErr(err))
	}
	return fmt.Sprintf("报告已保存到 U 盘: %s", path), nil
}
