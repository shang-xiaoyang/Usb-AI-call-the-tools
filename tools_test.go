package main

import (
	"context"
	"encoding/json"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newToolEnv(t *testing.T) (*RunEnv, *App) {
	t.Helper()
	home := testTempDir(t)
	app, err := NewApp(home, "test")
	if err != nil {
		t.Fatal(err)
	}
	work := testTempDir(t)
	env := &RunEnv{
		App:            app,
		SessionID:      "session-test",
		PermissionMode: ModeAuto,
		Config:         defaultConfig(),
		WorkDir:        work,
	}
	return env, app
}

func TestDecidePermission(t *testing.T) {
	tools := map[string]*Tool{}
	for _, tl := range toolRegistry() {
		tools[tl.Name] = tl
	}
	read := tools["get_system_info"]
	write := tools["write_file"]
	shell := tools["run_shell"]
	report := tools["write_report"]
	writeArgs := map[string]interface{}{"path": "/tmp/a.conf", "content": "hello"}
	readShell := map[string]interface{}{"command": "ls -la /tmp"}
	mutShell := map[string]interface{}{"command": "systemctl restart nginx"}
	catShell := map[string]interface{}{"command": "rm -rf /"}

	// 只读模式
	if d := decidePermission(ModeReadonly, read, nil); !d.Allow || d.NeedConfirm {
		t.Errorf("readonly + read tool: %+v", d)
	}
	if d := decidePermission(ModeReadonly, report, nil); !d.Allow {
		t.Errorf("readonly + report tool should be allowed: %+v", d)
	}
	if d := decidePermission(ModeReadonly, write, writeArgs); d.DenyReason == "" {
		t.Errorf("readonly + write should be denied: %+v", d)
	}
	if d := decidePermission(ModeReadonly, shell, readShell); !d.Allow || d.NeedConfirm {
		t.Errorf("readonly + readonly shell should be allowed: %+v", d)
	}
	if d := decidePermission(ModeReadonly, shell, mutShell); d.DenyReason == "" {
		t.Errorf("readonly + mutating shell should be denied: %+v", d)
	}

	// 询问模式：shell（包括只读命令）与写入都需要确认
	if d := decidePermission(ModeAsk, shell, readShell); !d.Allow || !d.NeedConfirm {
		t.Errorf("ask + shell: %+v", d)
	}
	if d := decidePermission(ModeAsk, write, writeArgs); !d.NeedConfirm || !strings.Contains(d.Details, "hello") {
		t.Errorf("ask + write: %+v", d)
	}
	if d := decidePermission(ModeAsk, read, nil); !d.Allow || d.NeedConfirm {
		t.Errorf("ask + read: %+v", d)
	}

	// 自主模式：只读命令自动，修改命令需要确认
	if d := decidePermission(ModeAuto, shell, readShell); !d.Allow || d.NeedConfirm {
		t.Errorf("auto + readonly shell: %+v", d)
	}
	if d := decidePermission(ModeAuto, shell, mutShell); !d.NeedConfirm {
		t.Errorf("auto + mutating shell: %+v", d)
	}
	if d := decidePermission(ModeAuto, write, writeArgs); !d.NeedConfirm {
		t.Errorf("auto + write: %+v", d)
	}

	// 完全访问：自动执行，但灾难命令仍被拦截
	if d := decidePermission(ModeFull, shell, mutShell); !d.Allow || d.NeedConfirm {
		t.Errorf("full + mutating shell: %+v", d)
	}
	if d := decidePermission(ModeFull, write, writeArgs); !d.Allow || d.NeedConfirm {
		t.Errorf("full + write: %+v", d)
	}
	if d := decidePermission(ModeFull, shell, catShell); d.DenyReason == "" || d.Allow {
		t.Errorf("full + catastrophic must be denied: %+v", d)
	}
}

func TestToolFileOperations(t *testing.T) {
	env, app := newToolEnv(t)
	ctx := context.Background()
	file := filepath.Join(env.WorkDir, "sub", "demo.conf")
	content := "line1\nline2 with needle\nline3\nline4\n"

	out, err := toolWriteFile(ctx, map[string]interface{}{"path": file, "content": content, "reason": "test"}, env)
	if err != nil {
		t.Fatalf("write_file: %v", err)
	}
	if !strings.Contains(out, "已写入文件") {
		t.Errorf("write output = %q", out)
	}
	raw, err := ioutil.ReadFile(file)
	if err != nil || string(raw) != content {
		t.Fatalf("file content mismatch: %v %q", err, raw)
	}

	// read_file with offset/limit
	out, err = toolReadFile(ctx, map[string]interface{}{"path": file, "offset": 2, "limit": 2}, env)
	if err != nil {
		t.Fatalf("read_file: %v", err)
	}
	if !strings.Contains(out, "needle") || !strings.Contains(out, "line3") || strings.Contains(out, "line4") || strings.Contains(out, "line1") {
		t.Errorf("read_file range unexpected: %q", out)
	}

	// list_dir
	out, err = toolListDir(ctx, map[string]interface{}{"path": filepath.Join(env.WorkDir, "sub")}, env)
	if err != nil {
		t.Fatalf("list_dir: %v", err)
	}
	if !strings.Contains(out, "demo.conf") {
		t.Errorf("list_dir output = %q", out)
	}

	// search_files
	out, err = toolSearchFiles(ctx, map[string]interface{}{"path": env.WorkDir, "query": "NEEDLE", "filename": "*.conf"}, env)
	if err != nil {
		t.Fatalf("search_files: %v", err)
	}
	if !strings.Contains(out, "demo.conf:2:") || !strings.Contains(out, "needle") {
		t.Errorf("search_files output = %q", out)
	}
	// regex 大小写敏感
	out, err = toolSearchFiles(ctx, map[string]interface{}{"path": env.WorkDir, "query": "NEEDLE", "ignore_case": false}, env)
	if err != nil {
		t.Fatalf("search_files: %v", err)
	}
	if !strings.Contains(out, "未找到") {
		t.Errorf("case-sensitive search should not match: %q", out)
	}

	// write_report 保存到 U 盘数据目录
	out, err = toolWriteReport(ctx, map[string]interface{}{"title": "网络排查报告", "content": "## 结论\n一切正常"}, env)
	if err != nil {
		t.Fatalf("write_report: %v", err)
	}
	entries, err := ioutil.ReadDir(app.reportsDir())
	if err != nil || len(entries) != 1 {
		t.Fatalf("reports dir: %v entries=%v", err, entries)
	}
	if !strings.HasSuffix(entries[0].Name(), ".md") || !strings.Contains(entries[0].Name(), "网络排查报告") {
		t.Errorf("report filename = %q", entries[0].Name())
	}
	reportData, _ := ioutil.ReadFile(filepath.Join(app.reportsDir(), entries[0].Name()))
	if !strings.Contains(string(reportData), "# 网络排查报告") || !strings.Contains(string(reportData), "会话 ID：session-test") {
		t.Errorf("report content = %q", reportData)
	}
	if !strings.Contains(out, app.reportsDir()) {
		t.Errorf("write_report output = %q", out)
	}
}

func TestRunShellTool(t *testing.T) {
	env, _ := newToolEnv(t)
	ctx := context.Background()

	out, err := toolRunShell(ctx, map[string]interface{}{"command": "echo hello; echo oops >&2; exit 3"}, env)
	if err != nil {
		t.Fatalf("run_shell: %v", err)
	}
	if !strings.Contains(out, "退出码: 3") || !strings.Contains(out, "hello") || !strings.Contains(out, "oops") {
		t.Errorf("run_shell output = %q", out)
	}

	// 超时终止
	start := time.Now()
	out, err = toolRunShell(ctx, map[string]interface{}{"command": "sleep 5; echo late", "timeout_sec": 1}, env)
	if err != nil {
		t.Fatalf("run_shell timeout returned error: %v", err)
	}
	if !strings.Contains(out, "超时") {
		t.Errorf("timeout output = %q", out)
	}
	if time.Since(start) > 4*time.Second {
		t.Errorf("timeout took too long: %v", time.Since(start))
	}

	// 缺少参数
	if _, err := toolRunShell(ctx, map[string]interface{}{}, env); err == nil {
		t.Error("expected error for missing command")
	}
	// 不存在的工作目录
	if _, err := toolRunShell(ctx, map[string]interface{}{"command": "pwd", "cwd": "/definitely/not/exist"}, env); err == nil {
		t.Error("expected error for bad cwd")
	}
}

func TestCappedBufferTruncation(t *testing.T) {
	b := &cappedBuffer{limit: 200}
	chunk := strings.Repeat("x", 100)
	for i := 0; i < 10; i++ {
		_, _ = b.Write([]byte(chunk))
	}
	if b.total != 1000 {
		t.Errorf("total = %d", b.total)
	}
	out := b.StringTruncated(100)
	if !strings.Contains(out, "省略") || !strings.Contains(out, "共 1000 字节") {
		t.Errorf("truncated output = %q", out)
	}
	if len(out) > 400 {
		t.Errorf("truncated output too long: %d", len(out))
	}
	// UTF-8 边界安全
	b2 := &cappedBuffer{limit: 400}
	_, _ = b2.Write([]byte(strings.Repeat("你好世界", 50)))
	out2 := b2.StringTruncated(60)
	if !strings.Contains(out2, "省略") {
		t.Errorf("expected truncation marker: %q", out2)
	}
}

func TestSystemInfoAndNetworkTools(t *testing.T) {
	env, _ := newToolEnv(t)
	ctx := context.Background()
	out, err := toolSystemInfo(ctx, nil, env)
	if err != nil {
		t.Fatal(err)
	}
	for _, kw := range []string{"主机名", "内核版本", "CPU 架构", "磁盘使用情况"} {
		if !strings.Contains(out, kw) {
			t.Errorf("system info missing %q:\n%s", kw, out)
		}
	}
	netOut, err := toolNetworkInfo(ctx, nil, env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(netOut, "##") {
		t.Errorf("network info unexpected: %q", netOut)
	}
	procOut, err := toolGetProcesses(ctx, map[string]interface{}{"limit": 5}, env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(procOut, "进程列表") {
		t.Errorf("processes output = %q", procOut)
	}
}

func TestGetLogsFile(t *testing.T) {
	env, _ := newToolEnv(t)
	logPath := filepath.Join(env.WorkDir, "app.log")
	var sb strings.Builder
	for i := 0; i < 30; i++ {
		sb.WriteString("log line\n")
	}
	sb.WriteString("last line here\n")
	if err := ioutil.WriteFile(logPath, []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := toolGetLogs(context.Background(), map[string]interface{}{"source": "file", "path": logPath, "lines": 3}, env)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "last line here") || strings.Count(out, "log line") > 3 {
		t.Errorf("tail output = %q", out)
	}
	if _, err := toolGetLogs(context.Background(), map[string]interface{}{"source": "nope"}, env); err == nil {
		t.Error("expected error for unsupported source")
	}
}

func TestConfigSaveLoadAndValidation(t *testing.T) {
	home := testTempDir(t)
	cfg, exists, err := loadConfig(home)
	if err != nil || exists {
		t.Fatalf("expected missing config: exists=%v err=%v", exists, err)
	}
	if cfg.Provider != "deepseek" || cfg.PermissionMode != ModeAsk || cfg.APIFmt != FormatOpenAI || cfg.Theme != ThemeDark {
		t.Errorf("defaults unexpected: %+v", cfg)
	}
	cfg.Provider = "glm"
	cfg.BaseURL = "https://open.bigmodel.cn/api/paas/v4"
	cfg.Model = "glm-4.6"
	cfg.APIKey = "secret-key"
	cfg.PermissionMode = ModeAuto
	cfg.Theme = ThemeLight
	if err := saveConfig(home, cfg); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(configPath(home))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("config perms = %o, want 600", st.Mode().Perm())
	}
	loaded, exists, err := loadConfig(home)
	if err != nil || !exists {
		t.Fatalf("loadConfig: exists=%v err=%v", exists, err)
	}
	if loaded.APIKey != "secret-key" || loaded.Model != "glm-4.6" || loaded.PermissionMode != ModeAuto || loaded.Theme != ThemeLight {
		t.Errorf("loaded = %+v", loaded)
	}
	// 非法主题回退为深色
	badTheme := defaultConfig()
	badTheme.Theme = "neon"
	badTheme.normalize()
	if badTheme.Theme != ThemeDark {
		t.Errorf("invalid theme not normalized: %q", badTheme.Theme)
	}
	if loaded.needsSetup() {
		t.Error("configured config should not need setup")
	}

	// 校验
	bad := Config{APIFmt: FormatOpenAI, BaseURL: "not a url", Model: "m"}
	if err := bad.validateForChat(); err == nil {
		t.Error("expected invalid base url error")
	}
	local := Config{APIFmt: FormatOpenAI, BaseURL: "http://127.0.0.1:11434/v1", Model: "qwen3:8b"}
	if err := local.validateForChat(); err != nil {
		t.Errorf("local config should validate without key: %v", err)
	}
	if local.needsSetup() {
		t.Error("local ollama config should not need setup")
	}
	withProxy := Config{APIFmt: FormatOpenAI, BaseURL: "https://api.openai.com/v1", Model: "gpt-5", APIKey: "k", Proxy: "127.0.0.1:7890"}
	if err := withProxy.validateForChat(); err != nil {
		t.Errorf("proxy without scheme should be accepted: %v", err)
	}
	e2eNeed := defaultConfig()
	e2eNeed.APIKey = ""
	if !e2eNeed.needsSetup() {
		t.Error("default config without key should need setup")
	}
}

func TestPrepareOpenAIRequestShape(t *testing.T) {
	msgs := []ChatMessage{
		{Role: "user", Content: "hi"},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "c1", Name: "run_shell", Arguments: `{"command":"ls"}`}}},
		{Role: "tool", ToolCallID: "c1", Name: "run_shell", Content: "ok"},
	}
	out := openAIMessages("sys", msgs)
	if len(out) != 4 {
		t.Fatalf("len = %d", len(out))
	}
	if out[0]["role"] != "system" || out[0]["content"] != "sys" {
		t.Errorf("system msg = %+v", out[0])
	}
	tcs, ok := out[2]["tool_calls"].([]map[string]interface{})
	if !ok || len(tcs) != 1 || tcs[0]["id"] != "c1" {
		t.Errorf("tool_calls = %+v", out[2]["tool_calls"])
	}
	if out[3]["role"] != "tool" || out[3]["tool_call_id"] != "c1" {
		t.Errorf("tool msg = %+v", out[3])
	}
	raw, _ := json.Marshal(out)
	if !strings.Contains(string(raw), `"arguments":"{\"command\":\"ls\"}"`) {
		t.Errorf("arguments not serialized as JSON string: %s", raw)
	}
}
