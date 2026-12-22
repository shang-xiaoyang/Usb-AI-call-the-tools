package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Event 是通过 SSE 推送给前端的实时事件。
type Event struct {
	Type       string       `json:"type"`
	Text       string       `json:"text,omitempty"`
	SessionID  string       `json:"sessionId,omitempty"`
	Title      string       `json:"title,omitempty"`
	Message    *ChatMessage `json:"message,omitempty"`
	ConfirmID  string       `json:"confirmId,omitempty"`
	ToolCallID string       `json:"toolCallId,omitempty"`
	Tool       string       `json:"tool,omitempty"`
	Summary    string       `json:"summary,omitempty"`
	Details    string       `json:"details,omitempty"`
	Level      string       `json:"level,omitempty"`
	Approved   *bool        `json:"approved,omitempty"`
	Ok         *bool        `json:"ok,omitempty"`
	Denied     bool         `json:"denied,omitempty"`
	Output     string       `json:"output,omitempty"`
	DurationMs int64        `json:"durationMs,omitempty"`
	Error      string       `json:"error,omitempty"`
	Round      int          `json:"round,omitempty"`
}

// ConfirmRequest 是弹出确认框时需要展示的信息。
type ConfirmRequest struct {
	ToolCallID string
	Tool       string
	Summary    string
	Details    string
	Level      string
}

type permDecision struct {
	Allow       bool
	NeedConfirm bool
	DenyReason  string
	Summary     string
	Details     string
	Level       string
}

type toolOutcome struct {
	Output     string
	OK         bool
	Denied     bool
	DurationMs int64
}

// decidePermission 根据权限模式、工具类型与参数决定：允许 / 需要确认 / 拒绝。
func decidePermission(mode string, tool *Tool, args map[string]interface{}) permDecision {
	switch tool.Kind {
	case "read", "report":
		return permDecision{Allow: true}
	case "write":
		path := strings.TrimSpace(argString(args, "path"))
		reason := strings.TrimSpace(argString(args, "reason"))
		content, _ := args["content"].(string)
		var details strings.Builder
		fmt.Fprintf(&details, "文件: %s\n大小: %d 字符\n", path, len([]rune(content)))
		if reason != "" {
			fmt.Fprintf(&details, "原因: %s\n", reason)
		}
		details.WriteString("\n写入内容预览（前 1500 字符）:\n")
		if content == "" {
			details.WriteString("（空内容）\n")
		} else {
			details.WriteString(truncateUTF8Bytes(content, 1500))
			if len(content) > 1500 {
				details.WriteString("\n…")
			}
		}
		d := permDecision{
			Summary: "写入文件: " + path,
			Details: details.String(),
			Level:   "写入文件",
		}
		switch mode {
		case ModeReadonly:
			d.DenyReason = "当前为只读诊断模式，禁止写入文件。"
		case ModeAsk, ModeAuto:
			d.Allow, d.NeedConfirm = true, true
		case ModeFull:
			d.Allow = true
		default:
			d.Allow, d.NeedConfirm = true, true
		}
		return d
	case "shell":
		command := strings.TrimSpace(argString(args, "command"))
		risk := classifyShell(command)
		var details strings.Builder
		fmt.Fprintf(&details, "命令:\n%s\n", command)
		if cwd := strings.TrimSpace(argString(args, "cwd")); cwd != "" {
			fmt.Fprintf(&details, "\n工作目录: %s\n", cwd)
		}
		if t := argInt(args, "timeout_sec", 0); t > 0 {
			fmt.Fprintf(&details, "超时: %d 秒\n", t)
		}
		level := "修改类命令"
		switch risk.Level {
		case "readonly":
			level = "只读命令"
		case "catastrophic":
			level = "高风险命令"
		}
		d := permDecision{
			Summary: "执行 shell 命令",
			Details: details.String(),
			Level:   level,
		}
		if risk.Level == "catastrophic" {
			reason := risk.Reason
			if reason == "" {
				reason = "可能破坏系统或磁盘"
			}
			d.DenyReason = fmt.Sprintf("已强制拦截高风险命令（%s）。如确需执行，请用户在终端中手动运行。", reason)
			return d
		}
		switch mode {
		case ModeReadonly:
			if risk.Level == "readonly" {
				d.Allow = true
			} else {
				d.DenyReason = "当前为只读诊断模式，只允许执行只读命令。"
			}
		case ModeAsk:
			d.Allow, d.NeedConfirm = true, true
		case ModeAuto:
			if risk.Level == "readonly" {
				d.Allow = true
			} else {
				d.Allow, d.NeedConfirm = true, true
			}
		case ModeFull:
			d.Allow = true
		default:
			d.Allow, d.NeedConfirm = true, true
		}
		return d
	}
	return permDecision{Allow: true}
}

func (a *App) executeToolCall(ctx context.Context, env *RunEnv, toolMap map[string]*Tool, tc ToolCall, emit func(Event)) toolOutcome {
	start := time.Now()
	elapsed := func() int64 { return durationMillis(time.Since(start)) }
	args := map[string]interface{}{}
	raw := strings.TrimSpace(tc.Arguments)
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &args); err != nil {
			msg := fmt.Sprintf("工具参数解析失败（不是合法的 JSON 对象）: %v\n原始参数: %s", err, truncateForDisplay(raw, 500))
			a.appendAudit(auditEntry{Session: env.SessionID, Tool: tc.Name, Args: truncateUTF8Bytes(raw, 2000), Decision: "invalid"})
			return toolOutcome{Output: msg, DurationMs: elapsed()}
		}
	}
	if args == nil {
		args = map[string]interface{}{}
	}
	tool := toolMap[tc.Name]
	if tool == nil {
		a.appendAudit(auditEntry{Session: env.SessionID, Tool: tc.Name, Args: truncateUTF8Bytes(raw, 2000), Decision: "invalid", Note: "未知工具"})
		return toolOutcome{Output: fmt.Sprintf("未知工具: %s（可用工具请参考系统提示）", tc.Name), DurationMs: elapsed()}
	}
	argsJSON, _ := json.Marshal(args)
	argsPreview := truncateUTF8Bytes(string(argsJSON), 2000)

	decision := decidePermission(env.PermissionMode, tool, args)
	if decision.DenyReason != "" {
		a.appendAudit(auditEntry{Session: env.SessionID, Tool: tc.Name, Args: argsPreview, Decision: "blocked", Note: decision.DenyReason, DurationMs: elapsed()})
		out := "权限拒绝：" + decision.DenyReason + "\n请不要重复尝试该操作；请向用户说明情况，或建议用户切换权限模式 / 手动执行。"
		return toolOutcome{Output: out, OK: false, Denied: true, DurationMs: elapsed()}
	}

	auditDecision := "allowed"
	if decision.NeedConfirm {
		confirmReq := ConfirmRequest{
			ToolCallID: tc.ID,
			Tool:       tc.Name,
			Summary:    decision.Summary,
			Details:    decision.Details,
			Level:      decision.Level,
		}
		var approved bool
		if env.Confirm != nil {
			approved = env.Confirm(ctx, confirmReq)
		} else {
			approved = a.askConfirm(ctx, emit, confirmReq)
		}
		if !approved {
			if ctx.Err() != nil {
				return toolOutcome{Output: "操作已取消（任务被中止）。", OK: false, Denied: true, DurationMs: elapsed()}
			}
			a.appendAudit(auditEntry{Session: env.SessionID, Tool: tc.Name, Args: argsPreview, Decision: "denied", Note: "用户拒绝确认", DurationMs: elapsed()})
			return toolOutcome{
				Output:     "用户拒绝了此操作（用户选择不执行）。请不要重复尝试；请向用户说明为什么需要该操作，或给出替代方案。",
				OK:         false,
				Denied:     true,
				DurationMs: elapsed(),
			}
		}
		auditDecision = "approved"
	}

	toolCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := tool.Run(toolCtx, args, env)
	dur := elapsed()
	if err != nil {
		if ctx.Err() != nil {
			return toolOutcome{Output: "操作已取消（任务被中止）。", OK: false, DurationMs: dur}
		}
		a.appendAudit(auditEntry{Session: env.SessionID, Tool: tc.Name, Args: argsPreview, Decision: "error", Note: truncateUTF8Bytes(err.Error(), 500), DurationMs: dur})
		return toolOutcome{Output: "工具执行出错: " + err.Error(), OK: false, DurationMs: dur}
	}
	a.appendAudit(auditEntry{Session: env.SessionID, Tool: tc.Name, Args: argsPreview, Decision: auditDecision, DurationMs: dur})
	if strings.TrimSpace(out) == "" {
		out = "(无输出)"
	}
	return toolOutcome{Output: out, OK: true, DurationMs: dur}
}

func (a *App) runAgent(ctx context.Context, s *Session, env *RunEnv, emit func(Event)) error {
	tools := toolRegistry()
	toolMap := make(map[string]*Tool, len(tools))
	for _, t := range tools {
		toolMap[t.Name] = t
	}
	specs := toolSpecs(tools)
	maxRounds := env.Config.MaxToolRounds

	for round := 1; ; round++ {
		if maxRounds > 0 && round > maxRounds {
			return fmt.Errorf("已达到最大工具调用轮数（%d），任务尚未完成。可在设置中将最大工具调用轮数设为 0（不限制）或调大上限，也可继续发送消息让模型接着处理。", maxRounds)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		system := buildSystemPrompt(env)
		msgs := prepareMessages(s.Messages)
		if env.App != nil {
			msgs = env.App.hydrateAttachments(msgs)
		}
		msgs = trimMessagesTokens(msgs, inputTokenBudget(env.Config, system, specs))
		emit(Event{Type: "status", Text: fmt.Sprintf("正在请求模型（第 %d 轮）…", round)})

		resp, err := StreamChat(ctx, env.Config, system, msgs, specs, StreamCallbacks{
			OnDelta:     func(text string) { emit(Event{Type: "delta", Text: text}) },
			OnReasoning: func(text string) { emit(Event{Type: "reasoning", Text: text}) },
		})
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}

		assistant := ChatMessage{
			Role:      "assistant",
			Content:   resp.Content,
			Reasoning: resp.Reasoning,
			TS:        nowMillis(),
		}
		for _, tc := range resp.ToolCalls {
			if strings.TrimSpace(tc.Name) == "" {
				continue
			}
			if tc.ID == "" {
				tc.ID = "call_" + randomHex(8)
			}
			if strings.TrimSpace(tc.Arguments) == "" {
				tc.Arguments = "{}"
			}
			assistant.ToolCalls = append(assistant.ToolCalls, tc)
		}
		if len(assistant.ToolCalls) == 0 && strings.TrimSpace(assistant.Content) == "" {
			assistant.Content = "（模型返回了空内容，请重试或检查接口配置）"
		}
		if err := a.appendMessage(s, assistant); err != nil {
			return err
		}
		msgCopy := assistant
		emit(Event{Type: "assistant_done", Message: &msgCopy})
		if len(assistant.ToolCalls) == 0 {
			return nil
		}

		for _, tc := range assistant.ToolCalls {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			emit(Event{Type: "tool_start", ToolCallID: tc.ID, Tool: tc.Name})
			outcome := a.executeToolCall(ctx, env, toolMap, tc, emit)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			toolMsg := ChatMessage{
				Role:       "tool",
				ToolCallID: tc.ID,
				Name:       tc.Name,
				Content:    outcome.Output,
				TS:         nowMillis(),
			}
			if err := a.appendMessage(s, toolMsg); err != nil {
				return err
			}
			ok := outcome.OK
			emit(Event{
				Type:       "tool_result",
				ToolCallID: tc.ID,
				Tool:       tc.Name,
				Ok:         &ok,
				Denied:     outcome.Denied,
				Output:     outcome.Output,
				DurationMs: outcome.DurationMs,
			})
		}
	}
}

// prepareMessages 清洗历史消息：丢弃孤立/空的条目，并为中断的工具调用补齐结果，避免接口报错。
func prepareMessages(msgs []ChatMessage) []ChatMessage {
	out := make([]ChatMessage, 0, len(msgs))
	i := 0
	for i < len(msgs) {
		m := msgs[i]
		switch m.Role {
		case "user":
			if strings.TrimSpace(m.Content) != "" || len(m.Attachments) > 0 {
				out = append(out, ChatMessage{
					Role:        "user",
					Content:     m.Content,
					Attachments: append([]Attachment(nil), m.Attachments...),
				})
			}
			i++
		case "assistant":
			if len(m.ToolCalls) == 0 {
				if strings.TrimSpace(m.Content) != "" {
					out = append(out, ChatMessage{Role: "assistant", Content: m.Content})
				}
				i++
				continue
			}
			am := ChatMessage{Role: "assistant", Content: m.Content}
			wanted := map[string]bool{}
			for _, tc := range m.ToolCalls {
				if strings.TrimSpace(tc.Name) == "" {
					continue
				}
				if tc.ID == "" {
					tc.ID = "call_" + randomHex(6)
				}
				if strings.TrimSpace(tc.Arguments) == "" {
					tc.Arguments = "{}"
				}
				am.ToolCalls = append(am.ToolCalls, tc)
				wanted[tc.ID] = true
			}
			if len(am.ToolCalls) == 0 {
				if strings.TrimSpace(am.Content) != "" {
					out = append(out, ChatMessage{Role: "assistant", Content: am.Content})
				}
				i++
				continue
			}
			out = append(out, am)
			i++
			got := map[string]bool{}
			for i < len(msgs) && msgs[i].Role == "tool" {
				tid := msgs[i].ToolCallID
				if wanted[tid] && !got[tid] {
					out = append(out, ChatMessage{Role: "tool", ToolCallID: tid, Name: msgs[i].Name, Content: msgs[i].Content})
					got[tid] = true
				}
				i++
			}
			for _, tc := range am.ToolCalls {
				if !got[tc.ID] {
					out = append(out, ChatMessage{Role: "tool", ToolCallID: tc.ID, Name: tc.Name, Content: "（工具调用被中断，没有返回结果）"})
				}
			}
		default:
			// 孤立的 tool 消息或未知角色直接跳过
			i++
		}
	}
	return out
}

func msgChars(m ChatMessage) int {
	n := len(m.Content) + 32
	for _, tc := range m.ToolCalls {
		n += len(tc.Name) + len(tc.Arguments) + 16
	}
	return n
}

// estimateTokens 用保守规则估算文本 tokens：中日韩文字/全角字符约 1 字符 1 token，
// 其余字符约 3~4 字符 1 token（略高估以避免超过模型上下文窗口）。
func estimateTokens(s string) int {
	tenths := 0
	for _, r := range s {
		if r >= 0x2E80 {
			tenths += 10
		} else {
			tenths += 3
		}
	}
	return (tenths + 9) / 10
}

func msgTokens(m ChatMessage) int {
	n := estimateTokens(m.Content) + 8
	for _, tc := range m.ToolCalls {
		n += estimateTokens(tc.Name) + estimateTokens(tc.Arguments) + 8
	}
	for _, att := range m.Attachments {
		if att.Kind == "image" {
			n += 800
			continue
		}
		if len(att.Data) > 0 {
			n += len(att.Data)/3 + 32
		} else {
			n += 64
		}
	}
	return n
}

// inputTokenBudget 根据模型上下文窗口、最大输出以及系统提示/工具定义预留计算可用输入预算。
func inputTokenBudget(cfg Config, system string, specs []ToolSpec) int {
	window := cfg.ContextWindow
	if window <= 0 {
		window = fallbackModelDefaults.ContextWindow
	}
	maxOut := cfg.MaxTokens
	if maxOut <= 0 {
		maxOut = fallbackModelDefaults.MaxOutputTokens
	}
	reserved := estimateTokens(system) + 512
	if len(specs) > 0 {
		if b, err := json.Marshal(specs); err == nil {
			reserved += estimateTokens(string(b))
		}
	}
	budget := window - maxOut - reserved
	if budget < 1024 {
		budget = 1024
	}
	return budget
}

func totalChars(msgs []ChatMessage) int {
	n := 0
	for _, m := range msgs {
		n += msgChars(m)
	}
	return n
}

// trimMessages 按字符预算保留最近若干轮完整对话（旧接口，供兼容/测试使用）。
func trimMessages(msgs []ChatMessage, budget int) []ChatMessage {
	return trimMessagesBy(msgs, budget, msgChars)
}

// trimMessagesTokens 按估算 tokens 预算保留最近若干轮完整对话。
func trimMessagesTokens(msgs []ChatMessage, budget int) []ChatMessage {
	return trimMessagesBy(msgs, budget, msgTokens)
}

func trimMessagesBy(msgs []ChatMessage, budget int, weight func(ChatMessage) int) []ChatMessage {
	if budget <= 0 {
		budget = 100000
	}
	sum := func(list []ChatMessage) int {
		n := 0
		for _, m := range list {
			n += weight(m)
		}
		return n
	}
	if sum(msgs) <= budget {
		return msgs
	}
	var userIdx []int
	for i, m := range msgs {
		if m.Role == "user" {
			userIdx = append(userIdx, i)
		}
	}
	if len(userIdx) == 0 {
		return msgs
	}
	n := len(msgs)
	suffix := make([]int, n+1)
	for i := n - 1; i >= 0; i-- {
		suffix[i] = suffix[i+1] + weight(msgs[i])
	}
	chosen := userIdx[len(userIdx)-1]
	for _, idx := range userIdx {
		if suffix[idx] <= budget {
			chosen = idx
			break
		}
	}
	trimmed := append([]ChatMessage(nil), msgs[chosen:]...)
	// 单轮内工具输出过多时，从最早的工具结果开始压缩
	if sum(trimmed) > budget {
		for i := range trimmed {
			if sum(trimmed) <= budget {
				break
			}
			if trimmed[i].Role == "tool" && len(trimmed[i].Content) > 2000 {
				trimmed[i].Content = truncateUTF8Bytes(trimmed[i].Content, 2000) + "\n...（较早的工具输出已截断以节省上下文）"
			}
		}
	}
	return trimmed
}

func buildSystemPrompt(env *RunEnv) string {
	hostname, _ := os.Hostname()
	username := ""
	if u, err := user.Current(); err == nil {
		username = u.Username
	}
	kernel := readFirstLine("/proc/sys/kernel/osrelease")
	dataDir := ""
	if env.App != nil {
		dataDir = filepath.Join(env.App.home, "data")
	}

	var modeExtra string
	switch env.PermissionMode {
	case ModeReadonly:
		modeExtra = "当前只能使用只读工具和只读 shell 命令收集信息；任何写文件或修改类命令都会被拒绝。如确实需要修改，请明确告知用户需要切换权限模式，并给出具体命令让用户手动执行。"
	case ModeAsk:
		modeExtra = "内置只读工具自动执行；run_shell 命令与 write_file 写入前都会弹窗请用户确认。请把要执行的命令写得清晰、目的明确，尽量合并相关查询以减少确认次数；被拒绝后不要重复提交相同操作。"
	case ModeAuto:
		modeExtra = "只读工具与只读 shell 命令自动执行；修改类命令、写入文件前会弹窗确认。优先使用只读工具和只读命令收集信息。"
	case ModeFull:
		modeExtra = "所有操作都会自动执行，但格式化磁盘、dd 写盘、递归删除系统目录等灾难性命令会被强制拦截。即便在完全访问模式下也请保持谨慎，修改前先备份。"
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, `你是一名运行在可移动 U 盘上的 Linux 系统诊断助手，正在帮助用户排查当前机器的问题。请使用中文回答。

# 当前环境
- 时间：%s
- 主机名：%s
- 发行版：%s
- 内核：%s（架构 %s）
- 当前用户：%s（uid=%d）
- 程序工作目录：%s
- U 盘数据目录：%s

# 当前权限模式：%s
%s

# 工具使用原则
- 先了解系统整体情况（get_system_info），再根据问题有针对性地使用 get_services、get_processes、get_network_info、get_logs、read_file、list_dir、search_files 等只读工具。
- run_shell 用于执行非交互式命令：禁止运行 vim、top、less 等需要前台交互的程序；分页输出请加 --no-pager；查看日志要限制行数；耗时命令设置合理的 timeout_sec（默认 60 秒）。
- 本环境无法输入密码：命令中不要依赖 sudo 交互输入密码。若当前是普通用户且操作需要 root，请向用户说明需要其手动用 sudo 执行或切换用户，不要反复尝试失败的命令。
- 不要编造或猜测命令输出；所有结论必须基于工具返回的真实信息。信息不足时继续排查，或向用户询问更具体的现象。

# 安全与变更原则
- 修改任何配置或文件前，先用 run_shell 备份原文件（例如 cp -a 文件 文件.bak.$(date +%%s)），并说明修改原因与影响。
- 不要执行不可逆操作。操作被权限系统或用户拒绝后，不要尝试绕过或换一种写法重复执行，应向用户解释原因并给出替代方案或建议手动执行。
- 不要在回复或文件中输出 API Key、密码等敏感凭据。

# 输出要求
- 用中文回答，条理清晰：先给结论或判断，再列出关键证据（命令输出要点），最后给出建议的下一步或修复步骤。
- 当用户要求生成报告，或完成一次较完整的排查时，调用 write_report 将 Markdown 报告保存到 U 盘（报告包含：问题现象、排查过程与关键证据、根因分析、处理措施、后续建议）。
- 当前是第 1 轮或后续轮次都保持简洁，避免重复已经执行过的命令。`,
		time.Now().Format("2006-01-02 15:04:05"),
		hostname,
		readOSRelease(),
		kernel,
		runtime.GOARCH,
		username,
		os.Getuid(),
		env.WorkDir,
		dataDir,
		modeLabel(env.PermissionMode),
		modeExtra,
	)
	return sb.String()
}
