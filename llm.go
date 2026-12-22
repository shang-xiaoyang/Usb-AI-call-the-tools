package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ToolCall 是模型返回的一次工具调用。Arguments 为原始 JSON 字符串。
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ChatMessage 是会话中的一条消息，同时用于界面展示与落盘存储。
type ChatMessage struct {
	Role        string       `json:"role"` // user | assistant | tool
	Content     string       `json:"content"`
	Reasoning   string       `json:"reasoning,omitempty"`
	ToolCalls   []ToolCall   `json:"tool_calls,omitempty"`
	ToolCallID  string       `json:"tool_call_id,omitempty"`
	Name        string       `json:"name,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	TS          int64        `json:"ts,omitempty"`
}

// attachmentTextSuffix 把文本附件（日志、配置、代码等）拼入用户消息文本。
func attachmentTextSuffix(atts []Attachment) string {
	var sb strings.Builder
	for _, att := range atts {
		if att.Kind != "text" {
			continue
		}
		if len(att.Data) == 0 {
			continue
		}
		name := att.Name
		if name == "" {
			name = "附件"
		}
		sb.WriteString("\n\n--- 附件: ")
		sb.WriteString(name)
		sb.WriteString(" ---\n")
		sb.Write(att.Data)
		if att.Size > int64(len(att.Data)) {
			sb.WriteString("\n...（附件内容过长，已截断）")
		}
		sb.WriteString("\n--- 附件结束 ---")
	}
	return sb.String()
}

func hasImageAttachments(atts []Attachment) bool {
	for _, att := range atts {
		if att.Kind == "image" && len(att.Data) > 0 {
			return true
		}
	}
	return false
}

// ToolSpec 是发送给模型的工具声明。
type ToolSpec struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Parameters  map[string]interface{} `json:"parameters"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens,omitempty"`
	CompletionTokens int `json:"completion_tokens,omitempty"`
	TotalTokens      int `json:"total_tokens,omitempty"`
}

type LLMResponse struct {
	Content      string
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
	Usage        *Usage
}

type StreamCallbacks struct {
	OnDelta     func(string)
	OnReasoning func(string)
}

func (cb StreamCallbacks) delta(s string) {
	if s != "" && cb.OnDelta != nil {
		cb.OnDelta(s)
	}
}

func (cb StreamCallbacks) reasoning(s string) {
	if s != "" && cb.OnReasoning != nil {
		cb.OnReasoning(s)
	}
}

func httpClientFor(cfg Config) (*http.Client, error) {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 180 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	if strings.TrimSpace(cfg.Proxy) != "" {
		u, err := parseProxyURL(cfg.Proxy)
		if err != nil {
			return nil, err
		}
		tr.Proxy = http.ProxyURL(u)
	}
	if cfg.SkipTLSVerify {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // 用户显式开启，用于自签名证书的内网网关
	}
	return &http.Client{Transport: tr}, nil
}

func openAIEndpoint(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/chat/completions") {
		return b
	}
	return b + "/chat/completions"
}

func anthropicEndpoint(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/messages") {
		return b
	}
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func modelsEndpoint(cfg Config) string {
	b := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.APIFmt == FormatAnthropic {
		if strings.HasSuffix(b, "/messages") {
			b = strings.TrimSuffix(b, "/messages")
		}
		if !strings.HasSuffix(b, "/v1") {
			b += "/v1"
		}
		return b + "/models"
	}
	b = strings.TrimSuffix(b, "/chat/completions")
	return strings.TrimRight(b, "/") + "/models"
}

func statusHint(status int) string {
	switch status {
	case 400:
		return "请求参数可能有误"
	case 401:
		return "API Key 无效或未授权"
	case 403:
		return "无权限访问（请检查 Key 与模型权限）"
	case 404:
		return "接口地址或模型不存在"
	case 429:
		return "请求过于频繁或额度不足"
	case 500, 502, 503, 504:
		return "模型服务端异常"
	}
	return "接口返回错误"
}

func extractAPIError(body []byte, status int) string {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return fmt.Sprintf("%s（HTTP %d，响应为空）", statusHint(status), status)
	}
	var raw struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
		Msg     string          `json:"msg"`
		Detail  string          `json:"detail"`
	}
	msg := ""
	if json.Unmarshal(body, &raw) == nil {
		switch {
		case len(raw.Error) > 0:
			var s string
			if json.Unmarshal(raw.Error, &s) == nil && s != "" {
				msg = s
			} else {
				var o struct {
					Message string `json:"message"`
					Type    string `json:"type"`
					Code    string `json:"code"`
				}
				if json.Unmarshal(raw.Error, &o) == nil {
					msg = o.Message
					if msg == "" {
						msg = o.Type
					}
					if msg == "" {
						msg = o.Code
					}
				}
			}
		case raw.Message != "":
			msg = raw.Message
		case raw.Msg != "":
			msg = raw.Msg
		case raw.Detail != "":
			msg = raw.Detail
		}
	}
	if msg == "" {
		s := string(body)
		if len(s) > 400 {
			s = truncateUTF8Bytes(s, 400) + "…"
		}
		msg = s
	}
	if status == 0 {
		return msg
	}
	return fmt.Sprintf("%s（HTTP %d）：%s", statusHint(status), status, msg)
}

func truncateUTF8Bytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	// 回退到合法的 UTF-8 边界
	cut := max
	for cut > 0 && cut < len(s) {
		if s[cut]&0xc0 != 0x80 {
			break
		}
		cut--
	}
	return s[:cut]
}

func addAuthHeaders(req *http.Request, cfg Config) {
	key := strings.TrimSpace(cfg.APIKey)
	if cfg.APIFmt == FormatAnthropic {
		req.Header.Set("anthropic-version", "2023-06-01")
		if key != "" {
			req.Header.Set("x-api-key", key)
			// 部分兼容 Anthropic 协议的网关只认 Bearer
			req.Header.Set("Authorization", "Bearer "+key)
		}
		return
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

// StreamChat 调用模型接口，支持 OpenAI 兼容格式与 Anthropic Messages 格式。
func StreamChat(ctx context.Context, cfg Config, system string, msgs []ChatMessage, tools []ToolSpec, cb StreamCallbacks) (*LLMResponse, error) {
	client, err := httpClientFor(cfg)
	if err != nil {
		return nil, err
	}
	if cfg.APIFmt == FormatAnthropic {
		return streamAnthropic(ctx, client, cfg, system, msgs, tools, cb)
	}
	return streamOpenAI(ctx, client, cfg, system, msgs, tools, cb)
}

// ---------------------------------------------------------------------------
// OpenAI 兼容格式 (/chat/completions)
// ---------------------------------------------------------------------------

func openAIMessages(system string, msgs []ChatMessage) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(msgs)+1)
	if system != "" {
		out = append(out, map[string]interface{}{"role": "system", "content": system})
	}
	for _, m := range msgs {
		switch m.Role {
		case "user":
			text := m.Content + attachmentTextSuffix(m.Attachments)
			if !hasImageAttachments(m.Attachments) {
				out = append(out, map[string]interface{}{"role": "user", "content": text})
				break
			}
			parts := make([]map[string]interface{}, 0, len(m.Attachments)+1)
			if strings.TrimSpace(text) != "" {
				parts = append(parts, map[string]interface{}{"type": "text", "text": text})
			}
			for _, att := range m.Attachments {
				if att.Kind != "image" || len(att.Data) == 0 {
					continue
				}
				parts = append(parts, map[string]interface{}{
					"type": "image_url",
					"image_url": map[string]interface{}{
						"url": "data:" + att.Mime + ";base64," + base64.StdEncoding.EncodeToString(att.Data),
					},
				})
			}
			out = append(out, map[string]interface{}{"role": "user", "content": parts})
		case "assistant":
			item := map[string]interface{}{"role": "assistant", "content": m.Content}
			if len(m.ToolCalls) > 0 {
				tcs := make([]map[string]interface{}, 0, len(m.ToolCalls))
				for _, tc := range m.ToolCalls {
					args := tc.Arguments
					if strings.TrimSpace(args) == "" {
						args = "{}"
					}
					tcs = append(tcs, map[string]interface{}{
						"id":   tc.ID,
						"type": "function",
						"function": map[string]interface{}{
							"name":      tc.Name,
							"arguments": args,
						},
					})
				}
				item["tool_calls"] = tcs
			}
			out = append(out, item)
		case "tool":
			out = append(out, map[string]interface{}{
				"role":         "tool",
				"tool_call_id": m.ToolCallID,
				"content":      m.Content,
			})
		}
	}
	return out
}

func openAIUseMaxCompletionTokens(cfg Config) bool {
	if cfg.Provider != "openai" {
		return false
	}
	m := strings.ToLower(strings.TrimSpace(cfg.Model))
	return strings.HasPrefix(m, "gpt-5") || strings.HasPrefix(m, "o1") || strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4")
}

func streamOpenAI(ctx context.Context, client *http.Client, cfg Config, system string, msgs []ChatMessage, tools []ToolSpec, cb StreamCallbacks) (*LLMResponse, error) {
	payload := map[string]interface{}{
		"model":    cfg.Model,
		"messages": openAIMessages(system, msgs),
		"stream":   true,
	}
	if cfg.MaxTokens > 0 {
		if openAIUseMaxCompletionTokens(cfg) {
			payload["max_completion_tokens"] = cfg.MaxTokens
		} else {
			payload["max_tokens"] = cfg.MaxTokens
		}
	}
	if effort := strings.ToLower(strings.TrimSpace(cfg.ReasoningEffort)); effort == ReasoningEffortLow || effort == ReasoningEffortMedium || effort == ReasoningEffortHigh || effort == ReasoningEffortMax {
		payload["reasoning_effort"] = effort
	}
	if len(tools) > 0 {
		ts := make([]map[string]interface{}, 0, len(tools))
		for _, t := range tools {
			params := t.Parameters
			if params == nil {
				params = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
			}
			ts = append(ts, map[string]interface{}{
				"type": "function",
				"function": map[string]interface{}{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  params,
				},
			})
		}
		payload["tools"] = ts
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIEndpoint(cfg.BaseURL), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	addAuthHeaders(req, cfg)

	resp, err := client.Do(req)
	if err != nil {
		return nil, friendlyTransportError(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := ioutil.ReadAll(io.LimitReader(resp.Body, 32*1024))
		return nil, errors.New(extractAPIError(errBody, resp.StatusCode))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") && !strings.Contains(ct, "event-stream") {
		raw, _ := ioutil.ReadAll(io.LimitReader(resp.Body, 16<<20))
		return parseOpenAINonStream(raw, cb)
	}

	res := &LLMResponse{}
	acc := map[int]*openAIToolAcc{}
	var content, reasoning strings.Builder

	err = forEachSSEData(resp.Body, func(data string) error {
		if data == "[DONE]" {
			return errSSEDone
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *Usage          `json:"usage"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			// 个别网关会发送非 JSON 的心跳/注释，忽略即可
			return nil
		}
		if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
			return errors.New("接口流式返回错误：" + extractAPIError([]byte(data), 0))
		}
		if chunk.Usage != nil {
			res.Usage = chunk.Usage
		}
		if len(chunk.Choices) == 0 {
			return nil
		}
		ch := chunk.Choices[0]
		d := ch.Delta
		if d.Content != "" {
			content.WriteString(d.Content)
			cb.delta(d.Content)
		}
		r := d.ReasoningContent
		if r == "" {
			r = d.Reasoning
		}
		if r != "" {
			reasoning.WriteString(r)
			cb.reasoning(r)
		}
		for _, td := range d.ToolCalls {
			a := acc[td.Index]
			if a == nil {
				a = &openAIToolAcc{}
				acc[td.Index] = a
			}
			if td.ID != "" {
				a.id = td.ID
			}
			if td.Function.Name != "" {
				if a.name == "" {
					a.name = td.Function.Name
				} else if !strings.HasSuffix(a.name, td.Function.Name) {
					a.name += td.Function.Name
				}
			}
			if td.Function.Arguments != "" {
				a.args.WriteString(td.Function.Arguments)
			}
		}
		if ch.FinishReason != nil && *ch.FinishReason != "" {
			res.FinishReason = *ch.FinishReason
		}
		return nil
	})
	if err != nil && !errors.Is(err, errSSEDone) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}

	res.Content = content.String()
	res.Reasoning = reasoning.String()
	res.ToolCalls = buildOpenAIToolCalls(acc)
	return res, nil
}

type openAIToolAcc struct {
	id   string
	name string
	args strings.Builder
}

// buildOpenAIToolCalls 把流式累积的工具调用按 index 排序并生成稳定 ID。
func buildOpenAIToolCalls(acc map[int]*openAIToolAcc) []ToolCall {
	idx := make([]int, 0, len(acc))
	for i := range acc {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	out := make([]ToolCall, 0, len(acc))
	for _, i := range idx {
		a := acc[i]
		if a == nil || a.name == "" {
			continue
		}
		id := a.id
		if id == "" {
			id = "call_" + randomHex(8)
		}
		args := strings.TrimSpace(a.args.String())
		if args == "" {
			args = "{}"
		}
		out = append(out, ToolCall{ID: id, Name: a.name, Arguments: args})
	}
	return out
}

var errSSEDone = errors.New("sse done")

func parseOpenAINonStream(raw []byte, cb StreamCallbacks) (*LLMResponse, error) {
	var full struct {
		Choices []struct {
			Message struct {
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ToolCalls        []struct {
					ID       string `json:"id"`
					Type     string `json:"type"`
					Function struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					} `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *Usage          `json:"usage"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(raw, &full); err != nil {
		return nil, fmt.Errorf("解析接口响应失败: %w", err)
	}
	if len(full.Error) > 0 && string(full.Error) != "null" {
		return nil, errors.New("接口返回错误：" + extractAPIError(raw, 0))
	}
	if len(full.Choices) == 0 {
		return nil, errors.New("接口返回了空响应（没有 choices）")
	}
	ch := full.Choices[0]
	res := &LLMResponse{
		Content:      ch.Message.Content,
		Reasoning:    ch.Message.ReasoningContent,
		FinishReason: ch.FinishReason,
		Usage:        full.Usage,
	}
	if res.Reasoning == "" {
		res.Reasoning = ch.Message.Reasoning
	}
	for _, tc := range ch.Message.ToolCalls {
		id := tc.ID
		if id == "" {
			id = "call_" + randomHex(8)
		}
		args := tc.Function.Arguments
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Name: tc.Function.Name, Arguments: args})
	}
	cb.delta(res.Content)
	cb.reasoning(res.Reasoning)
	return res, nil
}

// forEachSSEData 逐行读取 SSE 流中的 data 字段。
func forEachSSEData(r io.Reader, fn func(data string) error) error {
	br := bufio.NewReaderSize(r, 256*1024)
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(line, "data:") {
				data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if data != "" {
					if ferr := fn(data); ferr != nil {
						return ferr
					}
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}

func friendlyTransportError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		if ue.Timeout() {
			return fmt.Errorf("请求接口超时：%s（请检查网络/代理，或调大请求超时）", ue.URL)
		}
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "no such host"):
		return fmt.Errorf("无法解析接口域名，请检查网络连接或 Base URL：%v", err)
	case strings.Contains(lower, "connection refused"):
		return fmt.Errorf("连接被拒绝，请检查 Base URL 与网络/代理：%v", err)
	case strings.Contains(lower, "certificate"), strings.Contains(lower, "tls"), strings.Contains(lower, "x509"):
		return fmt.Errorf("TLS 证书校验失败（内网自签名网关可在高级设置里勾选“跳过 TLS 校验”）：%v", err)
	}
	return fmt.Errorf("请求接口失败：%v", err)
}

// ---------------------------------------------------------------------------
// Anthropic Messages 格式 (/v1/messages)
// ---------------------------------------------------------------------------

func anthropicMessages(msgs []ChatMessage) []map[string]interface{} {
	type roleMsg struct {
		role  string
		parts []map[string]interface{}
	}
	out := make([]*roleMsg, 0, len(msgs))
	add := func(role string, blocks ...map[string]interface{}) {
		if len(blocks) == 0 {
			return
		}
		if n := len(out); n > 0 && out[n-1].role == role {
			out[n-1].parts = append(out[n-1].parts, blocks...)
			return
		}
		out = append(out, &roleMsg{role: role, parts: blocks})
	}
	for _, m := range msgs {
		switch m.Role {
		case "user":
			text := m.Content + attachmentTextSuffix(m.Attachments)
			blocks := make([]map[string]interface{}, 0, len(m.Attachments)+1)
			if strings.TrimSpace(text) != "" {
				blocks = append(blocks, map[string]interface{}{"type": "text", "text": text})
			}
			for _, att := range m.Attachments {
				if att.Kind != "image" || len(att.Data) == 0 {
					continue
				}
				blocks = append(blocks, map[string]interface{}{
					"type": "image",
					"source": map[string]interface{}{
						"type":       "base64",
						"media_type": att.Mime,
						"data":       base64.StdEncoding.EncodeToString(att.Data),
					},
				})
			}
			if len(blocks) == 0 {
				continue
			}
			add("user", blocks...)
		case "assistant":
			blocks := make([]map[string]interface{}, 0, len(m.ToolCalls)+1)
			if strings.TrimSpace(m.Content) != "" {
				blocks = append(blocks, map[string]interface{}{"type": "text", "text": m.Content})
			}
			for _, tc := range m.ToolCalls {
				input := map[string]interface{}{}
				if raw := strings.TrimSpace(tc.Arguments); raw != "" {
					var parsed interface{}
					if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
						if obj, ok := parsed.(map[string]interface{}); ok {
							input = obj
						} else {
							input = map[string]interface{}{"value": parsed}
						}
					} else {
						input = map[string]interface{}{"_raw_arguments": raw}
					}
				}
				blocks = append(blocks, map[string]interface{}{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Name,
					"input": input,
				})
			}
			if len(blocks) == 0 {
				continue
			}
			add("assistant", blocks...)
		case "tool":
			content := m.Content
			if content == "" {
				content = "（无输出）"
			}
			add("user", map[string]interface{}{
				"type":        "tool_result",
				"tool_use_id": m.ToolCallID,
				"content":     content,
			})
		}
	}
	res := make([]map[string]interface{}, 0, len(out))
	for _, rm := range out {
		res = append(res, map[string]interface{}{"role": rm.role, "content": rm.parts})
	}
	return res
}

func anthropicThinkingBudget(effort string, maxTokens int) int {
	effort = strings.ToLower(strings.TrimSpace(effort))
	budget := 0
	switch effort {
	case ReasoningEffortLow:
		budget = 1024
	case ReasoningEffortMedium:
		budget = 4096
	case ReasoningEffortHigh:
		budget = 8192
	case ReasoningEffortMax:
		budget = 16384
	default:
		return 0
	}
	if maxTokens <= 1024 {
		return 0
	}
	if budget >= maxTokens {
		budget = maxTokens - 1
	}
	if budget < 1024 {
		return 0
	}
	return budget
}

func streamAnthropic(ctx context.Context, client *http.Client, cfg Config, system string, msgs []ChatMessage, tools []ToolSpec, cb StreamCallbacks) (*LLMResponse, error) {
	maxTokens := cfg.MaxTokens
	if maxTokens <= 0 {
		maxTokens = 8192
	}
	payload := map[string]interface{}{
		"model":      cfg.Model,
		"max_tokens": maxTokens,
		"messages":   anthropicMessages(msgs),
		"stream":     true,
	}
	if system != "" {
		payload["system"] = system
	}
	if budget := anthropicThinkingBudget(cfg.ReasoningEffort, maxTokens); budget > 0 {
		payload["thinking"] = map[string]interface{}{
			"type":          "enabled",
			"budget_tokens": budget,
		}
	}
	if len(tools) > 0 {
		ts := make([]map[string]interface{}, 0, len(tools))
		for _, t := range tools {
			params := t.Parameters
			if params == nil {
				params = map[string]interface{}{"type": "object", "properties": map[string]interface{}{}}
			}
			ts = append(ts, map[string]interface{}{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": params,
			})
		}
		payload["tools"] = ts
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicEndpoint(cfg.BaseURL), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	addAuthHeaders(req, cfg)

	resp, err := client.Do(req)
	if err != nil {
		return nil, friendlyTransportError(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		errBody, _ := ioutil.ReadAll(io.LimitReader(resp.Body, 32*1024))
		return nil, errors.New(extractAPIError(errBody, resp.StatusCode))
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "application/json") && !strings.Contains(ct, "event-stream") {
		raw, _ := ioutil.ReadAll(io.LimitReader(resp.Body, 16<<20))
		return parseAnthropicNonStream(raw, cb)
	}

	type block struct {
		typ      string
		id       string
		name     string
		args     strings.Builder
		text     strings.Builder
		thinking strings.Builder
	}
	blocks := map[int]*block{}
	res := &LLMResponse{}
	var usage *Usage

	err = forEachSSEData(resp.Body, func(data string) error {
		var ev struct {
			Type         string `json:"type"`
			Index        int    `json:"index"`
			ContentBlock struct {
				Type     string          `json:"type"`
				ID       string          `json:"id"`
				Name     string          `json:"name"`
				Text     string          `json:"text"`
				Thinking string          `json:"thinking"`
				Input    json.RawMessage `json:"input"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				StopReason  string `json:"stop_reason"`
			} `json:"delta"`
			Error *struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"error"`
			Usage *struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Message *struct {
				Usage *struct {
					InputTokens  int `json:"input_tokens"`
					OutputTokens int `json:"output_tokens"`
				} `json:"usage"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil
		}
		switch ev.Type {
		case "message_start":
			if ev.Message != nil && ev.Message.Usage != nil {
				usage = &Usage{
					PromptTokens:     ev.Message.Usage.InputTokens,
					CompletionTokens: ev.Message.Usage.OutputTokens,
				}
			}
		case "content_block_start":
			b := &block{
				typ:  ev.ContentBlock.Type,
				id:   ev.ContentBlock.ID,
				name: ev.ContentBlock.Name,
			}
			switch ev.ContentBlock.Type {
			case "text":
				if ev.ContentBlock.Text != "" {
					b.text.WriteString(ev.ContentBlock.Text)
					cb.delta(ev.ContentBlock.Text)
				}
			case "thinking":
				if ev.ContentBlock.Thinking != "" {
					b.thinking.WriteString(ev.ContentBlock.Thinking)
					cb.reasoning(ev.ContentBlock.Thinking)
				}
			case "tool_use":
				if len(ev.ContentBlock.Input) > 0 && string(ev.ContentBlock.Input) != "null" && string(ev.ContentBlock.Input) != "{}" {
					b.args.Write(ev.ContentBlock.Input)
				}
			}
			blocks[ev.Index] = b
		case "content_block_delta":
			b := blocks[ev.Index]
			if b == nil {
				b = &block{typ: "text"}
				blocks[ev.Index] = b
			}
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					b.text.WriteString(ev.Delta.Text)
					cb.delta(ev.Delta.Text)
				}
			case "thinking_delta":
				if ev.Delta.Thinking != "" {
					b.thinking.WriteString(ev.Delta.Thinking)
					cb.reasoning(ev.Delta.Thinking)
				}
			case "input_json_delta":
				b.args.WriteString(ev.Delta.PartialJSON)
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				res.FinishReason = ev.Delta.StopReason
			}
			if ev.Usage != nil {
				if usage == nil {
					usage = &Usage{}
				}
				if ev.Usage.OutputTokens > 0 {
					usage.CompletionTokens = ev.Usage.OutputTokens
				}
				if ev.Usage.InputTokens > 0 {
					usage.PromptTokens = ev.Usage.InputTokens
				}
			}
		case "error":
			if ev.Error != nil {
				return fmt.Errorf("接口流式返回错误：%s（%s）", ev.Error.Message, ev.Error.Type)
			}
			return errors.New("接口流式返回未知错误")
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}

	idx := make([]int, 0, len(blocks))
	for i := range blocks {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	var content, reasoning strings.Builder
	for _, i := range idx {
		b := blocks[i]
		switch b.typ {
		case "text":
			content.WriteString(b.text.String())
		case "thinking":
			reasoning.WriteString(b.thinking.String())
		case "tool_use":
			args := strings.TrimSpace(b.args.String())
			if args == "" {
				args = "{}"
			}
			id := b.id
			if id == "" {
				id = "call_" + randomHex(8)
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Name: b.name, Arguments: args})
		}
	}
	res.Content = content.String()
	res.Reasoning = reasoning.String()
	res.Usage = usage
	return res, nil
}

func parseAnthropicNonStream(raw []byte, cb StreamCallbacks) (*LLMResponse, error) {
	var full struct {
		Content []struct {
			Type     string          `json:"type"`
			Text     string          `json:"text"`
			Thinking string          `json:"thinking"`
			ID       string          `json:"id"`
			Name     string          `json:"name"`
			Input    json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      *struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
		Error *struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &full); err != nil {
		return nil, fmt.Errorf("解析接口响应失败: %w", err)
	}
	if full.Error != nil {
		return nil, fmt.Errorf("接口返回错误：%s（%s）", full.Error.Message, full.Error.Type)
	}
	res := &LLMResponse{FinishReason: full.StopReason}
	var content, reasoning strings.Builder
	for _, b := range full.Content {
		switch b.Type {
		case "text":
			content.WriteString(b.Text)
		case "thinking":
			reasoning.WriteString(b.Thinking)
		case "tool_use":
			args := "{}"
			if len(b.Input) > 0 && string(bytes.TrimSpace(b.Input)) != "null" {
				args = string(bytes.TrimSpace(b.Input))
			}
			id := b.ID
			if id == "" {
				id = "call_" + randomHex(8)
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Name: b.Name, Arguments: args})
		}
	}
	res.Content = content.String()
	res.Reasoning = reasoning.String()
	if full.Usage != nil {
		res.Usage = &Usage{PromptTokens: full.Usage.InputTokens, CompletionTokens: full.Usage.OutputTokens}
	}
	cb.delta(res.Content)
	cb.reasoning(res.Reasoning)
	return res, nil
}

// ---------------------------------------------------------------------------
// 连接测试与模型列表
// ---------------------------------------------------------------------------

// TestConnection 发送一条极短的对话请求，验证地址、Key、模型是否可用。
func TestConnection(cfg Config) (reply string, latencyMs int64, err error) {
	cfg.normalize()
	if err := cfg.validateForChat(); err != nil {
		return "", 0, err
	}
	timeout := time.Duration(cfg.RequestTimeoutSec) * time.Second
	if timeout < 10*time.Second {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	start := time.Now()
	var sb strings.Builder
	resp, err := StreamChat(ctx, cfg, "你是一个连通性测试助手。", []ChatMessage{{Role: "user", Content: "请只回复：OK"}}, nil, StreamCallbacks{
		OnDelta: func(s string) { sb.WriteString(s) },
	})
	if err != nil {
		return "", durationMillis(time.Since(start)), err
	}
	latencyMs = durationMillis(time.Since(start))
	text := strings.TrimSpace(resp.Content)
	if text == "" {
		text = "(模型返回了空内容)"
	}
	runes := []rune(text)
	if len(runes) > 80 {
		text = string(runes[:80]) + "…"
	}
	return text, latencyMs, nil
}

// FetchModels 调用 /models 接口拉取可用模型 ID 列表（尽力而为，失败不影响手动填写）。
func FetchModels(cfg Config) ([]string, error) {
	cfg.normalize()
	if cfg.BaseURL == "" {
		return nil, errors.New("请先填写 API 地址")
	}
	client, err := httpClientFor(cfg)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, modelsEndpoint(cfg), nil)
	if err != nil {
		return nil, err
	}
	addAuthHeaders(req, cfg)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, friendlyTransportError(ctx, err)
	}
	defer resp.Body.Close()
	body, _ := ioutil.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(extractAPIError(body, resp.StatusCode))
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("解析模型列表失败: %w", err)
	}
	seen := map[string]bool{}
	out := make([]string, 0)
	for _, m := range parsed.Data {
		if m.ID != "" && !seen[m.ID] {
			seen[m.ID] = true
			out = append(out, m.ID)
		}
	}
	for _, m := range parsed.Models {
		id := m.ID
		if id == "" {
			id = m.Name
		}
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil, errors.New("接口未返回任何模型，请手动填写模型名称")
	}
	return out, nil
}
