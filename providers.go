package main

import "strings"

// ModelDefaults 是单个模型默认的上下文窗口与最大输出 tokens。
// 界面添加/切换模型时会自动填入这两个值，用户仍可在设置或 config.json 中覆盖。
type ModelDefaults struct {
	ContextWindow   int `json:"contextWindow"`
	MaxOutputTokens int `json:"maxOutputTokens"`
}

var fallbackModelDefaults = ModelDefaults{ContextWindow: 128000, MaxOutputTokens: 8192}

func md(contextWindow, maxOutputTokens int) ModelDefaults {
	return ModelDefaults{ContextWindow: contextWindow, MaxOutputTokens: maxOutputTokens}
}

// ProviderPreset 是界面中可一键填入的服务商预设。
// 模型名仅作为输入建议（datalist），用户可以自由修改为服务商最新的模型名。
type ProviderPreset struct {
	ID            string                   `json:"id"`
	Name          string                   `json:"name"`
	APIFmt        string                   `json:"apiFormat"`
	BaseURL       string                   `json:"baseUrl"`
	Models        []string                 `json:"models"`
	ModelDefaults map[string]ModelDefaults `json:"modelDefaults,omitempty"`
	Defaults      ModelDefaults            `json:"defaults"`
	Note          string                   `json:"note"`
	KeyURL        string                   `json:"keyUrl"`
}

func providerPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			ID:      "deepseek",
			Name:    "DeepSeek 深度求索",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.deepseek.com/v1",
			Models:  []string{"deepseek-chat", "deepseek-reasoner"},
			ModelDefaults: map[string]ModelDefaults{
				"deepseek-chat":     md(128000, 8192),
				"deepseek-reasoner": md(128000, 65536),
			},
			Defaults: md(128000, 8192),
			Note:     "官方 OpenAI 兼容地址。另提供 Anthropic 兼容地址：https://api.deepseek.com/anthropic（格式选 Anthropic）。",
			KeyURL:   "https://platform.deepseek.com/api_keys",
		},
		{
			ID:      "glm",
			Name:    "智谱 GLM",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://open.bigmodel.cn/api/paas/v4",
			Models:  []string{"glm-4.6", "glm-4.5", "glm-4.5-air", "glm-4-flash"},
			ModelDefaults: map[string]ModelDefaults{
				"glm-4.6":     md(200000, 65536),
				"glm-4.5":     md(128000, 16384),
				"glm-4.5-air": md(128000, 16384),
				"glm-4-flash": md(128000, 8192),
			},
			Defaults: md(128000, 8192),
			Note:     "智谱开放平台 OpenAI 兼容地址。Anthropic 兼容地址：https://open.bigmodel.cn/api/anthropic（格式选 Anthropic）。",
			KeyURL:   "https://open.bigmodel.cn/usercenter/apikeys",
		},
		{
			ID:      "kimi",
			Name:    "Kimi / Moonshot",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.moonshot.cn/v1",
			Models:  []string{"kimi-k2-turbo-preview", "kimi-k2-0711-preview", "moonshot-v1-8k", "moonshot-v1-32k", "moonshot-v1-128k"},
			ModelDefaults: map[string]ModelDefaults{
				"kimi-k2-turbo-preview": md(256000, 16384),
				"kimi-k2-0711-preview":  md(128000, 16384),
				"moonshot-v1-8k":        md(8192, 4096),
				"moonshot-v1-32k":       md(32768, 8192),
				"moonshot-v1-128k":      md(131072, 8192),
			},
			Defaults: md(128000, 8192),
			Note:     "月之暗面开放平台 OpenAI 兼容地址。Anthropic 兼容地址：https://api.moonshot.cn/anthropic（格式选 Anthropic）。",
			KeyURL:   "https://platform.moonshot.cn/console/api-keys",
		},
		{
			ID:      "qwen",
			Name:    "通义千问 / 阿里百炼",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
			Models:  []string{"qwen-plus", "qwen-max", "qwen-turbo", "qwen-long", "qwen3-coder-plus"},
			ModelDefaults: map[string]ModelDefaults{
				"qwen-plus":        md(131072, 8192),
				"qwen-max":         md(131072, 8192),
				"qwen-turbo":       md(131072, 8192),
				"qwen-long":        md(1000000, 8192),
				"qwen3-coder-plus": md(1000000, 65536),
			},
			Defaults: md(131072, 8192),
			Note:     "阿里云百炼 OpenAI 兼容模式地址，使用百炼平台的 API Key（sk- 开头）。",
			KeyURL:   "https://bailian.console.aliyun.com/",
		},
		{
			ID:      "openai",
			Name:    "OpenAI GPT",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.openai.com/v1",
			Models:  []string{"gpt-5", "gpt-5-mini", "gpt-4.1", "gpt-4o"},
			ModelDefaults: map[string]ModelDefaults{
				"gpt-5":      md(400000, 65536),
				"gpt-5-mini": md(400000, 65536),
				"gpt-4.1":    md(1047576, 32768),
				"gpt-4o":     md(128000, 16384),
			},
			Defaults: md(128000, 16384),
			Note:     "OpenAI 官方地址；如果使用中转/代理网关，请把 Base URL 改成网关地址（同样兼容 OpenAI 格式）。",
			KeyURL:   "https://platform.openai.com/api-keys",
		},
		{
			ID:      "grok",
			Name:    "xAI Grok",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.x.ai/v1",
			Models:  []string{"grok-4", "grok-4-fast", "grok-3", "grok-3-mini"},
			ModelDefaults: map[string]ModelDefaults{
				"grok-4":      md(256000, 16384),
				"grok-4-fast": md(2000000, 16384),
				"grok-3":      md(131072, 8192),
				"grok-3-mini": md(131072, 8192),
			},
			Defaults: md(131072, 8192),
			Note:     "xAI 官方 OpenAI 兼容地址，在 console.x.ai 创建 API Key。",
			KeyURL:   "https://console.x.ai/",
		},
		{
			ID:      "anthropic",
			Name:    "Anthropic Claude",
			APIFmt:  FormatAnthropic,
			BaseURL: "https://api.anthropic.com",
			Models:  []string{"claude-sonnet-4-5", "claude-opus-4-1", "claude-haiku-4-5"},
			ModelDefaults: map[string]ModelDefaults{
				"claude-sonnet-4-5": md(200000, 64000),
				"claude-opus-4-1":   md(200000, 32000),
				"claude-haiku-4-5":  md(200000, 64000),
			},
			Defaults: md(200000, 32000),
			Note:     "Anthropic 官方 Messages API（格式选 Anthropic）。",
			KeyURL:   "https://console.anthropic.com/settings/keys",
		},
		{
			ID:      "ollama",
			Name:    "Ollama 本地模型（离线兜底）",
			APIFmt:  FormatOpenAI,
			BaseURL: "http://127.0.0.1:11434/v1",
			Models:  []string{"qwen3:8b", "deepseek-r1:8b", "llama3.1:8b"},
			ModelDefaults: map[string]ModelDefaults{
				"qwen3:8b":       md(32768, 8192),
				"deepseek-r1:8b": md(32768, 8192),
				"llama3.1:8b":    md(32768, 8192),
			},
			Defaults: md(32768, 8192),
			Note:     "本机已安装 Ollama 时可用，无需 API Key（本地地址允许留空）。请先在目标机执行 ollama serve 并拉取模型。",
			KeyURL:   "",
		},
		{
			ID:       "custom",
			Name:     "自定义接口",
			APIFmt:   FormatOpenAI,
			BaseURL:  "",
			Models:   nil,
			Defaults: md(128000, 8192),
			Note:     "任意 OpenAI 兼容（/chat/completions）或 Anthropic（/v1/messages）接口。OpenAI 格式的 Base URL 一般要写到 /v1。",
			KeyURL:   "",
		},
	}
}

func matchModelDefaults(model string, table map[string]ModelDefaults) (ModelDefaults, bool) {
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" || len(table) == 0 {
		return ModelDefaults{}, false
	}
	bestKey := ""
	var best ModelDefaults
	for k, v := range table {
		lk := strings.ToLower(strings.TrimSpace(k))
		if lk == "" {
			continue
		}
		if m == lk || strings.HasPrefix(m, lk) {
			if len(lk) > len(bestKey) {
				bestKey = lk
				best = v
			}
		}
	}
	if bestKey == "" {
		return ModelDefaults{}, false
	}
	return best, true
}

// lookupModelDefaults 按服务商预设与模型名查找默认上下文窗口/最大输出。
// 先匹配当前服务商，再跨服务商匹配常见模型名；都未命中时使用服务商默认值。
func lookupModelDefaults(providerID, model string) ModelDefaults {
	presets := providerPresets()
	var cur *ProviderPreset
	for i := range presets {
		if presets[i].ID == providerID {
			cur = &presets[i]
			break
		}
	}
	if cur != nil {
		if d, ok := matchModelDefaults(model, cur.ModelDefaults); ok {
			return d
		}
	}
	for i := range presets {
		if d, ok := matchModelDefaults(model, presets[i].ModelDefaults); ok {
			return d
		}
	}
	if cur != nil && (cur.Defaults.ContextWindow > 0 || cur.Defaults.MaxOutputTokens > 0) {
		return cur.Defaults
	}
	return fallbackModelDefaults
}
