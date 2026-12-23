package main

import (
	"context"
	"encoding/json"
	"io/ioutil"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doJSONRequest(t *testing.T, method, url string, body interface{}, out interface{}) int {
	t.Helper()
	var payload []byte
	if body != nil {
		payload, _ = json.Marshal(body)
	}
	req, err := http.NewRequest(method, url, strings.NewReader(string(payload)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	if out != nil {
		_ = json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func TestConfigMultiModelNormalizeAndSwitch(t *testing.T) {
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Provider:       "openai",
		APIFmt:         FormatOpenAI,
		BaseURL:        "https://api.openai.com/v1",
		Model:          "gpt-4o",
		APIKey:         "k2",
		PermissionMode: ModeAuto,
		Theme:          ThemeDark,
		Models: []ModelProfile{
			{ID: "a", Name: "DeepSeek", Provider: "deepseek", APIFmt: FormatOpenAI, BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat", APIKey: "k1"},
			{ID: "b", Name: "OpenAI", Provider: "openai", APIFmt: FormatOpenAI, BaseURL: "https://api.openai.com/v1", Model: "gpt-4o", APIKey: "k2"},
		},
		ActiveModelID: "b",
	}
	saved, err := app.setConfig(cfg)
	if err != nil {
		t.Fatalf("setConfig: %v", err)
	}
	if saved.ActiveModelID != "b" || saved.Model != "gpt-4o" || len(saved.Models) != 2 {
		t.Fatalf("normalized multi-model config = %+v", saved)
	}
	if saved.Models[0].ContextWindow <= 0 || saved.Models[1].MaxTokens <= 0 {
		t.Errorf("model defaults not filled: %+v", saved.Models)
	}

	switched, err := app.setActiveModel("a")
	if err != nil {
		t.Fatalf("setActiveModel: %v", err)
	}
	if switched.ActiveModelID != "a" || switched.Provider != "deepseek" || switched.Model != "deepseek-chat" || switched.APIKey != "k1" {
		t.Fatalf("switched config = %+v", switched)
	}
	if switched.Models[1].Provider != "openai" || switched.Models[1].Model != "gpt-4o" {
		t.Errorf("inactive profile changed unexpectedly: %+v", switched.Models[1])
	}
	reloaded, exists, err := loadConfig(home)
	if err != nil || !exists {
		t.Fatalf("loadConfig: exists=%v err=%v", exists, err)
	}
	if reloaded.ActiveModelID != "a" || len(reloaded.Models) != 2 || reloaded.Models[0].Name != "DeepSeek" {
		t.Errorf("reloaded config = %+v", reloaded)
	}
	if _, err := app.setActiveModel("missing"); err == nil {
		t.Error("expected error for missing model id")
	}
}

func TestLegacyConfigCreatesDefaultModelProfile(t *testing.T) {
	cfg := Config{
		Provider:       "deepseek",
		APIFmt:         FormatOpenAI,
		BaseURL:        "https://api.deepseek.com/v1",
		Model:          "deepseek-chat",
		APIKey:         "k",
		PermissionMode: ModeAsk,
		Theme:          ThemeDark,
	}
	cfg.normalize()
	if len(cfg.Models) != 1 || cfg.ActiveModelID == "" || cfg.Models[0].ID != cfg.ActiveModelID {
		t.Fatalf("legacy config profile = %+v active=%q", cfg.Models, cfg.ActiveModelID)
	}
	if cfg.MaxToolRounds != 0 {
		t.Errorf("default maxToolRounds = %d, want 0 (unlimited)", cfg.MaxToolRounds)
	}
}

func TestMultiModelHTTPConfigAndActiveModel(t *testing.T) {
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(app.routes())
	registerTestCleanup(ts.Close)

	body := map[string]interface{}{
		"provider":  "openai",
		"apiFormat": "openai",
		"baseUrl":   "https://api.openai.com/v1",
		"model":     "gpt-4o",
		"apiKey":    "k2",
		"models": []map[string]interface{}{
			{"id": "a", "name": "Cheap", "provider": "deepseek", "apiFormat": "openai", "baseUrl": "https://api.deepseek.com/v1", "model": "deepseek-chat", "apiKey": "k1"},
			{"id": "b", "name": "Smart", "provider": "openai", "apiFormat": "openai", "baseUrl": "https://api.openai.com/v1", "model": "gpt-4o", "apiKey": "k2"},
		},
		"activeModelId": "b",
	}
	var resp struct {
		Config Config `json:"config"`
	}
	if code := postJSON(t, ts.URL+"/api/config", body, &resp); code != 200 {
		t.Fatalf("POST /api/config = %d", code)
	}
	if resp.Config.ActiveModelID != "b" || len(resp.Config.Models) != 2 {
		t.Fatalf("saved config = %+v", resp.Config)
	}
	code := doJSONRequest(t, http.MethodPost, ts.URL+"/api/active-model", map[string]interface{}{"id": "a"}, &resp)
	if code != 200 {
		t.Fatalf("POST /api/active-model = %d", code)
	}
	if resp.Config.ActiveModelID != "a" || resp.Config.Model != "deepseek-chat" {
		t.Fatalf("active model response = %+v", resp.Config)
	}
}

func TestSessionRenameDeleteAndEditResend(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{Content: "first reply"},
		{Content: "edited reply"},
	})
	app, ts := setupTestApp(t, ModeFull, mock.URL(), FormatOpenAI)

	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "原始问题"}, nil)
	sessionID := mustSessionID(t, events)

	// 重命名
	code := doJSONRequest(t, http.MethodPatch, ts.URL+"/api/sessions/"+sessionID, map[string]interface{}{"title": "改名后的会话"}, nil)
	if code != 200 {
		t.Fatalf("PATCH session = %d", code)
	}
	s, err := app.loadSession(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if s.Title != "改名后的会话" {
		t.Errorf("renamed title = %q", s.Title)
	}
	if len(s.Messages) != 2 || s.Messages[0].Role != "user" || s.Messages[1].Role != "assistant" {
		t.Fatalf("session before edit = %+v", s.Messages)
	}

	// 编辑首条用户消息并重新发送：旧消息与被截断的回复应被替换
	events = runChatSSE(t, ts.URL, map[string]interface{}{
		"sessionId": sessionID,
		"message":   "编辑后的问题",
		"editIndex": 0,
	}, nil)
	if len(findEvents(events, "error")) > 0 {
		t.Fatalf("edit chat error: %+v", findEvents(events, "error"))
	}
	if got := lastAssistantContent(t, events); got != "edited reply" {
		t.Errorf("edited assistant content = %q", got)
	}
	s, err = app.loadSession(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Messages) != 2 {
		t.Fatalf("messages after edit = %d (%+v)", len(s.Messages), s.Messages)
	}
	if s.Messages[0].Role != "user" || s.Messages[0].Content != "编辑后的问题" {
		t.Errorf("edited user message = %+v", s.Messages[0])
	}
	if s.Messages[1].Role != "assistant" || s.Messages[1].Content != "edited reply" {
		t.Errorf("edited assistant message = %+v", s.Messages[1])
	}
	if s.Title != "编辑后的问题" {
		t.Errorf("title after editing first message = %q", s.Title)
	}

	// 非法编辑下标
	code = postJSON(t, ts.URL+"/api/chat", map[string]interface{}{
		"sessionId": sessionID,
		"message":   "bad",
		"editIndex": 99,
	}, nil)
	if code != 400 {
		t.Errorf("invalid edit index status = %d, want 400", code)
	}

	// 删除会话
	code = doJSONRequest(t, http.MethodDelete, ts.URL+"/api/sessions/"+sessionID, nil, nil)
	if code != 200 {
		t.Fatalf("DELETE session = %d", code)
	}
	if _, err := app.loadSession(sessionID); err == nil {
		t.Error("session still exists after DELETE")
	}
	code = doJSONRequest(t, http.MethodDelete, ts.URL+"/api/sessions/"+sessionID, nil, nil)
	if code != 404 {
		t.Errorf("deleting missing session status = %d, want 404", code)
	}
}

func TestUnlimitedToolRounds(t *testing.T) {
	responses := make([]mockResponse, 0, 27)
	for i := 0; i < 26; i++ {
		responses = append(responses, mockResponse{ToolName: "get_system_info", ToolArgs: `{}`})
	}
	responses = append(responses, mockResponse{Content: "done after many rounds"})
	mock := newMockLLM(t, FormatOpenAI, responses)
	app, ts := setupTestApp(t, ModeAuto, mock.URL(), FormatOpenAI)

	cfg := app.getConfig()
	cfg.MaxToolRounds = 0
	if _, err := app.setConfig(cfg); err != nil {
		t.Fatalf("setConfig unlimited rounds: %v", err)
	}
	events := runChatSSE(t, ts.URL, map[string]interface{}{"message": "keep going"}, nil)
	if len(findEvents(events, "error")) > 0 {
		t.Fatalf("unexpected error with unlimited rounds: %+v", findEvents(events, "error"))
	}
	if got := lastAssistantContent(t, events); got != "done after many rounds" {
		t.Errorf("final content = %q", got)
	}
}

func TestConcurrentSessionsRunIndependently(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{{Content: "reply from B"}})
	app, ts := setupTestApp(t, ModeFull, mock.URL(), FormatOpenAI)

	// 会话 A 正在运行的时候，会话 B 仍可以独立发起对话
	sessA, err := app.newSession("A")
	if err != nil {
		t.Fatal(err)
	}
	_, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	rsA, err := app.beginRun(sessA.ID, cancelA)
	if err != nil {
		t.Fatal(err)
	}
	defer app.endRun(rsA)

	sessB, err := app.newSession("B")
	if err != nil {
		t.Fatal(err)
	}
	events := runChatSSE(t, ts.URL, map[string]interface{}{"sessionId": sessB.ID, "message": "hello B"}, nil)
	if len(findEvents(events, "error")) > 0 {
		t.Fatalf("running session B while A active failed: %+v", findEvents(events, "error"))
	}
	if got := lastAssistantContent(t, events); got != "reply from B" {
		t.Errorf("session B reply = %q", got)
	}
	if !app.sessionRunning(sessA.ID) {
		t.Error("session A should still be running after session B finished")
	}
}

func TestStopRunTargetedBySession(t *testing.T) {
	app, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)

	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	rsA, err := app.beginRun("session-a", cancelA)
	if err != nil {
		t.Fatal(err)
	}
	defer app.endRun(rsA)
	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	rsB, err := app.beginRun("session-b", cancelB)
	if err != nil {
		t.Fatal(err)
	}
	defer app.endRun(rsB)

	var stopResp struct {
		Stopped bool `json:"stopped"`
	}
	code := doJSONRequest(t, http.MethodPost, ts.URL+"/api/stop", map[string]interface{}{"sessionId": "session-a"}, &stopResp)
	if code != 200 || !stopResp.Stopped {
		t.Fatalf("targeted stop status=%d stopped=%v", code, stopResp.Stopped)
	}
	if ctxA.Err() == nil {
		t.Error("session A context should be canceled")
	}
	if ctxB.Err() != nil {
		t.Error("session B context should not be canceled by targeted stop")
	}
	if !app.sessionRunning("session-b") {
		t.Error("session B should still be running")
	}
}

func TestOpenPathRejectsUnknownTarget(t *testing.T) {
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(app.routes())
	registerTestCleanup(ts.Close)
	code := postJSON(t, ts.URL+"/api/open-path", map[string]interface{}{"target": "secret"}, nil)
	if code != 400 {
		t.Errorf("unknown open-path target status = %d, want 400", code)
	}
}

func TestWebAssetsIncludeScrollBottomButton(t *testing.T) {
	_, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	checks := []struct {
		path string
		want []string
	}{
		{"/", []string{`id="scrollBottomBtn"`, `class="messages-shell"`, "回到底部"}},
		{"/app.js", []string{"updateScrollBottomBtn", "jumpToBottom", "scrollBottomBtn", "scrollHeight", "hasNewContent", "SCROLL_BOTTOM_THRESHOLD", "setScrollTopInstant", "End / Ctrl+End"}},
		{"/style.css", []string{".messages-shell", ".scroll-bottom-btn", ".scroll-bottom-btn.has-new"}},
	}
	for _, c := range checks {
		resp, err := http.Get(ts.URL + c.path)
		if err != nil {
			t.Fatalf("GET %s: %v", c.path, err)
		}
		body, _ := ioutil.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s status = %d", c.path, resp.StatusCode)
		}
		text := string(body)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", c.path, want)
			}
		}
	}
}

func TestWebAssetsIncludeModelConfigPolish(t *testing.T) {
	_, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	checks := []struct {
		path string
		want []string
	}{
		{"/", []string{`id="modelPicker"`, `id="modelFilterInput"`, `id="refreshModelsBtn"`, `id="modelPickerCloseBtn"`, `id="settingsDirtyHint"`}},
		{"/app.js", []string{"renderModelPicker", "openModelPicker", "resetFetchedModels", "updateSettingsDirty", "duplicateSettingsModel", "syncEditingModelCard", "放弃未保存的修改", "未填 Key", "模型列表 ("}},
		{"/style.css", []string{".model-picker", ".model-picker-item", ".model-card-warning", ".settings-dirty-hint"}},
	}
	for _, c := range checks {
		resp, err := http.Get(ts.URL + c.path)
		if err != nil {
			t.Fatalf("GET %s: %v", c.path, err)
		}
		body, _ := ioutil.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s status = %d", c.path, resp.StatusCode)
		}
		text := string(body)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", c.path, want)
			}
		}
	}
}

func TestWebAssetsIncludeClipboardPasteBridge(t *testing.T) {
	_, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	checks := []struct {
		path string
		want []string
	}{
		{"/", []string{"Ctrl+V 粘贴"}},
		{"/app.js", []string{"__usbAgentAddClipboardFiles", "extractClipboardFiles", "addClipboardEncoded", "已从剪贴板添加"}},
	}
	for _, c := range checks {
		resp, err := http.Get(ts.URL + c.path)
		if err != nil {
			t.Fatalf("GET %s: %v", c.path, err)
		}
		body, _ := ioutil.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s status = %d", c.path, resp.StatusCode)
		}
		text := string(body)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", c.path, want)
			}
		}
	}
}

func TestWebAssetsIncludeChatPolish(t *testing.T) {
	_, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	checks := []struct {
		path string
		want []string
	}{
		{"/", []string{`id="sessionSearch"`, "搜索历史会话"}},
		{"/app.js", []string{"regenerateLastReply", "重新生成回复", "saveCurrentDraft", "restoreDraft", "sessionQuery", "assistant-actions", "已复制回复"}},
		{"/style.css", []string{".session-search", ".msg.assistant .msg-actions"}},
	}
	for _, c := range checks {
		resp, err := http.Get(ts.URL + c.path)
		if err != nil {
			t.Fatalf("GET %s: %v", c.path, err)
		}
		body, _ := ioutil.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s status = %d", c.path, resp.StatusCode)
		}
		text := string(body)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", c.path, want)
			}
		}
	}
}

func TestUSBPackagingIncludesDesktopLauncher(t *testing.T) {
	checks := []struct {
		file string
		want []string
	}{
		{"packaging/usb-ai-agent.desktop.in", []string{"[Desktop Entry]", "Exec=/bin/sh -c", "%k", "usb-ai-agent.sh", "usb-ai-agent/launch.sh", "Icon=usb-ai-agent", "StartupWMClass=usb-ai-agent"}},
		{"build.sh", []string{"packaging/usb-ai-agent.desktop.in", "dist/usb-ai-agent.desktop", "desktop-file-validate"}},
		{"packaging/selfextract.sh.in", []string{"--install-desktop", "install_desktop_file", "usb-ai-agent.desktop", "metadata::trusted"}},
		{"launch.sh", []string{"--install-desktop", "install_desktop_file", "usb-ai-agent.desktop", "metadata::trusted"}},
		{"debian/usb-ai-agent.desktop", []string{"Exec=usb-ai-agent", "StartupWMClass=usb-ai-agent"}},
	}
	for _, c := range checks {
		data, err := ioutil.ReadFile(c.file)
		if err != nil {
			t.Fatalf("ReadFile %s: %v", c.file, err)
		}
		text := string(data)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", c.file, want)
			}
		}
	}
}

func TestDesktopWindowNormalizesWebKitFontDPI(t *testing.T) {
	data, err := ioutil.ReadFile("desktop_app.py")
	if err != nil {
		t.Fatalf("ReadFile desktop_app.py: %v", err)
	}
	text := string(data)
	for _, want := range []string{
		"SYSTEM_FONT_DPI_SCALE",
		"def neutralize_font_dpi",
		`st.set_property("gtk-xft-dpi", 96 * 1024)`,
		"neutralize_font_dpi(Gdk)",
		"Gdk.WindowState.MAXIMIZED",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("desktop_app.py missing %q", want)
		}
	}
}

func TestWebAssetsIncludeFollowupQueueAndSteer(t *testing.T) {
	_, ts := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	checks := []struct {
		path string
		want []string
	}{
		{"/", []string{`id="steerBtn"`, `id="sendBtn"`, "Ctrl+Enter", "立即引导", "排队发送"}},
		{"/app.js", []string{"queueFollowup", "handleComposerSend", "renderQueueBubbles", "drainPendingQueue", "sendBackgroundQueuedMessage", "queuedMessages", "立即引导", "排队中"}},
		{"/style.css", []string{".steer-btn", ".queued-badge", ".queued-messages", ".msg.user.queued"}},
	}
	for _, c := range checks {
		resp, err := http.Get(ts.URL + c.path)
		if err != nil {
			t.Fatalf("GET %s: %v", c.path, err)
		}
		body, _ := ioutil.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET %s status = %d", c.path, resp.StatusCode)
		}
		text := string(body)
		for _, want := range c.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s missing %q", c.path, want)
			}
		}
	}
}
