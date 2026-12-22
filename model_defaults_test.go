package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLookupModelDefaults(t *testing.T) {
	cases := []struct {
		provider string
		model    string
		ctx      int
		maxOut   int
	}{
		{"deepseek", "deepseek-chat", 128000, 8192},
		{"deepseek", "deepseek-reasoner", 128000, 65536},
		{"kimi", "moonshot-v1-8k", 8192, 4096},
		{"kimi", "moonshot-v1-128k-2025", 131072, 8192},
		{"anthropic", "claude-sonnet-4-5-20250929", 200000, 64000},
		{"openai", "gpt-5-mini", 400000, 65536},
		{"custom", "deepseek-chat", 128000, 8192}, // 跨服务商识别常见模型
		{"custom", "unknown-model", 128000, 8192},
		{"ollama", "qwen3:8b", 32768, 8192},
	}
	for _, tc := range cases {
		got := lookupModelDefaults(tc.provider, tc.model)
		if got.ContextWindow != tc.ctx || got.MaxOutputTokens != tc.maxOut {
			t.Errorf("%s/%s = %+v, want ctx=%d maxOut=%d", tc.provider, tc.model, got, tc.ctx, tc.maxOut)
		}
	}
}

func TestConfigModelDefaultsAndReasoningMode(t *testing.T) {
	base := Config{Provider: "deepseek", APIFmt: FormatOpenAI, BaseURL: "https://api.deepseek.com/v1"}
	cfg := base
	cfg.Model = "deepseek-reasoner"
	cfg.normalize()
	if cfg.ContextWindow != 128000 || cfg.MaxTokens != 65536 {
		t.Errorf("reasoner defaults = ctx %d max %d", cfg.ContextWindow, cfg.MaxTokens)
	}
	if cfg.ReasoningMode != ReasoningCollapsed {
		t.Errorf("reasoning default = %q", cfg.ReasoningMode)
	}

	// 手动设置的值保持不变
	custom := cfg
	custom.ContextWindow = 32000
	custom.MaxTokens = 4096
	custom.ReasoningMode = "HIDDEN"
	custom.normalize()
	if custom.ContextWindow != 32000 || custom.MaxTokens != 4096 {
		t.Errorf("custom limits overwritten: ctx %d max %d", custom.ContextWindow, custom.MaxTokens)
	}
	if custom.ReasoningMode != ReasoningHidden {
		t.Errorf("reasoning mode = %q, want hidden", custom.ReasoningMode)
	}

	// 旧配置只有 contextCharBudget 时迁移为上下文 token 预算
	legacy := base
	legacy.Model = "deepseek-chat"
	legacy.ContextCharBudget = 50000
	legacy.normalize()
	if legacy.ContextWindow != 50000 {
		t.Errorf("legacy contextWindow = %d, want 50000", legacy.ContextWindow)
	}

	// 非法思考过程值回退到折叠显示
	bad := base
	bad.Model = "deepseek-chat"
	bad.ReasoningMode = "weird"
	bad.normalize()
	if bad.ReasoningMode != ReasoningCollapsed {
		t.Errorf("bad reasoning mode = %q", bad.ReasoningMode)
	}
}

func TestOpenAIRequestAppliesMaxTokens(t *testing.T) {
	var gotBody map[string]interface{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := ioutil.ReadAll(r.Body)
		gotBody = map[string]interface{}{}
		_ = json.Unmarshal(raw, &gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	cfg := Config{Provider: "deepseek", APIFmt: FormatOpenAI, BaseURL: srv.URL + "/v1", Model: "deepseek-chat", APIKey: "sk-test", MaxTokens: 2048}
	if _, err := StreamChat(context.Background(), cfg, "sys", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{}); err != nil {
		t.Fatal(err)
	}
	if got, ok := gotBody["max_tokens"].(float64); !ok || int(got) != 2048 {
		t.Errorf("max_tokens = %v, want 2048", gotBody["max_tokens"])
	}
	if _, exists := gotBody["max_completion_tokens"]; exists {
		t.Errorf("unexpected max_completion_tokens for deepseek: %v", gotBody)
	}

	// OpenAI GPT-5 使用 max_completion_tokens
	gotBody = map[string]interface{}{}
	cfg.Provider = "openai"
	cfg.Model = "gpt-5"
	cfg.MaxTokens = 4096
	if _, err := StreamChat(context.Background(), cfg, "sys", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{}); err != nil {
		t.Fatal(err)
	}
	if got, ok := gotBody["max_completion_tokens"].(float64); !ok || int(got) != 4096 {
		t.Errorf("max_completion_tokens = %v, want 4096", gotBody["max_completion_tokens"])
	}
	if _, exists := gotBody["max_tokens"]; exists {
		t.Errorf("unexpected max_tokens for gpt-5: %v", gotBody)
	}
}

func TestTrimMessagesTokensAndBudget(t *testing.T) {
	mk := func(role, content string) ChatMessage { return ChatMessage{Role: role, Content: content} }
	msgs := []ChatMessage{
		mk("user", strings.Repeat("上", 1000)),
		mk("assistant", strings.Repeat("答", 1000)),
		mk("user", "最后的问题"),
		mk("assistant", "最后的回答"),
	}
	out := trimMessagesTokens(msgs, 2000)
	if len(out) != 2 || out[0].Content != "最后的问题" {
		t.Fatalf("trimmed = %d msgs, first=%q", len(out), out[0].Content)
	}
	cfg := Config{ContextWindow: 8192, MaxTokens: 2048}
	budget := inputTokenBudget(cfg, strings.Repeat("s", 4000), nil)
	if budget < 1024 || budget >= 8192-2048 {
		t.Errorf("inputTokenBudget = %d", budget)
	}
}
