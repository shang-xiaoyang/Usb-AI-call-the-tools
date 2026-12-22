package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestEndpoints(t *testing.T) {
	if got := openAIEndpoint("https://api.deepseek.com/v1/"); got != "https://api.deepseek.com/v1/chat/completions" {
		t.Errorf("openAIEndpoint = %q", got)
	}
	if got := openAIEndpoint("https://x.com/v4"); got != "https://x.com/v4/chat/completions" {
		t.Errorf("openAIEndpoint = %q", got)
	}
	if got := anthropicEndpoint("https://api.anthropic.com"); got != "https://api.anthropic.com/v1/messages" {
		t.Errorf("anthropicEndpoint = %q", got)
	}
	if got := anthropicEndpoint("https://api.deepseek.com/anthropic"); got != "https://api.deepseek.com/anthropic/v1/messages" {
		t.Errorf("anthropicEndpoint = %q", got)
	}
	if got := anthropicEndpoint("https://x.com/v1"); got != "https://x.com/v1/messages" {
		t.Errorf("anthropicEndpoint = %q", got)
	}
	cfg := Config{APIFmt: FormatOpenAI, BaseURL: "https://api.deepseek.com/v1"}
	if got := modelsEndpoint(cfg); got != "https://api.deepseek.com/v1/models" {
		t.Errorf("modelsEndpoint openai = %q", got)
	}
	cfg = Config{APIFmt: FormatAnthropic, BaseURL: "https://api.anthropic.com"}
	if got := modelsEndpoint(cfg); got != "https://api.anthropic.com/v1/models" {
		t.Errorf("modelsEndpoint anthropic = %q", got)
	}
}

func TestOpenAIStreamParse(t *testing.T) {
	var gotAuth, gotPath, gotModel string
	var reqBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		body, _ := ioutil.ReadAll(r.Body)
		_ = json.Unmarshal(body, &reqBody)
		gotModel, _ = reqBody["model"].(string)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		chunks := []string{
			`{"choices":[{"delta":{"reasoning_content":"先看看"}}]}`,
			`{"choices":[{"delta":{"content":"你好，"}}]}`,
			`{"choices":[{"delta":{"content":"世界"}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_abc","type":"function","function":{"name":"run_shell","arguments":"{\"command\":"}}]}}]}`,
			`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"uname -a\"}"}}]}}]}`,
			`{"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`,
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
			flusher.Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer srv.Close()

	cfg := Config{APIFmt: FormatOpenAI, BaseURL: srv.URL + "/v1", Model: "mock-model", APIKey: "sk-test", MaxTokens: 1024}
	var text, reasoning strings.Builder
	resp, err := StreamChat(context.Background(), cfg, "system-prompt", []ChatMessage{{Role: "user", Content: "hi"}}, []ToolSpec{
		{Name: "run_shell", Description: "run", Parameters: map[string]interface{}{"type": "object"}},
	}, StreamCallbacks{
		OnDelta:     func(s string) { text.WriteString(s) },
		OnReasoning: func(s string) { reasoning.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("StreamChat error: %v", err)
	}
	if gotPath != "/v1/chat/completions" {
		t.Errorf("path = %q", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("auth = %q", gotAuth)
	}
	if gotModel != "mock-model" {
		t.Errorf("model = %q", gotModel)
	}
	if _, ok := reqBody["tools"]; !ok {
		t.Errorf("tools not sent in request body")
	}
	if resp.Content != "你好，世界" || text.String() != "你好，世界" {
		t.Errorf("content = %q, streamed = %q", resp.Content, text.String())
	}
	if resp.Reasoning != "先看看" || reasoning.String() != "先看看" {
		t.Errorf("reasoning = %q", resp.Reasoning)
	}
	if resp.FinishReason != "tool_calls" {
		t.Errorf("finish = %q", resp.FinishReason)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	tc := resp.ToolCalls[0]
	if tc.ID != "call_abc" || tc.Name != "run_shell" || tc.Arguments != `{"command":"uname -a"}` {
		t.Errorf("tool call = %+v", tc)
	}
}

func TestOpenAIStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"Authentication Fails (invalid api key)","type":"authentication_error"}}`)
	}))
	defer srv.Close()
	cfg := Config{APIFmt: FormatOpenAI, BaseURL: srv.URL + "/v1", Model: "m", APIKey: "bad"}
	_, err := StreamChat(context.Background(), cfg, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "Authentication Fails") || !strings.Contains(err.Error(), "401") {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestOpenAINonStreamFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"not streamed","tool_calls":[{"id":"c1","type":"function","function":{"name":"get_system_info","arguments":""}}]},"finish_reason":"tool_calls"}],"usage":{"total_tokens":9}}`)
	}))
	defer srv.Close()
	cfg := Config{APIFmt: FormatOpenAI, BaseURL: srv.URL + "/v1", Model: "m"}
	var got string
	resp, err := StreamChat(context.Background(), cfg, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{OnDelta: func(s string) { got += s }})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "not streamed" || got != "not streamed" {
		t.Errorf("content = %q streamed=%q", resp.Content, got)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "get_system_info" || resp.ToolCalls[0].Arguments != "{}" {
		t.Errorf("tool calls = %+v", resp.ToolCalls)
	}
}

func TestAnthropicMessagesConversion(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "user", Content: "检查系统"},
		{Role: "assistant", Content: "我来看看", ToolCalls: []ToolCall{
			{ID: "call_1", Name: "get_system_info", Arguments: `{}`},
			{ID: "call_2", Name: "run_shell", Arguments: `{"command":"ls"}`},
		}},
		{Role: "tool", ToolCallID: "call_1", Name: "get_system_info", Content: "linux info"},
		{Role: "tool", ToolCallID: "call_2", Name: "run_shell", Content: "退出码: 0"},
		{Role: "assistant", Content: "结论如下"},
	}
	out := anthropicMessages(msgs)
	if len(out) != 4 {
		t.Fatalf("expected 4 messages, got %d: %+v", len(out), out)
	}
	if out[0]["role"] != "user" {
		t.Errorf("msg0 role = %v", out[0]["role"])
	}
	blocks := out[1]["content"].([]map[string]interface{})
	if len(blocks) != 3 || blocks[0]["type"] != "text" || blocks[1]["type"] != "tool_use" || blocks[2]["type"] != "tool_use" {
		t.Errorf("assistant blocks = %+v", blocks)
	}
	// 两个 tool 结果应合并为同一条 user 消息
	userBlocks := out[2]["content"].([]map[string]interface{})
	if out[2]["role"] != "user" || len(userBlocks) != 2 {
		t.Fatalf("tool results not merged: role=%v blocks=%+v", out[2]["role"], userBlocks)
	}
	if userBlocks[0]["type"] != "tool_result" || userBlocks[0]["tool_use_id"] != "call_1" {
		t.Errorf("tool_result[0] = %+v", userBlocks[0])
	}
	if userBlocks[1]["type"] != "tool_result" || userBlocks[1]["tool_use_id"] != "call_2" {
		t.Errorf("tool_result[1] = %+v", userBlocks[1])
	}
}

func TestAnthropicStreamParse(t *testing.T) {
	var gotPath, gotKey, gotVersion, gotBearer string
	var reqBody map[string]interface{}
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotBearer = r.Header.Get("Authorization")
		body, _ := ioutil.ReadAll(r.Body)
		_ = json.Unmarshal(body, &reqBody)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		events := []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":12,"output_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"思考中"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"好的"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"，马上查"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"toolu_01","name":"run_shell","input":{}}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"command\":"}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"uptime\"}"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":33}}`,
			`{"type":"message_stop"}`,
		}
		for _, e := range events {
			fmt.Fprintf(w, "event: x\ndata: %s\n\n", e)
			flusher.Flush()
		}
	}))
	defer srv.Close()

	cfg := Config{APIFmt: FormatAnthropic, BaseURL: srv.URL, Model: "claude-mock", APIKey: "ak-test", MaxTokens: 4096}
	var text, reasoning strings.Builder
	resp, err := StreamChat(context.Background(), cfg, "系统提示", []ChatMessage{{Role: "user", Content: "hi"}}, []ToolSpec{
		{Name: "run_shell", Description: "run", Parameters: map[string]interface{}{"type": "object"}},
	}, StreamCallbacks{
		OnDelta:     func(s string) { text.WriteString(s) },
		OnReasoning: func(s string) { reasoning.WriteString(s) },
	})
	if err != nil {
		t.Fatalf("StreamChat error: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if gotPath != "/v1/messages" {
		t.Errorf("path = %q", gotPath)
	}
	if gotKey != "ak-test" || gotBearer != "Bearer ak-test" || gotVersion != "2023-06-01" {
		t.Errorf("headers: key=%q bearer=%q version=%q", gotKey, gotBearer, gotVersion)
	}
	if reqBody["system"] != "系统提示" {
		t.Errorf("system = %v", reqBody["system"])
	}
	if reqBody["max_tokens"].(float64) != 4096 {
		t.Errorf("max_tokens = %v", reqBody["max_tokens"])
	}
	tools, ok := reqBody["tools"].([]interface{})
	if !ok || len(tools) != 1 {
		t.Fatalf("tools = %v", reqBody["tools"])
	}
	firstTool := tools[0].(map[string]interface{})
	if firstTool["name"] != "run_shell" || firstTool["input_schema"] == nil {
		t.Errorf("tool spec = %+v", firstTool)
	}
	if resp.Content != "好的，马上查" || text.String() != "好的，马上查" {
		t.Errorf("content = %q streamed = %q", resp.Content, text.String())
	}
	if resp.Reasoning != "思考中" || reasoning.String() != "思考中" {
		t.Errorf("reasoning = %q", resp.Reasoning)
	}
	if resp.FinishReason != "tool_use" {
		t.Errorf("finish = %q", resp.FinishReason)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	tc := resp.ToolCalls[0]
	if tc.ID != "toolu_01" || tc.Name != "run_shell" || tc.Arguments != `{"command":"uptime"}` {
		t.Errorf("tool call = %+v", tc)
	}
	if resp.Usage == nil || resp.Usage.PromptTokens != 12 || resp.Usage.CompletionTokens != 33 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestAnthropicNonStreamFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"content":[{"type":"text","text":"answer"},{"type":"tool_use","id":"t1","name":"get_logs","input":{"source":"dmesg"}}],"stop_reason":"tool_use","usage":{"input_tokens":3,"output_tokens":4}}`)
	}))
	defer srv.Close()
	cfg := Config{APIFmt: FormatAnthropic, BaseURL: srv.URL, Model: "m"}
	resp, err := StreamChat(context.Background(), cfg, "", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "answer" || len(resp.ToolCalls) != 1 {
		t.Fatalf("resp = %+v", resp)
	}
	if resp.ToolCalls[0].Name != "get_logs" || resp.ToolCalls[0].Arguments != `{"source":"dmesg"}` {
		t.Errorf("tool call = %+v", resp.ToolCalls[0])
	}
}

func TestFetchModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"model-b"},{"id":"model-a"}]}`)
	}))
	defer srv.Close()
	cfg := Config{APIFmt: FormatOpenAI, BaseURL: srv.URL + "/v1", Model: "x", APIKey: "k"}
	models, err := FetchModels(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0] != "model-a" || models[1] != "model-b" {
		t.Errorf("models = %v", models)
	}
}
