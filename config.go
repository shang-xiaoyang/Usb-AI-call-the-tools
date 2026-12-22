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
)

// Config 保存在 U 盘根目录的 config.json 中，界面里的设置会实时写回这里。
type Config struct {
	Provider          string `json:"provider"`
	APIFmt            string `json:"apiFormat"` // openai | anthropic
	BaseURL           string `json:"baseUrl"`
	Model             string `json:"model"`
	APIKey            string `json:"apiKey"`
	Proxy             string `json:"proxy"`
	SkipTLSVerify     bool   `json:"skipTlsVerify"`
	PermissionMode    string `json:"permissionMode"` // readonly | ask | auto | full
	Theme             string `json:"theme"`          // dark | light
	MaxToolRounds     int    `json:"maxToolRounds"`
	RequestTimeoutSec int    `json:"requestTimeoutSec"`
	ShellTimeoutSec   int    `json:"shellTimeoutSec"`
	MaxOutputChars    int    `json:"maxOutputChars"`
	ContextCharBudget int    `json:"contextCharBudget"`
	MaxTokens         int    `json:"maxTokens"`
}

func defaultConfig() Config {
	return Config{
		Provider:          "deepseek",
		APIFmt:            FormatOpenAI,
		BaseURL:           "https://api.deepseek.com/v1",
		Model:             "deepseek-chat",
		PermissionMode:    ModeAsk,
		Theme:             ThemeDark,
		MaxToolRounds:     25,
		RequestTimeoutSec: 180,
		ShellTimeoutSec:   60,
		MaxOutputChars:    16000,
		ContextCharBudget: 100000,
		MaxTokens:         8192,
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

func clampInt(v *int, lo, hi int) {
	if *v < lo {
		*v = lo
	}
	if *v > hi {
		*v = hi
	}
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
	clampInt(&c.MaxToolRounds, 1, 100)
	clampInt(&c.RequestTimeoutSec, 10, 1800)
	clampInt(&c.ShellTimeoutSec, 1, 300)
	clampInt(&c.MaxOutputChars, 1000, 100000)
	clampInt(&c.ContextCharBudget, 4000, 2000000)
	clampInt(&c.MaxTokens, 256, 65536)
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
