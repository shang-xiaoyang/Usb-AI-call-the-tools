package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/ioutil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	ModeReadonly = "readonly"
	ModeAsk      = "ask"
	ModeAuto     = "auto"
	ModeFull     = "full"

	FormatOpenAI    = "openai"
	FormatAnthropic = "anthropic"

	ThemeDark  = "dark"
	ThemeLight = "light"

	ReasoningCollapsed = "collapsed"
	ReasoningExpanded  = "expanded"
	ReasoningHidden    = "hidden"

	ReasoningEffortDefault = "default"
	ReasoningEffortLow     = "low"
	ReasoningEffortMedium  = "medium"
	ReasoningEffortHigh    = "high"
	ReasoningEffortMax     = "max"
)

// ModelProfile 是界面中配置的一个模型档案（可配置多个模型并快速切换）。
// Config 顶层的 provider/baseUrl/model/apiKey/contextWindow/maxTokens 始终与当前激活的档案保持一致，
// 以兼容旧版配置、CLI 与现有接口。
type ModelProfile struct {
	ID            string `json:"id"`
	Name          string `json:"name,omitempty"`
	Provider      string `json:"provider"`
	APIFmt        string `json:"apiFormat"` // openai | anthropic
	BaseURL       string `json:"baseUrl"`
	Model         string `json:"model"`
	APIKey        string `json:"apiKey"`
	ContextWindow int    `json:"contextWindow,omitempty"` // 模型上下文窗口（tokens）
	MaxTokens     int    `json:"maxTokens,omitempty"`     // 最大输出 tokens
}

// Config 保存在 U 盘根目录的 config.json 中，界面里的设置会实时写回这里。
type Config struct {
	Provider          string         `json:"provider"`
	APIFmt            string         `json:"apiFormat"` // openai | anthropic
	BaseURL           string         `json:"baseUrl"`
	Model             string         `json:"model"`
	APIKey            string         `json:"apiKey"`
	Proxy             string         `json:"proxy"`
	SkipTLSVerify     bool           `json:"skipTlsVerify"`
	PermissionMode    string         `json:"permissionMode"` // readonly | ask | auto | full
	Theme             string         `json:"theme"`          // dark | light
	MaxToolRounds     int            `json:"maxToolRounds"`  // 0 表示不限制
	RequestTimeoutSec int            `json:"requestTimeoutSec"`
	ShellTimeoutSec   int            `json:"shellTimeoutSec"`
	MaxOutputChars    int            `json:"maxOutputChars"`
	ContextCharBudget int            `json:"contextCharBudget,omitempty"` // 旧版字符预算，已由 contextWindow 取代，仅保留兼容读取
	ContextWindow     int            `json:"contextWindow"`               // 模型上下文窗口（tokens）
	MaxTokens         int            `json:"maxTokens"`                   // 最大输出 tokens
	ReasoningMode     string         `json:"reasoningMode"`               // collapsed | expanded | hidden
	ReasoningEffort   string         `json:"reasoningEffort"`             // default | low | medium | high | max
	Models            []ModelProfile `json:"models,omitempty"`
	ActiveModelID     string         `json:"activeModelId,omitempty"`
}

func defaultConfig() Config {
	return Config{
		Provider:          "deepseek",
		APIFmt:            FormatOpenAI,
		BaseURL:           "https://api.deepseek.com/v1",
		Model:             "deepseek-chat",
		PermissionMode:    ModeAsk,
		Theme:             ThemeDark,
		MaxToolRounds:     0, // 0 = 不限制工具调用轮数，直到模型完成任务或用户手动停止
		RequestTimeoutSec: 180,
		ShellTimeoutSec:   60,
		MaxOutputChars:    16000,
		ContextWindow:     128000,
		MaxTokens:         8192,
		ReasoningMode:     ReasoningCollapsed,
		ReasoningEffort:   ReasoningEffortDefault,
	}
}

func validMode(m string) bool {
	switch m {
	case ModeReadonly, ModeAsk, ModeAuto, ModeFull:
		return true
	}
	return false
}

func validFormat(f string) bool {
	return f == FormatOpenAI || f == FormatAnthropic
}

func validTheme(t string) bool {
	return t == ThemeDark || t == ThemeLight
}

func validReasoningMode(m string) bool {
	switch m {
	case ReasoningCollapsed, ReasoningExpanded, ReasoningHidden:
		return true
	}
	return false
}

func validReasoningEffort(e string) bool {
	switch e {
	case ReasoningEffortDefault, ReasoningEffortLow, ReasoningEffortMedium, ReasoningEffortHigh, ReasoningEffortMax:
		return true
	}
	return false
}

func reasoningModeLabel(m string) string {
	switch m {
	case ReasoningExpanded:
		return "默认展开"
	case ReasoningHidden:
		return "隐藏"
	}
	return "折叠显示"
}

func clampInt(v *int, lo, hi int) {
	if *v < lo {
		*v = lo
	}
	if *v > hi {
		*v = hi
	}
}

func normalizeModelProfileFields(mp *ModelProfile) {
	mp.ID = strings.TrimSpace(mp.ID)
	mp.Name = strings.TrimSpace(mp.Name)
	mp.Provider = strings.TrimSpace(mp.Provider)
	if mp.Provider == "" {
		mp.Provider = "custom"
	}
	mp.APIFmt = strings.ToLower(strings.TrimSpace(mp.APIFmt))
	if !validFormat(mp.APIFmt) {
		mp.APIFmt = FormatOpenAI
	}
	mp.BaseURL = strings.TrimSpace(mp.BaseURL)
	mp.Model = strings.TrimSpace(mp.Model)
	mp.APIKey = strings.TrimSpace(mp.APIKey)
	defaults := lookupModelDefaults(mp.Provider, mp.Model)
	if mp.ContextWindow <= 0 {
		mp.ContextWindow = defaults.ContextWindow
	}
	if mp.MaxTokens <= 0 {
		mp.MaxTokens = defaults.MaxOutputTokens
	}
	clampInt(&mp.ContextWindow, 4000, 2000000)
	clampInt(&mp.MaxTokens, 256, 65536)
}

func (c *Config) normalize() {
	c.Provider = strings.TrimSpace(c.Provider)
	if c.Provider == "" {
		c.Provider = "custom"
	}
	c.APIFmt = strings.ToLower(strings.TrimSpace(c.APIFmt))
	if !validFormat(c.APIFmt) {
		c.APIFmt = FormatOpenAI
	}
	c.BaseURL = strings.TrimSpace(c.BaseURL)
	c.Model = strings.TrimSpace(c.Model)
	c.APIKey = strings.TrimSpace(c.APIKey)
	c.Proxy = strings.TrimSpace(c.Proxy)
	if !validMode(c.PermissionMode) {
		c.PermissionMode = ModeAsk
	}
	c.Theme = strings.ToLower(strings.TrimSpace(c.Theme))
	if !validTheme(c.Theme) {
		c.Theme = ThemeDark
	}
	// 0 = 不限制工具调用轮数；负值按 0 处理
	if c.MaxToolRounds < 0 {
		c.MaxToolRounds = 0
	}
	clampInt(&c.MaxToolRounds, 0, 10000)
	clampInt(&c.RequestTimeoutSec, 10, 1800)
	clampInt(&c.ShellTimeoutSec, 1, 300)
	clampInt(&c.MaxOutputChars, 1000, 100000)
	c.ReasoningMode = strings.ToLower(strings.TrimSpace(c.ReasoningMode))
	if !validReasoningMode(c.ReasoningMode) {
		c.ReasoningMode = ReasoningCollapsed
	}
	c.ReasoningEffort = strings.ToLower(strings.TrimSpace(c.ReasoningEffort))
	if !validReasoningEffort(c.ReasoningEffort) {
		c.ReasoningEffort = ReasoningEffortDefault
	}

	// 旧版单模型配置：未指定上下文窗口/最大输出时，优先沿用 contextCharBudget，再按模型默认值补齐。
	if len(c.Models) == 0 {
		if c.ContextWindow <= 0 && c.ContextCharBudget > 0 {
			c.ContextWindow = c.ContextCharBudget
		}
		c.Models = []ModelProfile{{
			ID:            "default",
			Provider:      c.Provider,
			APIFmt:        c.APIFmt,
			BaseURL:       c.BaseURL,
			Model:         c.Model,
			APIKey:        c.APIKey,
			ContextWindow: c.ContextWindow,
			MaxTokens:     c.MaxTokens,
		}}
		c.ActiveModelID = "default"
	}

	// 清理模型档案 ID，保证每个档案都有唯一 ID。
	seenIDs := make(map[string]bool, len(c.Models))
	for i := range c.Models {
		id := strings.TrimSpace(c.Models[i].ID)
		if id == "" || seenIDs[id] {
			for {
				id = "m_" + randomHex(4)
				if !seenIDs[id] {
					break
				}
			}
		}
		c.Models[i].ID = id
		seenIDs[id] = true
	}

	// 找到当前激活的模型档案；找不到时优先按顶层字段匹配，其次使用第一个档案。
	activeIdx := -1
	if strings.TrimSpace(c.ActiveModelID) != "" {
		for i := range c.Models {
			if c.Models[i].ID == strings.TrimSpace(c.ActiveModelID) {
				activeIdx = i
				break
			}
		}
	}
	if activeIdx < 0 {
		for i := range c.Models {
			if strings.TrimSpace(c.Models[i].Provider) == c.Provider &&
				strings.TrimSpace(c.Models[i].BaseURL) == c.BaseURL &&
				strings.TrimSpace(c.Models[i].Model) == c.Model {
				activeIdx = i
				break
			}
		}
	}
	if activeIdx < 0 {
		activeIdx = 0
	}
	c.ActiveModelID = c.Models[activeIdx].ID

	// 顶层字段始终代表当前激活模型，CLI/旧接口修改顶层字段后写回当前档案。
	c.Models[activeIdx].Provider = c.Provider
	c.Models[activeIdx].APIFmt = c.APIFmt
	c.Models[activeIdx].BaseURL = c.BaseURL
	c.Models[activeIdx].Model = c.Model
	c.Models[activeIdx].APIKey = c.APIKey
	c.Models[activeIdx].ContextWindow = c.ContextWindow
	c.Models[activeIdx].MaxTokens = c.MaxTokens

	for i := range c.Models {
		normalizeModelProfileFields(&c.Models[i])
	}
	active := c.Models[activeIdx]
	c.Provider = active.Provider
	c.APIFmt = active.APIFmt
	c.BaseURL = active.BaseURL
	c.Model = active.Model
	c.APIKey = active.APIKey
	c.ContextWindow = active.ContextWindow
	c.MaxTokens = active.MaxTokens
	if c.ContextCharBudget > 0 {
		clampInt(&c.ContextCharBudget, 4000, 2000000)
	}
}

// activeModelIndex 返回当前激活模型档案在 Models 中的下标；没有档案时返回 -1。
func (c *Config) activeModelIndex() int {
	if len(c.Models) == 0 {
		return -1
	}
	if c.ActiveModelID != "" {
		for i := range c.Models {
			if c.Models[i].ID == c.ActiveModelID {
				return i
			}
		}
	}
	return 0
}

func (c Config) validateForChat() error {
	if c.BaseURL == "" {
		return errors.New("尚未配置 API 地址（Base URL），请点击右上角设置进行配置")
	}
	if c.Model == "" {
		return errors.New("尚未配置模型名称，请点击右上角设置进行配置")
	}
	if !validFormat(c.APIFmt) {
		return fmt.Errorf("不支持的 API 格式: %s", c.APIFmt)
	}
	u, err := url.Parse(c.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("API 地址格式无效: %s（示例：https://api.deepseek.com/v1）", c.BaseURL)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("API 地址必须以 http:// 或 https:// 开头: %s", c.BaseURL)
	}
	if c.Proxy != "" {
		if _, err := parseProxyURL(c.Proxy); err != nil {
			return err
		}
	}
	return nil
}

func parseProxyURL(raw string) (*url.URL, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("代理地址格式无效: %s（示例：http://127.0.0.1:7890）", raw)
	}
	if u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h" {
		return nil, fmt.Errorf("不支持的代理协议: %s", u.Scheme)
	}
	return u, nil
}

func isLocalURL(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || h == "0.0.0.0"
}

func (c Config) needsSetup() bool {
	if strings.TrimSpace(c.BaseURL) == "" || strings.TrimSpace(c.Model) == "" {
		return true
	}
	if strings.TrimSpace(c.APIKey) == "" && !isLocalURL(c.BaseURL) {
		return true
	}
	return false
}

func configPath(home string) string {
	return filepath.Join(home, "config.json")
}

// loadConfig 读取配置；文件不存在时返回默认配置。
func loadConfig(home string) (Config, bool, error) {
	cfg := defaultConfig()
	data, err := ioutil.ReadFile(configPath(home))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg.normalize()
			return cfg, false, nil
		}
		return cfg, false, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		cfg.normalize()
		return cfg, true, fmt.Errorf("config.json 解析失败，已使用默认配置: %w", err)
	}
	cfg.normalize()
	return cfg, true, nil
}

// saveConfig 原子写入配置，权限 0600（其中可能包含 API Key）。
func saveConfig(home string, cfg Config) error {
	cfg.normalize()
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	tmp := configPath(home) + ".tmp"
	if err := ioutil.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, configPath(home)); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		// 极端情况下退化为时间戳，保证 ID 仍可生成
		return fmt.Sprintf("%x", os.Getpid())
	}
	return hex.EncodeToString(b)
}

func modeLabel(mode string) string {
	switch mode {
	case ModeReadonly:
		return "只读诊断"
	case ModeAsk:
		return "询问模式"
	case ModeAuto:
		return "自主模式"
	case ModeFull:
		return "完全访问"
	}
	return mode
}

func modeDescription(mode string) string {
	switch mode {
	case ModeReadonly:
		return "仅允许读取系统信息和执行只读命令，不会修改系统；禁止写文件与修改类命令。"
	case ModeAsk:
		return "读取类内置工具自动执行；执行任意 shell 命令、写入文件前都会弹窗请你确认。"
	case ModeAuto:
		return "只读操作与只读命令自动执行；修改类命令、写入文件前弹窗确认。"
	case ModeFull:
		return "所有操作自动执行，无需确认；仍会强制拦截格式化磁盘、rm -rf / 等灾难性命令，并全程记录审计日志。"
	}
	return ""
}
