package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// App 持有配置、活动任务与确认通道等全局状态。
type App struct {
	home    string
	workDir string
	version string

	cfgMu      sync.RWMutex
	cfg        Config
	cfgWarning string

	runMu  sync.Mutex
	active map[string]*runState

	confirmMu sync.Mutex
	confirms  map[string]chan bool
}

type runState struct {
	cancel    context.CancelFunc
	sessionID string
	started   time.Time
}

func NewApp(home, version string) (*App, error) {
	absHome, err := filepath.Abs(home)
	if err != nil {
		absHome = home
	}
	if err := os.MkdirAll(absHome, 0o755); err != nil {
		return nil, fmt.Errorf("无法创建数据目录 %s: %w", absHome, err)
	}
	a := &App{
		home:     absHome,
		version:  version,
		active:   map[string]*runState{},
		confirms: map[string]chan bool{},
	}
	a.workDir, _ = os.Getwd()
	cfg, _, loadErr := loadConfig(absHome)
	a.cfg = cfg
	if loadErr != nil {
		a.cfgWarning = loadErr.Error()
	}
	if err := a.ensureDataDirs(); err != nil {
		return nil, fmt.Errorf("无法初始化数据目录: %w", err)
	}
	return a, nil
}

func (a *App) getConfig() Config {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

func (a *App) getWarning() string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfgWarning
}

// setConfig 校验并保存配置（界面点击“保存”时调用）。
func (a *App) setConfig(cfg Config) (Config, error) {
	cfg.normalize()
	if err := cfg.validateForChat(); err != nil {
		return Config{}, err
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if err := saveConfig(a.home, cfg); err != nil {
		return Config{}, fmt.Errorf("保存配置失败: %w", err)
	}
	a.cfg = cfg
	a.cfgWarning = ""
	return cfg, nil
}

// setMode 仅切换权限模式并持久化。
func (a *App) setMode(mode string) (Config, error) {
	if !validMode(mode) {
		return Config{}, errors.New("无效的权限模式")
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	cfg := a.cfg
	cfg.PermissionMode = mode
	cfg.normalize()
	if err := saveConfig(a.home, cfg); err != nil {
		return Config{}, fmt.Errorf("保存配置失败: %w", err)
	}
	a.cfg = cfg
	return cfg, nil
}

// setReasoningEffort 切换模型思考强度并持久化。
func (a *App) setReasoningEffort(effort string) (Config, error) {
	effort = strings.ToLower(strings.TrimSpace(effort))
	if !validReasoningEffort(effort) {
		return Config{}, errors.New("无效的思考强度（可选 default / low / medium / high / max）")
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	cfg := a.cfg
	cfg.ReasoningEffort = effort
	cfg.normalize()
	if err := saveConfig(a.home, cfg); err != nil {
		return Config{}, fmt.Errorf("保存配置失败: %w", err)
	}
	a.cfg = cfg
	return cfg, nil
}

// setTheme 仅切换界面主题并持久化。
func (a *App) setTheme(theme string) (Config, error) {
	theme = strings.ToLower(strings.TrimSpace(theme))
	if !validTheme(theme) {
		return Config{}, errors.New("无效的主题（可选 dark / light）")
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	cfg := a.cfg
	cfg.Theme = theme
	cfg.normalize()
	if err := saveConfig(a.home, cfg); err != nil {
		return Config{}, fmt.Errorf("保存配置失败: %w", err)
	}
	a.cfg = cfg
	return cfg, nil
}

// setActiveModel 切换当前使用的模型档案并持久化。
func (a *App) setActiveModel(id string) (Config, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return Config{}, errors.New("缺少模型配置 ID")
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	cfg := a.cfg
	idx := -1
	for i := range cfg.Models {
		if cfg.Models[i].ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Config{}, errors.New("模型配置不存在")
	}
	mp := cfg.Models[idx]
	cfg.ActiveModelID = id
	cfg.Provider = mp.Provider
	cfg.APIFmt = mp.APIFmt
	cfg.BaseURL = mp.BaseURL
	cfg.Model = mp.Model
	cfg.APIKey = mp.APIKey
	cfg.ContextWindow = mp.ContextWindow
	cfg.MaxTokens = mp.MaxTokens
	cfg.normalize()
	if err := saveConfig(a.home, cfg); err != nil {
		return Config{}, fmt.Errorf("保存配置失败: %w", err)
	}
	a.cfg = cfg
	a.cfgWarning = ""
	return cfg, nil
}

func (a *App) beginRun(sessionID string, cancel context.CancelFunc) (*runState, error) {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if _, exists := a.active[sessionID]; exists {
		return nil, errors.New("当前会话已有任务正在执行，请先等待完成或点击“停止”")
	}
	rs := &runState{cancel: cancel, sessionID: sessionID, started: time.Now()}
	a.active[sessionID] = rs
	return rs, nil
}

func (a *App) endRun(rs *runState) {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if cur, ok := a.active[rs.sessionID]; ok && cur == rs {
		delete(a.active, rs.sessionID)
	}
}

// stopRun 停止指定会话的任务；sessionID 为空时停止全部正在运行的任务。
func (a *App) stopRun(sessionID string) bool {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	if sessionID != "" {
		if rs, ok := a.active[sessionID]; ok {
			rs.cancel()
			return true
		}
		return false
	}
	stopped := false
	for _, rs := range a.active {
		rs.cancel()
		stopped = true
	}
	return stopped
}

func (a *App) isRunning() bool {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	return len(a.active) > 0
}

func (a *App) sessionRunning(id string) bool {
	a.runMu.Lock()
	defer a.runMu.Unlock()
	_, ok := a.active[id]
	return ok
}

func (a *App) askConfirm(ctx context.Context, emit func(Event), req ConfirmRequest) bool {
	id := "cfm_" + randomHex(8)
	ch := make(chan bool, 1)
	a.confirmMu.Lock()
	a.confirms[id] = ch
	a.confirmMu.Unlock()
	defer func() {
		a.confirmMu.Lock()
		delete(a.confirms, id)
		a.confirmMu.Unlock()
	}()
	emit(Event{
		Type:       "confirm_request",
		ConfirmID:  id,
		ToolCallID: req.ToolCallID,
		Tool:       req.Tool,
		Summary:    req.Summary,
		Details:    req.Details,
		Level:      req.Level,
	})
	timer := time.NewTimer(10 * time.Minute)
	defer timer.Stop()
	approved := false
	select {
	case approved = <-ch:
	case <-ctx.Done():
		approved = false
	case <-timer.C:
		approved = false
	}
	emit(Event{Type: "confirm_resolved", ConfirmID: id, Approved: &approved})
	return approved
}

func (a *App) resolveConfirm(id string, approved bool) bool {
	a.confirmMu.Lock()
	ch, ok := a.confirms[id]
	a.confirmMu.Unlock()
	if !ok {
		return false
	}
	select {
	case ch <- approved:
	default:
	}
	return true
}

// ---------------------------------------------------------------------------
// HTTP 路由
// ---------------------------------------------------------------------------

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/providers", a.handleProviders)
	mux.HandleFunc("/api/config", a.handleConfig)
	mux.HandleFunc("/api/active-model", a.handleActiveModel)
	mux.HandleFunc("/api/open-path", a.handleOpenPath)
	mux.HandleFunc("/api/mode", a.handleMode)
	mux.HandleFunc("/api/theme", a.handleTheme)
	mux.HandleFunc("/api/reasoning-effort", a.handleReasoningEffort)
	mux.HandleFunc("/api/test", a.handleTest)
	mux.HandleFunc("/api/models", a.handleModels)
	mux.HandleFunc("/api/sessions", a.handleSessions)
	mux.HandleFunc("/api/sessions/", a.handleSession)
	mux.HandleFunc("/api/attachments/", a.handleAttachment)
	mux.HandleFunc("/api/chat", a.handleChat)
	mux.HandleFunc("/api/confirm", a.handleConfirm)
	mux.HandleFunc("/api/stop", a.handleStop)
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("/", a.handleStatic)
	return a.withHeaders(mux)
}

func (a *App) withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]interface{}{"error": msg})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst interface{}, maxBytes int64) error {
	if ct := strings.ToLower(r.Header.Get("Content-Type")); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return errors.New("Content-Type 必须是 application/json")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		// Go 1.13 没有导出的 http.MaxBytesError，按错误文本兼容各版本
		if strings.Contains(err.Error(), "request body too large") {
			return fmt.Errorf("请求体过大（上限 %d MB）", maxBytes/1024/1024)
		}
		if errors.Is(err, io.EOF) {
			return errors.New("请求体为空")
		}
		return fmt.Errorf("请求 JSON 解析失败: %v", err)
	}
	return nil
}

func (a *App) configResponse(cfg Config) map[string]interface{} {
	return map[string]interface{}{
		"config": cfg,
		"meta": map[string]interface{}{
			"home":       a.home,
			"dataDir":    filepath.Join(a.home, "data"),
			"configPath": configPath(a.home),
			"workDir":    a.workDir,
			"version":    a.version,
			"platform":   runtime.GOOS + "/" + runtime.GOARCH,
			"needsSetup": cfg.needsSetup(),
			"running":    a.isRunning(),
			"warning":    a.getWarning(),
		},
	}
}

func (a *App) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" || p == "." {
		p = "index.html"
	}
	if strings.Contains(p, "/") {
		http.NotFound(w, r)
		return
	}
	var ct string
	switch path.Ext(p) {
	case ".html":
		ct = "text/html; charset=utf-8"
	case ".css":
		ct = "text/css; charset=utf-8"
	case ".js":
		ct = "text/javascript; charset=utf-8"
	default:
		http.NotFound(w, r)
		return
	}
	data, ok := webAsset(p)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func (a *App) handleProviders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"providers": providerPresets()})
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, a.configResponse(a.getConfig()))
	case http.MethodPost:
		var cfg Config
		if err := decodeJSON(w, r, &cfg, 1<<20); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if strings.TrimSpace(cfg.BaseURL) == "" {
			writeErr(w, http.StatusBadRequest, "请填写 API 地址（Base URL）")
			return
		}
		if strings.TrimSpace(cfg.Model) == "" {
			writeErr(w, http.StatusBadRequest, "请填写模型名称")
			return
		}
		saved, err := a.setConfig(cfg)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, a.configResponse(saved))
	default:
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 GET/POST")
	}
}

func (a *App) handleMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(w, r, &req, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := a.setMode(req.Mode)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.configResponse(cfg))
}

func (a *App) handleReasoningEffort(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Effort string `json:"effort"`
	}
	if err := decodeJSON(w, r, &req, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := a.setReasoningEffort(req.Effort)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.configResponse(cfg))
}

func (a *App) handleTheme(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Theme string `json:"theme"`
	}
	if err := decodeJSON(w, r, &req, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := a.setTheme(req.Theme)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.configResponse(cfg))
}

func (a *App) handleTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var cfg Config
	if err := decodeJSON(w, r, &cfg, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// 测试连接针对表单当前填写的接口参数，不套用已保存的多模型激活配置。
	cfg.Models = nil
	cfg.ActiveModelID = ""
	cfg.normalize()
	reply, latencyMs, err := TestConnection(cfg)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": false, "message": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "reply": reply, "latencyMs": latencyMs, "message": "连接成功"})
}

func (a *App) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var cfg Config
	if err := decodeJSON(w, r, &cfg, 1<<20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg.Models = nil
	cfg.ActiveModelID = ""
	cfg.normalize()
	models, err := FetchModels(cfg)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "models": models})
}

func (a *App) handleActiveModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(w, r, &req, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cfg, err := a.setActiveModel(req.ID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, a.configResponse(cfg))
}

func (a *App) handleSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	list, err := a.listSessions()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取会话列表失败: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"sessions": list})
}

func (a *App) handleSession(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	id = strings.Trim(id, "/")
	if id == "" || strings.Contains(id, "/") {
		writeErr(w, http.StatusBadRequest, "缺少会话 ID")
		return
	}
	switch r.Method {
	case http.MethodGet:
		s, err := a.loadSession(id)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeErr(w, http.StatusNotFound, "会话不存在")
				return
			}
			writeErr(w, http.StatusInternalServerError, "读取会话失败: "+err.Error())
			return
		}
		if s.Messages == nil {
			s.Messages = []ChatMessage{}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"session": map[string]interface{}{
				"id":        s.ID,
				"title":     s.Title,
				"createdAt": s.CreatedAt,
				"messages":  s.Messages,
			},
		})
	case http.MethodPatch:
		if a.sessionRunning(id) {
			writeErr(w, http.StatusConflict, "当前会话正在执行任务，无法重命名")
			return
		}
		var req struct {
			Title string `json:"title"`
		}
		if err := decodeJSON(w, r, &req, 1<<16); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		title := strings.TrimSpace(req.Title)
		if title == "" {
			writeErr(w, http.StatusBadRequest, "会话名称不能为空")
			return
		}
		if rs := []rune(title); len(rs) > 80 {
			title = string(rs[:80])
		}
		s, err := a.renameSession(id, title)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeErr(w, http.StatusNotFound, "会话不存在")
				return
			}
			writeErr(w, http.StatusInternalServerError, "重命名会话失败: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"ok": true,
			"session": map[string]interface{}{
				"id":    s.ID,
				"title": s.Title,
			},
		})
	case http.MethodDelete:
		if a.sessionRunning(id) {
			writeErr(w, http.StatusConflict, "当前会话正在执行任务，无法删除")
			return
		}
		if err := a.deleteSession(id); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeErr(w, http.StatusNotFound, "会话不存在")
				return
			}
			writeErr(w, http.StatusInternalServerError, "删除会话失败: "+err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
	default:
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 GET/PATCH/DELETE")
	}
}

func (a *App) handleOpenPath(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		Target string `json:"target"`
	}
	if err := decodeJSON(w, r, &req, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var target string
	switch strings.ToLower(strings.TrimSpace(req.Target)) {
	case "", "data":
		target = filepath.Join(a.home, "data")
	case "reports":
		target = a.reportsDir()
	case "home", "root":
		target = a.home
	default:
		writeErr(w, http.StatusBadRequest, "不支持打开的目录类型")
		return
	}
	if st, err := os.Stat(target); err != nil || !st.IsDir() {
		writeErr(w, http.StatusNotFound, "目录不存在: "+target)
		return
	}
	if err := openPathInFileManager(target); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "path": target})
}

func openPathInFileManager(target string) error {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("当前没有图形桌面（DISPLAY / WAYLAND_DISPLAY 未设置），无法打开文件管理器")
	}
	var candidates [][]string
	switch runtime.GOOS {
	case "darwin":
		candidates = [][]string{{"open", target}}
	case "windows":
		candidates = [][]string{{"explorer", target}}
	default:
		candidates = [][]string{
			{"xdg-open", target},
			{"nautilus", target},
			{"dolphin", target},
			{"thunar", target},
			{"nemo", target},
			{"caja", target},
			{"pcmanfm", target},
		}
	}
	for _, c := range candidates {
		if len(c) == 0 {
			continue
		}
		if _, err := exec.LookPath(c[0]); err != nil {
			continue
		}
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stdout = nil
		cmd.Stderr = nil
		cmd.Stdin = nil
		if err := cmd.Start(); err == nil {
			go func(cc *exec.Cmd) { _ = cc.Wait() }(cmd)
			return nil
		}
	}
	return errors.New("未找到可用的文件管理器（xdg-open / nautilus / dolphin / thunar 等）")
}

func (a *App) handleChat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		SessionID   string                  `json:"sessionId"`
		Message     string                  `json:"message"`
		EditIndex   *int                    `json:"editIndex"`
		Attachments []ChatAttachmentRequest `json:"attachments"`
	}
	if err := decodeJSON(w, r, &req, 32<<20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" && len(req.Attachments) == 0 {
		writeErr(w, http.StatusBadRequest, "消息不能为空")
		return
	}
	cfg := a.getConfig()
	if err := cfg.validateForChat(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		writeErr(w, http.StatusInternalServerError, "当前连接不支持流式输出")
		return
	}
	if req.EditIndex != nil && strings.TrimSpace(req.SessionID) == "" {
		writeErr(w, http.StatusBadRequest, "编辑消息需要提供会话 ID")
		return
	}

	var session *Session
	if strings.TrimSpace(req.SessionID) != "" {
		loaded, err := a.loadSession(strings.TrimSpace(req.SessionID))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				writeErr(w, http.StatusNotFound, "会话不存在")
				return
			}
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.EditIndex != nil {
			idx := *req.EditIndex
			if idx < 0 || idx >= len(loaded.Messages) {
				writeErr(w, http.StatusBadRequest, "要编辑的消息不存在")
				return
			}
			if loaded.Messages[idx].Role != "user" {
				writeErr(w, http.StatusBadRequest, "只能编辑用户消息")
				return
			}
		}
		session = loaded
	}
	attachments, err := a.resolveAttachments(req.Attachments)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	titleText := msg
	if titleText == "" && len(attachments) > 0 {
		titleText = "附件：" + attachments[0].Name
	}
	if session == nil {
		createdSess, err := a.newSession(titleText)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		session = createdSess
	}

	runCtx, cancel := context.WithCancel(r.Context())
	defer cancel()
	rs, err := a.beginRun(session.ID, cancel)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	defer a.endRun(rs)

	if req.EditIndex != nil {
		idx := *req.EditIndex
		newTitle := ""
		if idx == 0 {
			newTitle = makeSessionTitle(titleText)
		}
		if err := a.truncateSession(session, idx, newTitle); err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	userMsg := ChatMessage{Role: "user", Content: msg, Attachments: attachments, TS: nowMillis()}
	if err := a.appendMessage(session, userMsg); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	send := func(ev Event) {
		b, err := json.Marshal(ev)
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
		flusher.Flush()
	}

	// 每次请求都告知当前会话 ID/标题，便于前端立即在侧边栏显示并高亮当前会话，
	// 包括在旧会话继续追问、或后台运行期间新建/切换会话的场景。
	send(Event{Type: "session", SessionID: session.ID, Title: session.Title})

	env := &RunEnv{
		App:            a,
		SessionID:      session.ID,
		PermissionMode: cfg.PermissionMode,
		Config:         cfg,
		WorkDir:        a.workDir,
	}
	runErr := a.runAgent(runCtx, session, env, send)
	if runErr != nil {
		if r.Context().Err() != nil {
			// 浏览器主动断开，无需再写
			return
		}
		errMsg := runErr.Error()
		if errors.Is(runErr, context.Canceled) {
			errMsg = "已停止当前任务"
		}
		send(Event{Type: "error", Error: errMsg})
	}
	send(Event{Type: "done", SessionID: session.ID})
}

func (a *App) handleConfirm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		ID       string `json:"id"`
		Approved bool   `json:"approved"`
	}
	if err := decodeJSON(w, r, &req, 1<<16); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.ID == "" {
		writeErr(w, http.StatusBadRequest, "缺少确认请求 ID")
		return
	}
	if !a.resolveConfirm(req.ID, req.Approved) {
		writeErr(w, http.StatusNotFound, "确认请求不存在或已过期")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true})
}

func (a *App) handleStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req struct {
		SessionID string `json:"sessionId"`
	}
	if r.Body != nil {
		raw, err := ioutil.ReadAll(io.LimitReader(r.Body, 1<<16))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "读取请求失败")
			return
		}
		if strings.TrimSpace(string(raw)) != "" {
			if err := json.Unmarshal(raw, &req); err != nil {
				writeErr(w, http.StatusBadRequest, "请求 JSON 解析失败")
				return
			}
		}
	}
	stopped := a.stopRun(strings.TrimSpace(req.SessionID))
	writeJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "stopped": stopped})
}
