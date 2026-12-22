package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const tinyPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="

func TestAttachmentImageAndTextOpenAIChat(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{{Content: "看到了图片和日志"}})
	app, ts := setupTestApp(t, ModeFull, mock.URL(), FormatOpenAI)

	body := map[string]interface{}{
		"message": "请看附件",
		"attachments": []map[string]interface{}{
			{"name": "dot.png", "mime": "image/png", "data": tinyPNGBase64},
			{"name": "app.log", "mime": "text/plain", "data": base64.StdEncoding.EncodeToString([]byte("hello log line\n"))},
		},
	}
	events := runChatSSE(t, ts.URL, body, nil)
	if len(findEvents(events, "error")) > 0 {
		t.Fatalf("chat error: %+v", findEvents(events, "error"))
	}
	if got := lastAssistantContent(t, events); got != "看到了图片和日志" {
		t.Errorf("assistant = %q", got)
	}
	sessionID := mustSessionID(t, events)

	reqs := mock.Requests()
	if len(reqs) == 0 {
		t.Fatal("mock got no request")
	}
	var msgs []interface{}
	if v, ok := reqs[0].Body["messages"].([]interface{}); ok {
		msgs = v
	}
	if len(msgs) == 0 {
		t.Fatalf("messages missing: %+v", reqs[0].Body)
	}
	last, _ := msgs[len(msgs)-1].(map[string]interface{})
	if last["role"] != "user" {
		t.Fatalf("last msg role = %v", last["role"])
	}
	parts, ok := last["content"].([]interface{})
	if !ok {
		t.Fatalf("user content should be multimodal parts, got %T %+v", last["content"], last["content"])
	}
	foundImage := false
	foundText := false
	for _, raw := range parts {
		p, _ := raw.(map[string]interface{})
		switch p["type"] {
		case "text":
			text, _ := p["text"].(string)
			if strings.Contains(text, "请看附件") && strings.Contains(text, "app.log") && strings.Contains(text, "hello log line") {
				foundText = true
			}
		case "image_url":
			img, _ := p["image_url"].(map[string]interface{})
			urlStr, _ := img["url"].(string)
			if strings.HasPrefix(urlStr, "data:image/png;base64,"+tinyPNGBase64) {
				foundImage = true
			}
		}
	}
	if !foundText || !foundImage {
		t.Errorf("multimodal parts missing text=%v image=%v: %+v", foundText, foundImage, parts)
	}

	s, err := app.loadSession(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Messages) == 0 || len(s.Messages[0].Attachments) != 2 {
		t.Fatalf("persisted attachments = %+v", s.Messages)
	}
	var imageAtt, textAtt Attachment
	for _, a := range s.Messages[0].Attachments {
		switch a.Kind {
		case "image":
			imageAtt = a
		case "text":
			textAtt = a
		}
	}
	if imageAtt.ID == "" || imageAtt.Mime != "image/png" || textAtt.ID == "" || textAtt.Name != "app.log" {
		t.Fatalf("attachment metadata = %+v", s.Messages[0].Attachments)
	}

	resp, err := http.Get(ts.URL + "/api/attachments/" + imageAtt.ID)
	if err != nil {
		t.Fatal(err)
	}
	rawImg, _ := ioutil.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("attachment GET status=%d ct=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	wantImg, _ := base64.StdEncoding.DecodeString(tinyPNGBase64)
	if string(rawImg) != string(wantImg) {
		t.Error("served image bytes differ")
	}

	// 复用已有附件 ID（编辑消息场景）
	reused, err := app.resolveAttachments([]ChatAttachmentRequest{{ID: imageAtt.ID, Name: "dot.png", Mime: "image/png"}})
	if err != nil || len(reused) != 1 || reused[0].ID != imageAtt.ID {
		t.Fatalf("reuse attachment failed: %+v err=%v", reused, err)
	}

	// 删除会话时清理附件文件
	if code := doJSONRequest(t, http.MethodDelete, ts.URL+"/api/sessions/"+sessionID, nil, nil); code != 200 {
		t.Fatalf("delete session = %d", code)
	}
	if _, err := os.Stat(app.attachmentPath(imageAtt.ID)); !os.IsNotExist(err) {
		t.Errorf("image attachment file not cleaned: %v", err)
	}
	if _, err := os.Stat(app.attachmentPath(textAtt.ID)); !os.IsNotExist(err) {
		t.Errorf("text attachment file not cleaned: %v", err)
	}
}

func TestAttachmentAnthropicImageAndValidation(t *testing.T) {
	mock := newMockLLM(t, FormatAnthropic, []mockResponse{{Content: "anthropic ok"}})
	app, ts := setupTestApp(t, ModeFull, mock.URL(), FormatAnthropic)

	// 二进制文件应被拒绝
	code := postJSON(t, ts.URL+"/api/chat", map[string]interface{}{
		"message": "binary",
		"attachments": []map[string]interface{}{
			{"name": "blob.bin", "mime": "application/octet-stream", "data": base64.StdEncoding.EncodeToString([]byte{0, 1, 2, 255})},
		},
	}, nil)
	if code != 400 {
		t.Fatalf("binary attachment status = %d, want 400", code)
	}

	// 仅图片、无文本，也应可发送
	events := runChatSSE(t, ts.URL, map[string]interface{}{
		"message": "",
		"attachments": []map[string]interface{}{
			{"name": "dot.png", "mime": "image/png", "data": tinyPNGBase64},
		},
	}, nil)
	if len(findEvents(events, "error")) > 0 {
		t.Fatalf("anthropic image chat error: %+v", findEvents(events, "error"))
	}
	sessionID := mustSessionID(t, events)
	if sessionID == "" {
		t.Fatal("empty session id")
	}
	reqs := mock.Requests()
	if len(reqs) == 0 {
		t.Fatal("no anthropic request")
	}
	msgs, _ := reqs[0].Body["messages"].([]interface{})
	if len(msgs) == 0 {
		t.Fatalf("no messages in body: %+v", reqs[0].Body)
	}
	last, _ := msgs[len(msgs)-1].(map[string]interface{})
	blocks, ok := last["content"].([]interface{})
	if !ok {
		t.Fatalf("anthropic content not array: %T", last["content"])
	}
	foundImage := false
	for _, raw := range blocks {
		b, _ := raw.(map[string]interface{})
		if b["type"] == "image" {
			src, _ := b["source"].(map[string]interface{})
			if src["type"] == "base64" && src["media_type"] == "image/png" && src["data"] == tinyPNGBase64 {
				foundImage = true
			}
		}
	}
	if !foundImage {
		t.Errorf("anthropic image block missing: %+v", blocks)
	}
	// 清理附件
	s, _ := app.loadSession(sessionID)
	if len(s.Messages) > 0 && len(s.Messages[0].Attachments) > 0 {
		app.cleanupAttachment(s.Messages[0].Attachments[0])
	}
}

func TestReasoningEffortNormalizeHTTPAndRequests(t *testing.T) {
	cfg := Config{Provider: "custom", APIFmt: FormatOpenAI, BaseURL: "https://example.com/v1", Model: "m", ReasoningEffort: "HIGH"}
	cfg.normalize()
	if cfg.ReasoningEffort != ReasoningEffortHigh {
		t.Errorf("normalize effort = %q", cfg.ReasoningEffort)
	}
	maxCfg := cfg
	maxCfg.ReasoningEffort = "MAX"
	maxCfg.normalize()
	if maxCfg.ReasoningEffort != ReasoningEffortMax {
		t.Errorf("normalize max effort = %q", maxCfg.ReasoningEffort)
	}
	bad := cfg
	bad.ReasoningEffort = "weird"
	bad.normalize()
	if bad.ReasoningEffort != ReasoningEffortDefault {
		t.Errorf("bad effort = %q", bad.ReasoningEffort)
	}

	app, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	var resp struct {
		Config Config `json:"config"`
	}
	if code := doJSONRequest(t, http.MethodPost, ts.URL+"/api/reasoning-effort", map[string]interface{}{"effort": "medium"}, &resp); code != 200 {
		t.Fatalf("POST reasoning-effort = %d", code)
	}
	if resp.Config.ReasoningEffort != ReasoningEffortMedium {
		t.Errorf("effort response = %q", resp.Config.ReasoningEffort)
	}
	reloaded, _, _ := loadConfig(app.home)
	if reloaded.ReasoningEffort != ReasoningEffortMedium {
		t.Errorf("persisted effort = %q", reloaded.ReasoningEffort)
	}
	if code := doJSONRequest(t, http.MethodPost, ts.URL+"/api/reasoning-effort", map[string]interface{}{"effort": "nope"}, nil); code != 400 {
		t.Errorf("invalid effort status = %d", code)
	}

	// OpenAI reasoning_effort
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
	chatCfg := Config{Provider: "openai", APIFmt: FormatOpenAI, BaseURL: srv.URL + "/v1", Model: "gpt-5", APIKey: "k", MaxTokens: 2048, ReasoningEffort: ReasoningEffortHigh}
	if _, err := StreamChat(context.Background(), chatCfg, "sys", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{}); err != nil {
		t.Fatal(err)
	}
	if gotBody["reasoning_effort"] != "high" {
		t.Errorf("OpenAI reasoning_effort = %v", gotBody["reasoning_effort"])
	}
	gotBody = nil
	chatCfg.ReasoningEffort = ReasoningEffortDefault
	if _, err := StreamChat(context.Background(), chatCfg, "sys", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{}); err != nil {
		t.Fatal(err)
	}
	if _, exists := gotBody["reasoning_effort"]; exists {
		t.Errorf("default effort should not send reasoning_effort: %+v", gotBody)
	}

	// Anthropic thinking budget
	var gotAnthropic map[string]interface{}
	asrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := ioutil.ReadAll(r.Body)
		gotAnthropic = map[string]interface{}{}
		_ = json.Unmarshal(raw, &gotAnthropic)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":1,\"output_tokens\":0}}}\n\n")
		fmt.Fprint(w, "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"text\",\"text\":\"\"}}\n\n")
		fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n")
		fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer asrv.Close()
	acfg := Config{Provider: "anthropic", APIFmt: FormatAnthropic, BaseURL: asrv.URL, Model: "claude-sonnet-4-5", APIKey: "k", MaxTokens: 8192, ReasoningEffort: ReasoningEffortMedium}
	if _, err := StreamChat(context.Background(), acfg, "sys", []ChatMessage{{Role: "user", Content: "hi"}}, nil, StreamCallbacks{}); err != nil {
		t.Fatal(err)
	}
	thinking, _ := gotAnthropic["thinking"].(map[string]interface{})
	if thinking["type"] != "enabled" {
		t.Fatalf("anthropic thinking = %+v", gotAnthropic["thinking"])
	}
	if v, _ := thinking["budget_tokens"].(float64); int(v) != 4096 {
		t.Errorf("anthropic budget = %v, want 4096", thinking["budget_tokens"])
	}
	if got := anthropicThinkingBudget(ReasoningEffortHigh, 4096); got != 4095 {
		t.Errorf("clamped budget = %d, want 4095", got)
	}
	if got := anthropicThinkingBudget(ReasoningEffortMax, 20000); got != 16384 {
		t.Errorf("max budget = %d, want 16384", got)
	}
	if got := anthropicThinkingBudget(ReasoningEffortMax, 8192); got != 8191 {
		t.Errorf("clamped max budget = %d, want 8191", got)
	}
	if got := anthropicThinkingBudget(ReasoningEffortLow, 1024); got != 0 {
		t.Errorf("budget with tiny maxTokens = %d, want 0", got)
	}
}
