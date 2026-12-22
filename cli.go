package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// cliUI 实现终端交互模式（不启动网页界面）。
type cliUI struct {
	app      *App
	reader   *bufio.Reader
	out      io.Writer
	color    bool
	session  *Session
	lastList []SessionSummary
}

func isTerminal(fd uintptr) bool {
	var t syscall.Termios
	_, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, syscall.TCGETS, uintptr(unsafe.Pointer(&t)), 0, 0, 0)
	return errno == 0
}

func (c *cliUI) paint(code, s string) string {
	if !c.color {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

func (c *cliUI) dim(s string) string { return c.paint("2", s) }

func (c *cliUI) readLine() (string, error) {
	line, err := c.reader.ReadString('\n')
	if err != nil {
		if errors.Is(err, io.EOF) && line != "" {
			return strings.TrimRight(line, "\r\n"), nil
		}
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func (c *cliUI) promptLine(prompt string) (string, error) {
	fmt.Fprint(c.out, prompt)
	return c.readLine()
}

// readSecret 在终端上关闭回显读取敏感输入（API Key）；非终端则按普通行读取。
func (c *cliUI) readSecret(prompt string) (string, error) {
	fd := os.Stdin.Fd()
	if !isTerminal(fd) {
		fmt.Fprint(c.out, prompt)
		return c.readLine()
	}
	var old syscall.Termios
	if _, _, errno := syscall.Syscall6(syscall.SYS_IOCTL, fd, syscall.TCGETS, uintptr(unsafe.Pointer(&old)), 0, 0, 0); errno != 0 {
		fmt.Fprint(c.out, prompt)
		return c.readLine()
	}
	nt := old
	nt.Lflag &^= syscall.ECHO
	_, _, _ = syscall.Syscall6(syscall.SYS_IOCTL, fd, syscall.TCSETS, uintptr(unsafe.Pointer(&nt)), 0, 0, 0)
	defer func() {
		_, _, _ = syscall.Syscall6(syscall.SYS_IOCTL, fd, syscall.TCSETS, uintptr(unsafe.Pointer(&old)), 0, 0, 0)
	}()
	fmt.Fprint(c.out, prompt)
	line, err := c.readLine()
	fmt.Fprintln(c.out)
	return line, err
}

func (c *cliUI) promptYN(prompt string, def bool) (bool, error) {
	for {
		line, err := c.promptLine(prompt)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "":
			return def, nil
		case "y", "yes", "是", "允许", "1":
			return true, nil
		case "n", "no", "否", "拒绝", "0":
			return false, nil
		}
		fmt.Fprintln(c.out, c.paint("33", "请输入 y 或 n。"))
	}
}

// ---------------------------------------------------------------------------
// 入口与主循环
// ---------------------------------------------------------------------------

func runCLI(app *App, args []string) int {
	c := &cliUI{
		app:    app,
		reader: bufio.NewReaderSize(os.Stdin, 1024*1024),
		out:    os.Stdout,
		color:  os.Getenv("NO_COLOR") == "" && isTerminal(os.Stdout.Fd()),
	}
	c.printBanner()

	if app.getConfig().needsSetup() {
		fmt.Fprintln(c.out)
		fmt.Fprintln(c.out, c.paint("33;1", "首次使用：先配置模型接口（只需一次，保存到 "+configPath(app.home)+"）。"))
		ok, err := c.settingsWizard(true)
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(c.out, "\n未完成配置（输入已结束）。可在终端重新运行 ./launch.sh，或用 ./launch.sh -web 在网页里配置。")
			} else {
				fmt.Fprintln(c.out, c.paint("31", "配置失败："+err.Error()))
			}
			return 1
		}
		if !ok {
			fmt.Fprintln(c.out, "已取消配置。")
			return 1
		}
	}
	c.printStatusBrief()

	// 带参数时单次执行一句话后退出，方便写进脚本
	if len(args) > 0 {
		prompt := strings.TrimSpace(strings.Join(args, " "))
		if prompt != "" {
			if c.runTurn(prompt) {
				return 0
			}
			return 1
		}
	}

	for {
		fmt.Fprint(c.out, c.paint("36;1", "\n你> "))
		line, err := c.readLine()
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(c.out, "\n再见。")
				return 0
			}
			fmt.Fprintln(c.out, c.paint("31", "读取输入失败："+err.Error()))
			return 1
		}
		text := strings.TrimSpace(line)
		if text == "" {
			continue
		}
		if strings.HasPrefix(text, "/") {
			if c.handleCommand(text) {
				fmt.Fprintln(c.out, "再见。")
				return 0
			}
			continue
		}
		if text == "exit" || text == "quit" {
			fmt.Fprintln(c.out, "再见。")
			return 0
		}
		c.runTurn(text)
	}
}

func (c *cliUI) printBanner() {
	fmt.Fprintln(c.out)
	fmt.Fprintln(c.out, c.paint("36;1", "  U盘 AI 诊断助手 v"+version+" · 终端模式"))
	fmt.Fprintln(c.out, c.dim("  ────────────────────────────────────────────────────"))
}

func (c *cliUI) printStatusBrief() {
	cfg := c.app.getConfig()
	fmt.Fprintf(c.out, "  模型: %s · %s（%s）\n", providerDisplayName(cfg.Provider), cfg.Model, apiFormatLabel(cfg.APIFmt))
	fmt.Fprintf(c.out, "  权限: %s — %s\n", modeLabel(cfg.PermissionMode), modeDescription(cfg.PermissionMode))
	fmt.Fprintf(c.out, "  数据: %s\n", filepath.Join(c.app.home, "data"))
	if list, err := c.app.listSessions(); err == nil && len(list) > 0 {
		fmt.Fprintf(c.out, "  历史会话 %d 个（/sessions 查看，/resume <编号或ID> 继续，/new 新对话）\n", len(list))
	}
	fmt.Fprintln(c.out, c.dim("  直接输入问题开始排查；/help 查看命令，/exit 退出。"))
}

func (c *cliUI) printHelp() {
	fmt.Fprintln(c.out, `
可用命令：
  /help                显示本帮助
  /mode [模式]         查看/切换权限模式：readonly(只读) | ask(询问) | auto(自主) | full(完全)
  /model [名称]        查看/切换模型名称
  /settings            重新配置服务商、API 格式、地址、Key、代理与默认权限模式
  /status              查看当前接口配置与会话状态
  /new                 开始新对话（旧会话仍保留在 U 盘）
  /sessions            列出历史会话
  /resume <编号|ID>    继续某个历史会话
  /clear               清屏
  /exit, /quit         退出

提示：
  - 直接输入问题按回车发送；需要确认的命令会在此终端里询问 y/N。
  - Ctrl+C 可直接终止程序（已完成的对话消息都已保存到 U 盘）。
  - 单次执行：./launch.sh "检查一下系统健康状况"
  - 网页界面：./launch.sh -web`)
}

func (c *cliUI) printFullStatus() {
	cfg := c.app.getConfig()
	fmt.Fprintln(c.out, "当前配置：")
	fmt.Fprintf(c.out, "  服务商: %s (%s)\n", providerDisplayName(cfg.Provider), cfg.Provider)
	fmt.Fprintf(c.out, "  API 格式: %s\n", apiFormatLabel(cfg.APIFmt))
	fmt.Fprintf(c.out, "  Base URL: %s\n", cfg.BaseURL)
	fmt.Fprintf(c.out, "  模型: %s\n", cfg.Model)
	fmt.Fprintf(c.out, "  上下文窗口: %d tokens · 最大输出: %d tokens · 思考过程: %s\n", cfg.ContextWindow, cfg.MaxTokens, reasoningModeLabel(cfg.ReasoningMode))
	fmt.Fprintf(c.out, "  API Key: %s\n", maskKey(cfg.APIKey))
	if cfg.Proxy != "" {
		fmt.Fprintf(c.out, "  代理: %s\n", cfg.Proxy)
	} else {
		fmt.Fprintln(c.out, "  代理: (未设置)")
	}
	fmt.Fprintf(c.out, "  权限模式: %s（%s）\n", modeLabel(cfg.PermissionMode), cfg.PermissionMode)
	fmt.Fprintf(c.out, "  跳过 TLS 校验: %v\n", cfg.SkipTLSVerify)
	if c.session != nil {
		fmt.Fprintf(c.out, "  当前会话: %s · %s（%d 条消息）\n", c.session.ID, c.session.Title, len(c.session.Messages))
	} else {
		fmt.Fprintln(c.out, "  当前会话: (新对话，发送第一条消息后创建)")
	}
	fmt.Fprintf(c.out, "  配置文件: %s\n", configPath(c.app.home))
	fmt.Fprintf(c.out, "  数据目录: %s\n", filepath.Join(c.app.home, "data"))
}

func (c *cliUI) handleCommand(line string) (quit bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(fields[0])
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), fields[0]))
	switch cmd {
	case "/help", "/h", "?":
		c.printHelp()
	case "/exit", "/quit", "/q":
		return true
	case "/mode":
		if rest == "" {
			cfg := c.app.getConfig()
			fmt.Fprintf(c.out, "当前权限模式：%s（%s）\n%s\n", modeLabel(cfg.PermissionMode), cfg.PermissionMode, modeDescription(cfg.PermissionMode))
			fmt.Fprintln(c.out, "可用：readonly / ask / auto / full（也可用中文：只读 / 询问 / 自主 / 完全）")
			return false
		}
		mode, ok := parseModeArg(rest)
		if !ok {
			fmt.Fprintln(c.out, c.paint("33", "无效的模式："+rest+"（可选 readonly / ask / auto / full）"))
			return false
		}
		if _, err := c.app.setMode(mode); err != nil {
			fmt.Fprintln(c.out, c.paint("31", "切换失败："+err.Error()))
			return false
		}
		fmt.Fprintf(c.out, "%s 权限模式已切换为：%s — %s\n", c.paint("32", "✓"), modeLabel(mode), modeDescription(mode))
	case "/model":
		if rest == "" {
			fmt.Fprintln(c.out, "当前模型："+c.app.getConfig().Model)
			return false
		}
		cfg := c.app.getConfig()
		if rest != cfg.Model {
			d := lookupModelDefaults(cfg.Provider, rest)
			cfg.Model = rest
			cfg.ContextWindow = d.ContextWindow
			cfg.MaxTokens = d.MaxOutputTokens
		}
		if _, err := c.app.setConfig(cfg); err != nil {
			fmt.Fprintln(c.out, c.paint("31", "切换失败："+err.Error()))
			return false
		}
		fmt.Fprintf(c.out, "%s 模型已切换为：%s（上下文 %d tokens · 最大输出 %d tokens）\n",
			c.paint("32", "✓"), rest, cfg.ContextWindow, cfg.MaxTokens)
	case "/status", "/config":
		c.printFullStatus()
	case "/settings":
		fmt.Fprintln(c.out)
		ok, err := c.settingsWizard(false)
		if err != nil {
			if errors.Is(err, io.EOF) {
				fmt.Fprintln(c.out, "\n已取消。")
			} else {
				fmt.Fprintln(c.out, c.paint("31", "配置失败："+err.Error()))
			}
			return false
		}
		if ok {
			c.printStatusBrief()
		}
	case "/new":
		c.session = nil
		fmt.Fprintln(c.out, "已开始新对话（发送第一条消息后会自动保存到 U 盘）。")
	case "/sessions":
		c.cmdSessions()
	case "/resume":
		c.cmdResume(rest)
	case "/clear":
		if c.color {
			fmt.Fprint(c.out, "\033[2J\033[H")
		} else {
			fmt.Fprintln(c.out, "（当前输出不是终端，无法清屏）")
		}
	default:
		fmt.Fprintf(c.out, "未知命令：%s（输入 /help 查看可用命令）\n", fields[0])
	}
	return false
}

func (c *cliUI) cmdSessions() {
	list, err := c.app.listSessions()
	if err != nil {
		fmt.Fprintln(c.out, c.paint("31", "读取历史会话失败："+err.Error()))
		return
	}
	if len(list) == 0 {
		fmt.Fprintln(c.out, "还没有历史会话。")
		return
	}
	c.lastList = list
	fmt.Fprintln(c.out, "历史会话：")
	for i, s := range list {
		mark := " "
		if c.session != nil && c.session.ID == s.ID {
			mark = "*"
		}
		fmt.Fprintf(c.out, "  %s %2d) %s  %s  %2d 条  %s\n", mark, i+1, s.ID,
			unixMillisToTime(s.UpdatedAt).Format("2006-01-02 15:04"), s.MessageCount, s.Title)
	}
	fmt.Fprintln(c.out, c.dim("  输入 /resume <编号或会话ID> 继续该会话。"))
}

func (c *cliUI) cmdResume(arg string) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		fmt.Fprintln(c.out, "用法：/resume <编号或会话ID>（先 /sessions 查看列表）")
		return
	}
	id := arg
	if n, err := strconv.Atoi(arg); err == nil {
		if len(c.lastList) == 0 {
			if list, lerr := c.app.listSessions(); lerr == nil {
				c.lastList = list
			}
		}
		if n >= 1 && n <= len(c.lastList) {
			id = c.lastList[n-1].ID
		}
	}
	s, err := c.app.loadSession(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(c.out, "会话不存在：%s（输入 /sessions 查看可用会话）\n", id)
		} else {
			fmt.Fprintln(c.out, c.paint("31", "加载失败："+err.Error()))
		}
		return
	}
	c.session = s
	fmt.Fprintf(c.out, "%s 已切换到会话 %s：%s（%d 条消息）\n", c.paint("32", "✓"), s.ID, s.Title, len(s.Messages))
}

// ---------------------------------------------------------------------------
// 首次配置 / 重新配置向导
// ---------------------------------------------------------------------------

func findPresetByID(presets []ProviderPreset, id string) *ProviderPreset {
	for i := range presets {
		if presets[i].ID == id {
			return &presets[i]
		}
	}
	return nil
}

func providerDisplayName(id string) string {
	if p := findPresetByID(providerPresets(), id); p != nil {
		return p.Name
	}
	if id == "" {
		return "自定义接口"
	}
	return id
}

func apiFormatLabel(f string) string {
	if f == FormatAnthropic {
		return "Anthropic /v1/messages"
	}
	return "OpenAI 兼容 /chat/completions"
}

func maskKey(k string) string {
	if strings.TrimSpace(k) == "" {
		return "(未设置)"
	}
	r := []rune(k)
	if len(r) <= 8 {
		return "****"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

func parseModeArg(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "readonly", "read-only", "ro", "只读", "只读诊断":
		return ModeReadonly, true
	case "ask", "询问", "询问模式":
		return ModeAsk, true
	case "auto", "自主", "自主模式":
		return ModeAuto, true
	case "full", "all", "完全", "完全访问":
		return ModeFull, true
	}
	return "", false
}

// settingsWizard 通过终端问答完成配置，保存到 config.json。
func (c *cliUI) settingsWizard(firstRun bool) (bool, error) {
	cur := c.app.getConfig()
	presets := providerPresets()

	fmt.Fprintln(c.out, c.paint("36;1", "── 模型接口配置 ──"))
	fmt.Fprintln(c.out, "选择服务商：")
	for i, p := range presets {
		mark := " "
		if (!firstRun && p.ID == cur.Provider) || (firstRun && p.ID == "deepseek") {
			mark = "*"
		}
		fmt.Fprintf(c.out, " %s %2d) %-30s %s\n", mark, i+1, p.Name, c.dim(p.APIFmt))
	}
	defProvider := "deepseek"
	if !firstRun && cur.Provider != "" {
		defProvider = cur.Provider
	}
	line, err := c.promptLine(fmt.Sprintf("服务商 [1-%d，回车=%s]: ", len(presets), defProvider))
	if err != nil {
		return false, err
	}
	providerID := defProvider
	if s := strings.TrimSpace(line); s != "" {
		if n, aerr := strconv.Atoi(s); aerr == nil && n >= 1 && n <= len(presets) {
			providerID = presets[n-1].ID
		} else if p := findPresetByID(presets, strings.ToLower(s)); p != nil {
			providerID = p.ID
		} else {
			return false, fmt.Errorf("无效的服务商选择：%s", s)
		}
	}
	preset := findPresetByID(presets, providerID)
	if preset == nil {
		preset = findPresetByID(presets, "custom")
	}
	if preset != nil {
		if preset.Note != "" {
			fmt.Fprintln(c.out, c.dim("  "+preset.Note))
		}
		if preset.KeyURL != "" {
			fmt.Fprintln(c.out, c.dim("  获取 Key: "+preset.KeyURL))
		}
	}

	// API 格式
	defFmt := FormatOpenAI
	if preset != nil && preset.APIFmt != "" {
		defFmt = preset.APIFmt
	}
	if !firstRun && providerID == cur.Provider && validFormat(cur.APIFmt) {
		defFmt = cur.APIFmt
	}
	apiFmt := defFmt
	for {
		line, err = c.promptLine(fmt.Sprintf("API 格式  1) OpenAI 兼容 (/chat/completions)  2) Anthropic (/v1/messages)  [回车=%s]: ", defFmt))
		if err != nil {
			return false, err
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "":
			apiFmt = defFmt
		case "1", "openai", "oa":
			apiFmt = FormatOpenAI
		case "2", "anthropic":
			apiFmt = FormatAnthropic
		default:
			fmt.Fprintln(c.out, c.paint("33", "  请输入 1 或 2（或 openai / anthropic）。"))
			continue
		}
		break
	}

	// Base URL
	defBase := ""
	if preset != nil {
		defBase = preset.BaseURL
	}
	if !firstRun && providerID == cur.Provider && cur.BaseURL != "" {
		defBase = cur.BaseURL
	}
	var base string
	for {
		line, err = c.promptLine(fmt.Sprintf("API 地址 Base URL [回车=%s]: ", defBase))
		if err != nil {
			return false, err
		}
		base = strings.TrimSpace(line)
		if base == "" {
			base = defBase
		}
		if base == "" {
			fmt.Fprintln(c.out, c.paint("33", "  地址不能为空，请填写（例如 https://api.deepseek.com/v1）。"))
			continue
		}
		u, uerr := url.Parse(base)
		if uerr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			fmt.Fprintln(c.out, c.paint("33", "  地址格式无效，需以 http:// 或 https:// 开头并包含主机名。"))
			continue
		}
		break
	}

	// 模型
	defModel := ""
	if preset != nil && len(preset.Models) > 0 {
		defModel = preset.Models[0]
	}
	if !firstRun && providerID == cur.Provider && cur.Model != "" {
		defModel = cur.Model
	}
	if preset != nil && len(preset.Models) > 0 {
		fmt.Fprintln(c.out, c.dim("  推荐模型: "+strings.Join(preset.Models, ", ")))
	}
	var model string
	for {
		line, err = c.promptLine(fmt.Sprintf("模型名称 [回车=%s]: ", defModel))
		if err != nil {
			return false, err
		}
		model = strings.TrimSpace(line)
		if model == "" {
			model = defModel
		}
		if model == "" {
			fmt.Fprintln(c.out, c.paint("33", "  模型名称不能为空。"))
			continue
		}
		if strings.ContainsAny(model, " \t") {
			fmt.Fprintln(c.out, c.paint("33", "  模型名称不能包含空格。"))
			continue
		}
		break
	}

	// API Key（不显示输入内容）
	key := cur.APIKey
	if providerID != cur.Provider {
		key = ""
	}
	var newKey string
	for {
		var prompt string
		if key != "" && !firstRun {
			prompt = fmt.Sprintf("API Key（当前 %s，回车保持不变）: ", maskKey(key))
		} else if isLocalURL(base) {
			prompt = "API Key（本地地址可留空）: "
		} else {
			prompt = "API Key: "
		}
		line, err = c.readSecret(prompt)
		if err != nil {
			return false, err
		}
		newKey = strings.TrimSpace(line)
		if newKey == "" {
			if key != "" && !firstRun {
				newKey = key
				break
			}
			if !isLocalURL(base) {
				fmt.Fprintln(c.out, c.paint("33", "  API Key 不能为空（本地地址可留空）；如暂不配置可按 Ctrl+C 退出。"))
				continue
			}
		}
		break
	}

	// 代理
	defProxy := cur.Proxy
	proxyPrompt := "代理地址（可选，如 http://127.0.0.1:7890）"
	if defProxy != "" {
		proxyPrompt += fmt.Sprintf(" [回车=%s，输入 - 清除]", defProxy)
	} else {
		proxyPrompt += " [回车不使用]"
	}
	line, err = c.promptLine(proxyPrompt + ": ")
	if err != nil {
		return false, err
	}
	proxy := strings.TrimSpace(line)
	if proxy == "" {
		proxy = defProxy
	} else if proxy == "-" {
		proxy = ""
	}

	// 默认权限模式
	defMode := ModeAsk
	if !firstRun && validMode(cur.PermissionMode) {
		defMode = cur.PermissionMode
	}
	mode := defMode
	for {
		line, err = c.promptLine(fmt.Sprintf("默认权限模式  1) 只读诊断  2) 询问模式（推荐）  3) 自主模式  4) 完全访问  [回车=%s]: ", modeLabel(defMode)))
		if err != nil {
			return false, err
		}
		s := strings.TrimSpace(line)
		if s == "" {
			mode = defMode
			break
		}
		switch s {
		case "1":
			mode = ModeReadonly
		case "2":
			mode = ModeAsk
		case "3":
			mode = ModeAuto
		case "4":
			mode = ModeFull
		default:
			m, ok := parseModeArg(s)
			if !ok {
				fmt.Fprintln(c.out, c.paint("33", "  请输入 1-4。"))
				continue
			}
			mode = m
		}
		break
	}

	cfg := cur
	cfg.Provider = providerID
	cfg.APIFmt = apiFmt
	cfg.BaseURL = base
	cfg.Model = model
	cfg.APIKey = newKey
	cfg.Proxy = proxy
	cfg.PermissionMode = mode
	// 首次配置、切换服务商/模型或旧配置缺少字段时，按模型默认值填入上下文窗口与最大输出
	if firstRun || providerID != cur.Provider || model != cur.Model || cfg.ContextWindow <= 0 || cfg.MaxTokens <= 0 {
		d := lookupModelDefaults(providerID, model)
		if firstRun || providerID != cur.Provider || model != cur.Model || cfg.ContextWindow <= 0 {
			cfg.ContextWindow = d.ContextWindow
		}
		if firstRun || providerID != cur.Provider || model != cur.Model || cfg.MaxTokens <= 0 {
			cfg.MaxTokens = d.MaxOutputTokens
		}
	}
	saved, err := c.app.setConfig(cfg)
	if err != nil {
		return false, fmt.Errorf("配置校验失败：%w", err)
	}
	fmt.Fprintln(c.out, c.paint("32", "✓ 配置已保存: "+configPath(c.app.home)))
	fmt.Fprintln(c.out, c.dim(fmt.Sprintf("  上下文窗口 %d tokens · 最大输出 %d tokens（可在 config.json 中调整）", saved.ContextWindow, saved.MaxTokens)))

	if ok, perr := c.promptYN("是否测试连接？[Y/n]: ", true); perr == nil && ok {
		fmt.Fprint(c.out, "正在测试连接… ")
		reply, latency, terr := TestConnection(saved)
		if terr != nil {
			fmt.Fprintln(c.out, c.paint("31", "失败"))
			fmt.Fprintln(c.out, "  "+terr.Error())
			fmt.Fprintln(c.out, c.dim("  可稍后输入 /settings 重新配置。"))
		} else {
			fmt.Fprintln(c.out, c.paint("32", "成功")+fmt.Sprintf("（%d ms）", latency))
			fmt.Fprintln(c.out, "  模型回复: "+reply)
		}
	}
	return true, nil
}

// ---------------------------------------------------------------------------
// 单轮对话
// ---------------------------------------------------------------------------

func (c *cliUI) runTurn(text string) bool {
	cfg := c.app.getConfig()
	if err := cfg.validateForChat(); err != nil {
		fmt.Fprintln(c.out, c.paint("31", "无法开始对话："+err.Error()))
		fmt.Fprintln(c.out, c.dim("  输入 /settings 重新配置接口。"))
		return false
	}
	if c.session == nil {
		s, err := c.app.newSession(text)
		if err != nil {
			fmt.Fprintln(c.out, c.paint("31", err.Error()))
			return false
		}
		c.session = s
		fmt.Fprintln(c.out, c.dim(fmt.Sprintf("（新会话 %s，自动保存到 U 盘）", s.ID)))
	} else {
		fmt.Fprintln(c.out, c.dim(fmt.Sprintf("（继续会话 %s）", c.session.ID)))
	}
	userMsg := ChatMessage{Role: "user", Content: text, TS: nowMillis()}
	if err := c.app.appendMessage(c.session, userMsg); err != nil {
		fmt.Fprintln(c.out, c.paint("31", err.Error()))
		return false
	}

	env := &RunEnv{
		App:            c.app,
		SessionID:      c.session.ID,
		PermissionMode: cfg.PermissionMode,
		Config:         cfg,
		WorkDir:        c.app.workDir,
		Confirm:        c.confirmTool,
	}
	printer := &cliPrinter{ui: c, atLineStart: true}
	start := time.Now()
	err := c.app.runAgent(context.Background(), c.session, env, printer.handle)
	printer.finish()
	if err != nil {
		fmt.Fprintln(c.out, c.paint("31", "\n请求失败："+err.Error()))
		return false
	}
	fmt.Fprintln(c.out, c.dim(fmt.Sprintf("\n（本轮耗时 %.1fs · 会话文件: %s）", time.Since(start).Seconds(), filepath.Join(c.app.sessionsDir(), c.session.ID+".jsonl"))))
	return true
}

// confirmTool 在终端里询问 y/N（由 Agent 在需要权限确认时调用）。
func (c *cliUI) confirmTool(ctx context.Context, req ConfirmRequest) bool {
	if ctx.Err() != nil {
		return false
	}
	fmt.Fprintln(c.out)
	fmt.Fprintln(c.out, c.paint("33;1", "── 需要确认 ["+req.Level+"] "+req.Summary+" ──"))
	if strings.TrimSpace(req.Details) != "" {
		for _, line := range strings.Split(strings.TrimRight(req.Details, "\n"), "\n") {
			fmt.Fprintln(c.out, "  "+c.paint("1", line))
		}
	}
	ok, err := c.promptYN(c.paint("33", "允许执行？[y/N]: "), false)
	if err != nil {
		return false
	}
	if ok {
		fmt.Fprintln(c.out, c.paint("32", "已允许执行。"))
	} else {
		fmt.Fprintln(c.out, c.paint("33", "已拒绝该操作。"))
	}
	return ok
}

func (c *cliUI) printIndentedOutput(text string, maxLines, maxChars int) {
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	lines := strings.Split(text, "\n")
	truncated := false
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		truncated = true
	}
	chars := 0
	for i, line := range lines {
		if maxChars > 0 && chars+len(line)+1 > maxChars {
			lines = lines[:i]
			truncated = true
			break
		}
		chars += len(line) + 1
	}
	for _, line := range lines {
		fmt.Fprintln(c.out, "      "+c.paint("2", line))
	}
	if truncated {
		fmt.Fprintln(c.out, "      "+c.paint("2", "…（输出较长已截断，完整内容见 U 盘会话文件）"))
	}
}

// ---------------------------------------------------------------------------
// 终端输出渲染（消费 Agent 事件）
// ---------------------------------------------------------------------------

type cliPrinter struct {
	ui            *cliUI
	atLineStart   bool
	reasoningOpen bool
	roundStreamed bool
	roundReason   bool
	roundBuf      strings.Builder
}

func (p *cliPrinter) writeText(s string) {
	if s == "" {
		return
	}
	fmt.Fprint(p.ui.out, s)
	if strings.HasSuffix(s, "\n") {
		p.atLineStart = true
	} else {
		p.atLineStart = false
	}
}

func (p *cliPrinter) newlineIfNeeded() {
	if !p.atLineStart {
		fmt.Fprint(p.ui.out, "\n")
		p.atLineStart = true
	}
}

func (p *cliPrinter) closeReasoningColor() {
	if p.reasoningOpen {
		if p.ui.color {
			fmt.Fprint(p.ui.out, "\033[0m")
		}
		p.reasoningOpen = false
	}
}

func (p *cliPrinter) finish() {
	p.closeReasoningColor()
	if p.roundStreamed || p.roundReason {
		p.newlineIfNeeded()
	}
}

func (p *cliPrinter) handle(ev Event) {
	switch ev.Type {
	case "status":
		p.closeReasoningColor()
		if !p.atLineStart {
			p.newlineIfNeeded()
		}
		p.roundStreamed = false
		p.roundReason = false
		p.roundBuf.Reset()

	case "reasoning":
		if p.ui.app.getConfig().ReasoningMode == ReasoningHidden {
			return
		}
		if !p.roundReason {
			p.newlineIfNeeded()
			if p.ui.color {
				fmt.Fprint(p.ui.out, "\033[2m")
				p.reasoningOpen = true
			}
			fmt.Fprint(p.ui.out, "思考: ")
			p.atLineStart = false
			p.roundReason = true
		}
		p.writeText(ev.Text)

	case "delta":
		if !p.roundStreamed {
			p.closeReasoningColor()
			p.newlineIfNeeded()
			fmt.Fprint(p.ui.out, p.ui.paint("36;1", "AI> "))
			p.atLineStart = false
			p.roundStreamed = true
		}
		p.roundBuf.WriteString(ev.Text)
		p.writeText(ev.Text)

	case "assistant_done":
		p.closeReasoningColor()
		msg := ev.Message
		if msg != nil {
			// 模型空回复时服务端会填充提示文字（没有 delta），这里补打印
			if msg.Content != "" && p.roundBuf.Len() == 0 && !p.roundStreamed {
				p.newlineIfNeeded()
				fmt.Fprint(p.ui.out, p.ui.paint("36;1", "AI> "))
				p.atLineStart = false
				p.writeText(msg.Content)
				p.roundStreamed = true
			}
			if p.roundStreamed || p.roundReason {
				p.newlineIfNeeded()
			}
			for _, tc := range msg.ToolCalls {
				args := map[string]interface{}{}
				_ = json.Unmarshal([]byte(tc.Arguments), &args)
				label := cliToolLabel(tc.Name)
				summary := cliToolSummary(tc.Name, args)
				line := "  " + p.ui.paint("36", "⚙") + " " + p.ui.paint("1", label)
				if summary != "" {
					line += " " + p.ui.paint("2", summary)
				}
				fmt.Fprintln(p.ui.out, line)
				p.atLineStart = true
			}
		}
		p.roundStreamed = false
		p.roundReason = false
		p.roundBuf.Reset()

	case "tool_result":
		p.newlineIfNeeded()
		ok := ev.Ok != nil && *ev.Ok
		status, color := "✓ 完成", "32"
		if ev.Denied {
			color = "33"
			if strings.Contains(ev.Output, "已强制拦截") {
				status = "✗ 已拦截"
			} else {
				status = "✗ 已拒绝"
			}
		} else if !ok {
			status, color = "✗ 失败", "31"
		}
		line := "    " + p.ui.paint(color, status)
		if ev.DurationMs > 0 && !ev.Denied {
			line += p.ui.dim(" · " + cliFmtDuration(ev.DurationMs))
		}
		fmt.Fprintln(p.ui.out, line)
		p.atLineStart = true
		p.ui.printIndentedOutput(ev.Output, 45, 6000)

	case "error":
		p.closeReasoningColor()
		p.newlineIfNeeded()
		fmt.Fprintln(p.ui.out, p.ui.paint("31", "错误："+ev.Error))
		p.atLineStart = true
	}
}

func cliFmtDuration(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	return fmt.Sprintf("%.1fs", float64(ms)/1000)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func cliToolLabel(name string) string {
	switch name {
	case "get_system_info":
		return "系统信息"
	case "run_shell":
		return "执行命令"
	case "read_file":
		return "读取文件"
	case "write_file":
		return "写入文件"
	case "list_dir":
		return "列出目录"
	case "search_files":
		return "搜索文件"
	case "get_processes":
		return "进程列表"
	case "get_network_info":
		return "网络信息"
	case "get_services":
		return "服务状态"
	case "get_logs":
		return "读取日志"
	case "write_report":
		return "保存报告"
	}
	return name
}

func cliToolSummary(name string, args map[string]interface{}) string {
	switch name {
	case "run_shell":
		return "$ " + oneLine(argString(args, "command"))
	case "read_file", "write_file", "list_dir":
		return argString(args, "path")
	case "search_files":
		return fmt.Sprintf("/%s/ @ %s", oneLine(argString(args, "query")), argString(args, "path"))
	case "get_logs":
		if strings.EqualFold(argString(args, "source"), "file") {
			return argString(args, "path")
		}
		var parts []string
		for _, k := range []string{"source", "unit", "since"} {
			if v := strings.TrimSpace(argString(args, k)); v != "" {
				parts = append(parts, v)
			}
		}
		return strings.Join(parts, " · ")
	case "get_processes":
		var parts []string
		for _, k := range []string{"sort_by", "filter"} {
			if v := strings.TrimSpace(argString(args, k)); v != "" {
				parts = append(parts, v)
			}
		}
		return strings.Join(parts, " · ")
	case "get_services":
		return argString(args, "filter")
	case "write_report":
		return argString(args, "title")
	}
	return ""
}
