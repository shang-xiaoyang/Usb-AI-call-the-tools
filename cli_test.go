package main

import (
	"bufio"
	"bytes"
	"io/ioutil"
	"strings"
	"testing"
)

func TestCLISettingsWizard(t *testing.T) {
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatal(err)
	}
	// 服务商默认(deepseek)、格式默认、地址默认、模型默认、Key、代理空、权限模式 3(自主)、不测试连接
	input := "\n\n\n\nsk-cli-test\n\n3\nn\n"
	var out bytes.Buffer
	ui := &cliUI{
		app:    app,
		reader: bufio.NewReader(strings.NewReader(input)),
		out:    &out,
		color:  false,
	}
	ok, err := ui.settingsWizard(true)
	if err != nil || !ok {
		t.Fatalf("settingsWizard ok=%v err=%v\n%s", ok, err, out.String())
	}
	cfg := app.getConfig()
	if cfg.Provider != "deepseek" || cfg.APIFmt != FormatOpenAI {
		t.Errorf("provider/format = %s/%s", cfg.Provider, cfg.APIFmt)
	}
	if cfg.BaseURL != "https://api.deepseek.com/v1" || cfg.Model != "deepseek-chat" {
		t.Errorf("base/model = %s / %s", cfg.BaseURL, cfg.Model)
	}
	if cfg.APIKey != "sk-cli-test" || cfg.PermissionMode != ModeAuto {
		t.Errorf("key/mode = %q / %s", cfg.APIKey, cfg.PermissionMode)
	}
	loaded, exists, err := loadConfig(home)
	if err != nil || !exists {
		t.Fatalf("loadConfig: exists=%v err=%v", exists, err)
	}
	if loaded.APIKey != "sk-cli-test" {
		t.Errorf("saved key = %q", loaded.APIKey)
	}
	if !strings.Contains(out.String(), "配置已保存") {
		t.Errorf("missing saved notice:\n%s", out.String())
	}
}

func TestCLISettingsWizardCustomProvider(t *testing.T) {
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatal(err)
	}
	// 选 9 = 自定义接口；格式 2 = Anthropic；地址；模型；Key；代理；模式 1(只读)；不测试
	input := "9\n2\nhttp://127.0.0.1:18080\nmock-diagnose\n\n-\n1\nn\n"
	var out bytes.Buffer
	ui := &cliUI{
		app:    app,
		reader: bufio.NewReader(strings.NewReader(input)),
		out:    &out,
		color:  false,
	}
	ok, err := ui.settingsWizard(true)
	if err != nil || !ok {
		t.Fatalf("settingsWizard ok=%v err=%v\n%s", ok, err, out.String())
	}
	cfg := app.getConfig()
	if cfg.Provider != "custom" || cfg.APIFmt != FormatAnthropic || cfg.BaseURL != "http://127.0.0.1:18080" || cfg.Model != "mock-diagnose" {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.APIKey != "" {
		t.Errorf("local base should allow empty key, got %q", cfg.APIKey)
	}
	if cfg.PermissionMode != ModeReadonly {
		t.Errorf("mode = %s", cfg.PermissionMode)
	}
}

func TestCLIRunTurnAutoMode(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"echo cli-hello"}`},
		{Content: "CLI 排查完成。", Reasoning: "先看输出再总结"},
	})
	app, _ := setupTestApp(t, ModeAuto, mock.URL(), FormatOpenAI)
	var out bytes.Buffer
	ui := &cliUI{
		app:    app,
		reader: bufio.NewReader(strings.NewReader("")),
		out:    &out,
		color:  false,
	}
	if !ui.runTurn("测试 CLI") {
		t.Fatalf("runTurn failed:\n%s", out.String())
	}
	got := out.String()
	for _, want := range []string{"⚙ 执行命令", "$ echo cli-hello", "✓ 完成", "cli-hello", "AI> CLI 排查完成。", "思考: 先看输出再总结"} {
		if !strings.Contains(got, want) {
			t.Errorf("CLI output missing %q:\n%s", want, got)
		}
	}
	if ui.session == nil {
		t.Fatal("session not created")
	}
	s, err := app.loadSession(ui.session.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Messages) != 4 {
		t.Fatalf("session messages = %d: %+v", len(s.Messages), s.Messages)
	}
	roles := []string{s.Messages[0].Role, s.Messages[1].Role, s.Messages[2].Role, s.Messages[3].Role}
	if strings.Join(roles, ",") != "user,assistant,tool,assistant" {
		t.Errorf("roles = %v", roles)
	}
}

func TestCLIConfirmDeny(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"echo cli-deny-marker"}`},
		{Content: "好的，已取消。"},
	})
	app, _ := setupTestApp(t, ModeAsk, mock.URL(), FormatOpenAI)
	var out bytes.Buffer
	ui := &cliUI{
		app:    app,
		reader: bufio.NewReader(strings.NewReader("n\n")),
		out:    &out,
		color:  false,
	}
	ui.runTurn("执行命令")
	got := out.String()
	for _, want := range []string{"需要确认", "只读命令", "允许执行？", "已拒绝该操作", "✗ 已拒绝", "AI> 好的，已取消。"} {
		if !strings.Contains(got, want) {
			t.Errorf("deny output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "✓ 完成") {
		t.Errorf("denied command should not show 完成:\n%s", got)
	}
}

func TestCLIConfirmApprove(t *testing.T) {
	mock := newMockLLM(t, FormatOpenAI, []mockResponse{
		{ToolName: "run_shell", ToolArgs: `{"command":"echo cli-approve-marker"}`},
		{Content: "执行完毕。"},
	})
	app, _ := setupTestApp(t, ModeAsk, mock.URL(), FormatOpenAI)
	var out bytes.Buffer
	ui := &cliUI{
		app:    app,
		reader: bufio.NewReader(strings.NewReader("y\n")),
		out:    &out,
		color:  false,
	}
	ui.runTurn("执行命令")
	got := out.String()
	for _, want := range []string{"允许执行？", "已允许执行", "✓ 完成", "cli-approve-marker", "AI> 执行完毕。"} {
		if !strings.Contains(got, want) {
			t.Errorf("approve output missing %q:\n%s", want, got)
		}
	}
	auditBytes, _ := ioutil.ReadFile(app.auditPath())
	if !strings.Contains(string(auditBytes), `"decision":"approved"`) {
		t.Errorf("audit missing approved: %s", auditBytes)
	}
}

func TestCLICommands(t *testing.T) {
	app, _ := setupTestApp(t, ModeAsk, "http://127.0.0.1:1", FormatOpenAI)
	var out bytes.Buffer
	ui := &cliUI{
		app:    app,
		reader: bufio.NewReader(strings.NewReader("")),
		out:    &out,
		color:  false,
	}
	if ui.handleCommand("/mode auto") {
		t.Error("/mode should not quit")
	}
	if app.getConfig().PermissionMode != ModeAuto {
		t.Errorf("mode not changed: %s", app.getConfig().PermissionMode)
	}
	if ui.handleCommand("/mode 只读") {
		t.Error("/mode 只读 should not quit")
	}
	if app.getConfig().PermissionMode != ModeReadonly {
		t.Errorf("mode not changed via chinese: %s", app.getConfig().PermissionMode)
	}
	ui.handleCommand("/model my-model")
	if app.getConfig().Model != "my-model" {
		t.Errorf("model = %s", app.getConfig().Model)
	}
	ui.handleCommand("/status")
	ui.handleCommand("/help")
	ui.handleCommand("/new")
	ui.handleCommand("/sessions")
	if !ui.handleCommand("/exit") {
		t.Error("/exit should quit")
	}
	got := out.String()
	for _, want := range []string{"权限模式已切换为", "模型已切换为", "当前配置", "可用命令", "已开始新对话", "还没有历史会话"} {
		if !strings.Contains(got, want) {
			t.Errorf("command output missing %q:\n%s", want, got)
		}
	}
}
