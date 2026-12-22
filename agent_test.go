package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------------------------------------------------------------------------
// Mock LLM 服务（同时支持 OpenAI 兼容与 Anthropic 两种流式格式）
// ---------------------------------------------------------------------------

type mockResponse struct {
	Content   string
	Reasoning string
	ToolName  string
	ToolArgs  string
	ToolID    string
}

type mockReqRecord struct {
	Path    string
	Headers http.Header
	Body    map[string]interface{}
}

type mockLLM struct {
	mu        sync.Mutex
	format    string
	responses []mockResponse
	idx       int
	requests  []mockReqRecord
	srv       *httptest.Server
}

func newMockLLM(t *testing.T, format string, responses []mockResponse) *mockLLM {
	t.Helper()
	m := &mockLLM{format: format, responses: responses}
	m.srv = httptest.NewServer(http.HandlerFunc(m.handle))
	registerTestCleanup(m.srv.Close)
	return m
}

func (m *mockLLM) URL() string { return m.srv.URL }

func (m *mockLLM) Requests() []mockReqRecord {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]mockReqRecord, len(m.requests))
	copy(out, m.requests)
	return out
}

func (m *mockLLM) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := ioutil.ReadAll(r.Body)
	var parsed map[string]interface{}
	_ = json.Unmarshal(body, &parsed)
	m.mu.Lock()
	m.requests = append(m.requests, mockReqRecord{Path: r.URL.Path, Headers: r.Header.Clone(), Body: parsed})
	idx := m.idx
	if idx >= len(m.responses) {
		idx = len(m.responses) - 1
	}
	m.idx++
	resp := m.responses[idx]
	m.mu.Unlock()
	if m.format == FormatAnthropic {
		m.writeAnthropic(w, resp)
	} else {
		m.writeOpenAI(w, resp)
	}
}

func (m *mockLLM) writeOpenAI(w http.ResponseWriter, resp mockResponse) {
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	send := func(v interface{}) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		fl.Flush()
	}
	if resp.Reasoning != "" {
		send(map[string]interface{}{"choices": []interface{}{map[string]interface{}{"delta": map[string]interface{}{"reasoning_content": resp.Reasoning}}}})
	}
	if resp.Content != "" {
		runes := []rune(resp.Content)
		mid := len(runes) / 2
		send(map[string]interface{}{"choices": []interface{}{map[string]interface{}{"delta": map[string]interface{}{"content": string(runes[:mid])}}}})
		if mid < len(runes) {
			send(map[string]interface{}{"choices": []interface{}{map[string]interface{}{"delta": map[string]interface{}{"content": string(runes[mid:])}}}})
		}
	}
	if resp.ToolName != "" {
		id := resp.ToolID
		if id == "" {
			id = "call_mock_1"
		}
		send(map[string]interface{}{"choices": []interface{}{map[string]interface{}{
			"delta": map[string]interface{}{"tool_calls": []interface{}{map[string]interface{}{
				"index": 0, "id": id, "type": "function",
				"function": map[string]interface{}{"name": resp.ToolName, "arguments": resp.ToolArgs},
			}}},
		}}})
		send(map[string]interface{}{"choices": []interface{}{map[string]interface{}{"delta": map[string]interface{}{}, "finish_reason": "tool_calls"}}})
	} else {
		send(map[string]interface{}{"choices": []interface{}{map[string]interface{}{"delta": map[string]interface{}{}, "finish_reason": "stop"}}})
	}
	fmt.Fprint(w, "data: [DONE]\n\n")
	fl.Flush()
}

func (m *mockLLM) writeAnthropic(w http.ResponseWriter, resp mockResponse) {
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	send := func(evType string, payload map[string]interface{}) {
		payload["type"] = evType
		b, _ := json.Marshal(payload)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evType, b)
		fl.Flush()
	}
	send("message_start", map[string]interface{}{"message": map[string]interface{}{"usage": map[string]interface{}{"input_tokens": 10, "output_tokens": 1}}})
	idx := 0
	if resp.Content != "" {
		send("content_block_start", map[string]interface{}{"index": idx, "content_block": map[string]interface{}{"type": "text", "text": ""}})
		send("content_block_delta", map[string]interface{}{"index": idx, "delta": map[string]interface{}{"type": "text_delta", "text": resp.Content}})
		send("content_block_stop", map[string]interface{}{"index": idx})
		idx++
	}
	stopReason := "end_turn"
	if resp.ToolName != "" {
		id := resp.ToolID
		if id == "" {
			id = "toolu_mock_1"
		}
		send("content_block_start", map[string]interface{}{"index": idx, "content_block": map[string]interface{}{"type": "tool_use", "id": id, "name": resp.ToolName, "input": map[string]interface{}{}}})
		send("content_block_delta", map[string]interface{}{"index": idx, "delta": map[string]interface{}{"type": "input_json_delta", "partial_json": resp.ToolArgs}})
		send("content_block_stop", map[string]interface{}{"index": idx})
		stopReason = "tool_use"
	}
	send("message_delta", map[string]interface{}{"delta": map[string]interface{}{"stop_reason": stopReason}, "usage": map[string]interface{}{"output_tokens": 5}})
	send("message_stop", map[string]interface{}{})
}

// ---------------------------------------------------------------------------
// 测试辅助
// ---------------------------------------------------------------------------

func setupTestApp(t *testing.T, mode, llmURL, format string) (*App, *httptest.Server) {
	t.Helper()
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatalf("NewApp: %v", err)
	}
	cfg := Config{
		Provider:          "custom",
		APIFmt:            format,
		BaseURL:           llmURL + "/v1",
		Model:             "mock-model",
		APIKey:            "sk-test",
		PermissionMode:    mode,
		MaxToolRounds:     8,
		RequestTimeoutSec: 30,
		ShellTimeoutSec:   15,
		MaxOutputChars:    8000,
		ContextCharBudget: 60000,
		MaxTokens:         2048,
	}
	if format == FormatAnthropic {
		cfg.BaseURL = llmURL
	}
	if _, err := app.setConfig(cfg); err != nil {
		t.Fatalf("setConfig: %v", err)
	}
	ts := httptest.NewServer(app.routes())
	registerTestCleanup(ts.Close)
	return app, ts
}

type sseEventRec struct {
	Name string
	Data map[string]interface{}
}

func runChatSSE(t *testing.T, baseURL string, reqBody map[string]interface{}, onEvent func(sseEventRec)) []sseEventRec {
	t.Helper()
	payload, _ := json.Marshal(reqBody)
	client := &http.Client{Timeout: 25 * time.Second}
	req, err := http.NewRequest(http.MethodPost, baseURL+"/api/chat", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("chat request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := ioutil.ReadAll(resp.Body)
		t.Fatalf("chat status %d: %s", resp.StatusCode, b)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	var events []sseEventRec
	var evName string
	var dataLines []string
	dispatch := func() {
		if len(dataLines) == 0 {
			evName = ""
			return
		}
		var data map[string]interface{}
		if err := json.Unmarshal([]byte(strings.Join(dataLines, "\n")), &data); err != nil {
			t.Fatalf("invalid SSE data: %v (%v)", err, dataLines)
		}
		rec := sseEventRec{Name: evName, Data: data}
		events = append(events, rec)
		if onEvent != nil {
			onEvent(rec)
		}
		evName = ""
		dataLines = nil
	}
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			dispatch()
			continue
		}
		if strings.HasPrefix(line, "event:") {
			evName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	dispatch()
	if err := sc.Err(); err != nil {
		t.Fatalf("read SSE: %v", err)
	}
	return events
}

func postJSON(t *testing.T, url string, body interface{}, out interface{}) int {
	t.Helper()
	payload, _ := json.Marshal(body)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("POST %s: %v", url, err)
	}
	defer resp.Body.Close()
	data, _ := ioutil.ReadAll(resp.Body)
	if out != nil && len(data) > 0 {
		_ = json.Unmarshal(data, out)
	}
	return resp.StatusCode
}

func findEvents(events []sseEventRec, name string) []sseEventRec {
	var out []sseEventRec
	for _, e := range events {
		if e.Name == name {
			out = append(out, e)
		}
	}
	return out
}

func mustSessionID(t *testing.T, events []sseEventRec) string {
	t.Helper()
	sess := findEvents(events, "session")
	if len(sess) != 1 {
		t.Fatalf("expected 1 session event, got %d", len(sess))
	}
	id, _ := sess[0].Data["sessionId"].(string)
	if id == "" {
		t.Fatal("empty session id")
	}
	return id
}

func lastAssistantContent(t *testing.T, events []sseEventRec) string {
	t.Helper()
	done := findEvents(events, "assistant_done")
	if len(done) == 0 {
		t.Fatal("no assistant_done event")
	}
	msg, _ := done[len(done)-1].Data["message"].(map[string]interface{})
	content, _ := msg["content"].(string)
	return content
}

// ---------------------------------------------------------------------------
// 端到端测试
// ---------------------------------------------------------------------------

func TestChatAutoModeReadOnlyShell(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"echo hello-usb-agent"}`},
		{Content: "排查完成：**一切正常**。"},
	})
	app, ts := setupTestApp(t, ModeAuto, mock.URL(), FormatOpenAI)

	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "测试一下自动模式"}, nil)
	sessionID := mustSessionID(t, events)

	if len(findEvents(events, "confirm_request")) != 0 {
		t.Error("auto mode should not ask to confirm a read-only shell command")
	}
	results := findEvents(events, "tool_result")
	if len(results) != 1 {
		t.Fatalf("expected 1 tool_result, got %d", len(results))
	}
	if ok, _ := results[0].Data["ok"].(bool); !ok {
		t.Errorf("tool should succeed: %+v", results[0].Data)
	}
	out, _ := results[0].Data["output"].(string)
	if !strings.Contains(out, "hello-usb-agent") || !strings.Contains(out, "退出码: 0") {
		t.Errorf("unexpected tool output: %q", out)
	}
	if got := lastAssistantContent(t, events); !strings.Contains(got, "一切正常") {
		t.Errorf("final assistant content = %q", got)
	}
	if len(findEvents(events, "done")) != 1 {
		t.Error("missing done event")
	}

	// 会话落盘
	s, err := app.loadSession(sessionID)
	if err != nil {
		t.Fatalf("loadSession: %v", err)
	}
	roles := make([]string, 0, len(s.Messages))
	for _, m := range s.Messages {
		roles = append(roles, m.Role)
	}
	wantRoles := []string{"user", "assistant", "tool", "assistant"}
	if strings.Join(roles, ",") != strings.Join(wantRoles, ",") {
		t.Fatalf("session roles = %v, want %v", roles, wantRoles)
	}
	if !strings.Contains(s.Messages[2].Content, "hello-usb-agent") {
		t.Errorf("persisted tool message = %q", s.Messages[2].Content)
	}

	// 审计日志
	audit, err := ioutil.ReadFile(app.auditPath())
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	if !strings.Contains(string(audit), `"tool":"run_shell"`) || !strings.Contains(string(audit), `"decision":"allowed"`) {
		t.Errorf("audit log missing allowed run_shell: %s", audit)
	}

	// 发给模型的请求：第一轮带工具声明与系统提示，第二轮把工具结果带回
	reqs := mock.Requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 LLM requests, got %d", len(reqs))
	}
	if reqs[0].Path != "/v1/chat/completions" {
		t.Errorf("path = %q", reqs[0].Path)
	}
	if _, ok := reqs[0].Body["tools"]; !ok {
		t.Error("first request missing tools")
	}
	msgs, _ := reqs[1].Body["messages"].([]interface{})
	if len(msgs) < 3 {
		t.Fatalf("second request messages too short: %d", len(msgs))
	}
	firstMsg, _ := msgs[0].(map[string]interface{})
	if firstMsg["role"] != "system" {
		t.Errorf("first message role = %v", firstMsg["role"])
	}
	lastMsg, _ := msgs[len(msgs)-1].(map[string]interface{})
	if lastMsg["role"] != "tool" || !strings.Contains(fmt.Sprint(lastMsg["content"]), "hello-usb-agent") {
		t.Errorf("last message should be tool result: %+v", lastMsg)
	}
}

func TestChatAskConfirmDeny(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"echo should-not-run-deny"}`},
		{Content: "好的，已取消。"},
	})
	app, ts := setupTestApp(t, ModeAsk, mock.URL(), FormatOpenAI)

	var confirmCount int
	var resolvedApproved interface{}
	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "执行一个命令"}, func(ev sseEventRec) {
		switch ev.Name {
		case "confirm_request":
			confirmCount++
			id, _ := ev.Data["confirmId"].(string)
			if id == "" {
				t.Errorf("missing confirmId")
				return
			}
			if !strings.Contains(fmt.Sprint(ev.Data["details"]), "should-not-run-deny") {
				t.Errorf("confirm details missing command: %v", ev.Data["details"])
			}
			var out map[string]interface{}
			code := postJSON(t, ts.URL+"/api/confirm", map[string]interface{}{"id": id, "approved": false}, &out)
			if code != 200 {
				t.Errorf("confirm POST status = %d", code)
			}
		case "confirm_resolved":
			resolvedApproved = ev.Data["approved"]
		}
	})
	if confirmCount != 1 {
		t.Fatalf("expected 1 confirm_request, got %d", confirmCount)
	}
	if resolvedApproved != false {
		t.Errorf("confirm_resolved approved = %v", resolvedApproved)
	}
	results := findEvents(events, "tool_result")
	if len(results) != 1 {
		t.Fatalf("expected 1 tool_result, got %d", len(results))
	}
	if denied, _ := results[0].Data["denied"].(bool); !denied {
		t.Errorf("expected denied tool result: %+v", results[0].Data)
	}
	if ok, _ := results[0].Data["ok"].(bool); ok {
		t.Errorf("denied tool result should not be ok")
	}
	if out, _ := results[0].Data["output"].(string); !strings.Contains(out, "用户拒绝") {
		t.Errorf("unexpected denial output: %q", out)
	}
	if got := lastAssistantContent(t, events); !strings.Contains(got, "取消") {
		t.Errorf("final content = %q", got)
	}
	audit, _ := ioutil.ReadFile(app.auditPath())
	if !strings.Contains(string(audit), `"decision":"denied"`) {
		t.Errorf("audit missing denied: %s", audit)
	}
}

func TestChatAskConfirmApprove(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"echo confirm-approve-ok"}`},
		{Content: "命令已执行。"},
	})
	app, ts := setupTestApp(t, ModeAsk, mock.URL(), FormatOpenAI)

	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "执行 echo"}, func(ev sseEventRec) {
		if ev.Name == "confirm_request" {
			id, _ := ev.Data["confirmId"].(string)
			postJSON(t, ts.URL+"/api/confirm", map[string]interface{}{"id": id, "approved": true}, nil)
		}
	})
	results := findEvents(events, "tool_result")
	if len(results) != 1 {
		t.Fatalf("expected 1 tool_result, got %d", len(results))
	}
	if ok, _ := results[0].Data["ok"].(bool); !ok {
		t.Fatalf("expected ok result: %+v", results[0].Data)
	}
	out, _ := results[0].Data["output"].(string)
	if !strings.Contains(out, "confirm-approve-ok") {
		t.Errorf("output = %q", out)
	}
	audit, _ := ioutil.ReadFile(app.auditPath())
	if !strings.Contains(string(audit), `"decision":"approved"`) {
		t.Errorf("audit missing approved: %s", audit)
	}
}

func TestChatCatastrophicBlockedInFullMode(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"rm -rf /"}`},
		{Content: "该命令已被安全机制拦截。"},
	})
	app, ts := setupTestApp(t, ModeFull, mock.URL(), FormatOpenAI)

	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "删除根目录"}, nil)
	if len(findEvents(events, "confirm_request")) != 0 {
		t.Error("catastrophic command should be blocked without a confirm dialog")
	}
	results := findEvents(events, "tool_result")
	if len(results) != 1 {
		t.Fatalf("expected 1 tool_result, got %d", len(results))
	}
	if denied, _ := results[0].Data["denied"].(bool); !denied {
		t.Errorf("expected denied: %+v", results[0].Data)
	}
	out, _ := results[0].Data["output"].(string)
	if !strings.Contains(out, "已强制拦截") {
		t.Errorf("output = %q", out)
	}
	audit, _ := ioutil.ReadFile(app.auditPath())
	if !strings.Contains(string(audit), `"decision":"blocked"`) {
		t.Errorf("audit missing blocked: %s", audit)
	}
}

func TestChatReadonlyDeniesWriteAndMutatingShell(t *testing.T) {
	tmp := testTempDir(t)
	target := tmp + "/readonly-should-not-exist.txt"
	args, _ := json.Marshal(map[string]interface{}{"path": target, "content": "hello"})
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "write_file", ToolArgs: string(args)},
		{ToolName: "run_shell", ToolArgs: `{"command":"touch ` + tmp + `/shell-should-not-exist"}`},
		{Content: "只读模式下无法修改系统。"},
	})
	_, ts := setupTestApp(t, ModeReadonly, mock.URL(), FormatOpenAI)

	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "尝试修改"}, nil)
	if len(findEvents(events, "confirm_request")) != 0 {
		t.Error("readonly mode should deny directly without confirm")
	}
	results := findEvents(events, "tool_result")
	if len(results) != 2 {
		t.Fatalf("expected 2 tool_results, got %d", len(results))
	}
	for i, r := range results {
		if denied, _ := r.Data["denied"].(bool); !denied {
			t.Errorf("result[%d] should be denied: %+v", i, r.Data)
		}
		ok, _ := r.Data["ok"].(bool)
		out, _ := r.Data["output"].(string)
		if ok || !strings.Contains(out, "权限拒绝") {
			t.Errorf("result[%d] unexpected: ok=%v out=%q", i, ok, out)
		}
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("write_file should not have created %s", target)
	}
	if _, err := os.Stat(tmp + "/shell-should-not-exist"); !os.IsNotExist(err) {
		t.Errorf("mutating shell should not have run")
	}
}

func TestChatAnthropicEndToEnd(t *testing.T) {
	mock := newMockLLM(t, FormatAnthropic, []mockResponse{
		{ToolName: "get_system_info", ToolArgs: `{}`, ToolID: "toolu_test_1"},
		{Content: "系统信息已获取完毕。"},
	})
	_, ts := setupTestApp(t, ModeAuto, mock.URL(), FormatAnthropic)

	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "查看系统信息"}, nil)
	results := findEvents(events, "tool_result")
	if len(results) != 1 {
		t.Fatalf("expected 1 tool result, got %d", len(results))
	}
	if ok, _ := results[0].Data["ok"].(bool); !ok {
		t.Fatalf("tool result not ok: %+v", results[0].Data)
	}
	out, _ := results[0].Data["output"].(string)
	if !strings.Contains(out, "主机名") || !strings.Contains(out, "内核版本") {
		t.Errorf("get_system_info output unexpected: %q", truncateUTF8Bytes(out, 300))
	}
	if got := lastAssistantContent(t, events); !strings.Contains(got, "系统信息已获取完毕") {
		t.Errorf("final content = %q", got)
	}

	reqs := mock.Requests()
	if len(reqs) != 2 {
		t.Fatalf("expected 2 anthropic requests, got %d", len(reqs))
	}
	if reqs[0].Path != "/v1/messages" {
		t.Errorf("path = %q", reqs[0].Path)
	}
	if reqs[0].Headers.Get("x-api-key") != "sk-test" || reqs[0].Headers.Get("anthropic-version") != "2023-06-01" {
		t.Errorf("anthropic headers wrong: %v", reqs[0].Headers)
	}
	if _, ok := reqs[0].Body["system"]; !ok {
		t.Error("anthropic request missing system")
	}
	// 第二轮应包含 assistant tool_use 与 user tool_result
	msgs, _ := reqs[1].Body["messages"].([]interface{})
	foundToolResult := false
	for _, mi := range msgs {
		m, _ := mi.(map[string]interface{})
		blocks, _ := m["content"].([]interface{})
		for _, bi := range blocks {
			b, _ := bi.(map[string]interface{})
			if b["type"] == "tool_result" && b["tool_use_id"] == "toolu_test_1" {
				foundToolResult = true
			}
		}
	}
	if !foundToolResult {
		t.Errorf("second anthropic request missing tool_result for toolu_test_1: %v", msgs)
	}
}

func TestPrepareMessagesSanitizes(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "tool", ToolCallID: "orphan", Content: "orphan result"},
		{Role: "user", Content: "你好"},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "c1", Name: "run_shell", Arguments: `{"command":"ls"}`}, {ID: "c2", Name: "get_system_info", Arguments: ""}}},
		{Role: "tool", ToolCallID: "c1", Content: "file1"},
		// c2 缺失结果
		{Role: "assistant", Content: "  "},
		{Role: "assistant", Content: "完成"},
	}
	out := prepareMessages(msgs)
	if len(out) != 5 {
		t.Fatalf("len = %d: %+v", len(out), out)
	}
	if out[0].Role != "user" || out[1].Role != "assistant" || len(out[1].ToolCalls) != 2 {
		t.Fatalf("unexpected prefix: %+v", out[:2])
	}
	if out[2].Role != "tool" || out[2].ToolCallID != "c1" {
		t.Errorf("out[2] = %+v", out[2])
	}
	if out[3].Role != "tool" || out[3].ToolCallID != "c2" || !strings.Contains(out[3].Content, "中断") {
		t.Errorf("missing synthetic result for c2: %+v", out[3])
	}
	if out[4].Role != "assistant" || out[4].Content != "完成" {
		t.Errorf("out[4] = %+v", out[4])
	}
	if out[1].ToolCalls[1].Arguments != "{}" {
		t.Errorf("empty arguments should default to {}: %+v", out[1].ToolCalls[1])
	}
}

func TestTrimMessages(t *testing.T) {
	mk := func(role, content string) ChatMessage { return ChatMessage{Role: role, Content: content} }
	msgs := []ChatMessage{
		mk("user", strings.Repeat("a", 1000)),
		mk("assistant", strings.Repeat("b", 1000)),
		mk("user", strings.Repeat("c", 1000)),
		mk("assistant", strings.Repeat("d", 1000)),
		mk("user", "最后的问题"),
		mk("assistant", "最后的回答"),
	}
	// 预算 1500：最后两轮合计超过预算，应只保留最后一轮完整 user..assistant
	out := trimMessages(msgs, 1500)
	if out[0].Role != "user" || out[0].Content != "最后的问题" {
		t.Fatalf("unexpected start: %+v", out[0])
	}
	if len(out) != 2 {
		t.Errorf("len = %d", len(out))
	}
	// 预算足够时返回全部
	all := trimMessages(msgs, 100000)
	if len(all) != len(msgs) {
		t.Errorf("expected all messages, got %d", len(all))
	}
}

func TestHTTPAPIAndStatic(t *testing.T) {
	_, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)

	resp, err := http.Get(ts.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := ioutil.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "U盘 AI 诊断助手") {
		t.Errorf("index page unexpected: status=%d", resp.StatusCode)
	}
	if !strings.Contains(string(body), "/app.js") || !strings.Contains(string(body), "/style.css") {
		t.Error("index page missing assets")
	}

	for _, asset := range []string{"/app.js", "/style.css"} {
		r, err := http.Get(ts.URL + asset)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Errorf("GET %s status = %d", asset, r.StatusCode)
		}
	}

	// 路径穿越返回 404
	r, err := http.Get(ts.URL + "/..%2f..%2fconfig.json")
	if err == nil {
		r.Body.Close()
		if r.StatusCode == 200 {
			t.Errorf("path traversal should not return 200")
		}
	}

	// providers
	r, _ = http.Get(ts.URL + "/api/providers")
	var provResp struct {
		Providers []ProviderPreset `json:"providers"`
	}
	_ = json.NewDecoder(r.Body).Decode(&provResp)
	r.Body.Close()
	ids := map[string]bool{}
	for _, p := range provResp.Providers {
		ids[p.ID] = true
	}
	for _, want := range []string{"deepseek", "glm", "kimi", "qwen", "openai", "grok", "anthropic", "custom", "ollama"} {
		if !ids[want] {
			t.Errorf("missing provider preset %q", want)
		}
	}

	// mode 切换与持久化
	code := postJSON(t, ts.URL+"/api/mode", map[string]interface{}{"mode": "auto"}, nil)
	if code != 200 {
		t.Errorf("mode switch status = %d", code)
	}
	r, _ = http.Get(ts.URL + "/api/config")
	var cfgResp struct {
		Config Config                 `json:"config"`
		Meta   map[string]interface{} `json:"meta"`
	}
	_ = json.NewDecoder(r.Body).Decode(&cfgResp)
	r.Body.Close()
	if cfgResp.Config.PermissionMode != "auto" {
		t.Errorf("mode not persisted: %q", cfgResp.Config.PermissionMode)
	}
	if cfgResp.Meta["home"] == "" || cfgResp.Meta["version"] != "test" {
		t.Errorf("meta unexpected: %+v", cfgResp.Meta)
	}

	// 非法模式
	if code := postJSON(t, ts.URL+"/api/mode", map[string]interface{}{"mode": "god"}, nil); code != 400 {
		t.Errorf("invalid mode status = %d, want 400", code)
	}

	// 主题切换、持久化与非法值校验
	if code := postJSON(t, ts.URL+"/api/theme", map[string]interface{}{"theme": "light"}, nil); code != 200 {
		t.Errorf("theme switch status = %d, want 200", code)
	}
	r, _ = http.Get(ts.URL + "/api/config")
	_ = json.NewDecoder(r.Body).Decode(&cfgResp)
	r.Body.Close()
	if cfgResp.Config.Theme != ThemeLight {
		t.Errorf("theme not persisted: %q", cfgResp.Config.Theme)
	}
	if code := postJSON(t, ts.URL+"/api/theme", map[string]interface{}{"theme": "neon"}, nil); code != 400 {
		t.Errorf("invalid theme status = %d, want 400", code)
	}
	if code := postJSON(t, ts.URL+"/api/theme", map[string]interface{}{"theme": "dark"}, nil); code != 200 {
		t.Errorf("theme reset status = %d, want 200", code)
	}

	// 主题前端资源
	for _, asset := range []string{"/theme-init.js"} {
		r, err := http.Get(ts.URL + asset)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			t.Errorf("GET %s status = %d", asset, r.StatusCode)
		}
	}
	// 空消息
	if code := postJSON(t, ts.URL+"/api/chat", map[string]interface{}{"message": "   "}, nil); code != 400 {
		t.Errorf("empty message status = %d, want 400", code)
	}
	// 非法配置
	if code := postJSON(t, ts.URL+"/api/config", map[string]interface{}{"baseUrl": "", "model": ""}, nil); code != 400 {
		t.Errorf("invalid config status = %d, want 400", code)
	}
}

func TestChatStopCancelsRun(t *testing.T) {
	gotReq := make(chan struct{}, 1)
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case gotReq <- struct{}{}:
		default:
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer hang.Close()
	app, ts := setupTestApp(t, ModeAsk, hang.URL, FormatOpenAI)

	stopped := false
	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "会被停止的任务"}, func(ev sseEventRec) {
		if ev.Name == "status" && !stopped {
			stopped = true
			postJSON(t, ts.URL+"/api/stop", map[string]interface{}{}, nil)
		}
	})
	errs := findEvents(events, "error")
	if len(errs) != 1 {
		t.Fatalf("expected 1 error event, got %d: %+v", len(errs), events)
	}
	if msg, _ := errs[0].Data["error"].(string); !strings.Contains(msg, "已停止") {
		t.Errorf("error event = %q", msg)
	}
	if len(findEvents(events, "done")) != 1 {
		t.Error("missing done event after stop")
	}
	if app.isRunning() {
		t.Error("app should not be running after stop")
	}
	// 停止后可以继续开启新任务
	probe, err := app.beginRun("probe", func() {})
	if err != nil {
		t.Errorf("beginRun after stop failed: %v", err)
	} else {
		app.endRun(probe)
	}
	select {
	case <-gotReq:
	default:
	}
}

func TestChatConflictWhileRunning(t *testing.T) {
	app, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)

	sess, err := app.newSession("same-session")
	if err != nil {
		t.Fatal(err)
	}
	// 模拟同一会话已有任务在运行
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	rs, err := app.beginRun(sess.ID, cancel)
	if err != nil {
		t.Fatal(err)
	}
	defer app.endRun(rs)

	code := postJSON(t, ts.URL+"/api/chat", map[string]interface{}{"sessionId": sess.ID, "message": "hi"}, nil)
	if code != 409 {
		t.Errorf("expected 409 for same running session, got %d", code)
	}
}
