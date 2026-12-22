package main

// ProviderPreset 是界面中可一键填入的服务商预设。
// 模型名仅作为输入建议（datalist），用户可以自由修改为服务商最新的模型名。
type ProviderPreset struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	APIFmt  string   `json:"apiFormat"`
	BaseURL string   `json:"baseUrl"`
	Models  []string `json:"models"`
	Note    string   `json:"note"`
	KeyURL  string   `json:"keyUrl"`
}

func providerPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			ID:      "deepseek",
			Name:    "DeepSeek 深度求索",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.deepseek.com/v1",
			Models:  []string{"deepseek-chat", "deepseek-reasoner"},
			Note:    "官方 OpenAI 兼容地址。另提供 Anthropic 兼容地址：https://api.deepseek.com/anthropic（格式选 Anthropic）。",
			KeyURL:  "https://platform.deepseek.com/api_keys",
		},
		{
			ID:      "glm",
			Name:    "智谱 GLM",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://open.bigmodel.cn/api/paas/v4",
			Models:  []string{"glm-4.6", "glm-4.5", "glm-4.5-air", "glm-4-flash"},
			Note:    "智谱开放平台 OpenAI 兼容地址。Anthropic 兼容地址：https://open.bigmodel.cn/api/anthropic（格式选 Anthropic）。",
			KeyURL:  "https://open.bigmodel.cn/usercenter/apikeys",
		},
		{
			ID:      "kimi",
			Name:    "Kimi / Moonshot",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.moonshot.cn/v1",
			Models:  []string{"kimi-k2-turbo-preview", "kimi-k2-0711-preview", "moonshot-v1-8k", "moonshot-v1-32k", "moonshot-v1-128k"},
			Note:    "月之暗面开放平台 OpenAI 兼容地址。Anthropic 兼容地址：https://api.moonshot.cn/anthropic（格式选 Anthropic）。",
			KeyURL:  "https://platform.moonshot.cn/console/api-keys",
		},
		{
			ID:      "qwen",
			Name:    "通义千问 / 阿里百炼",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
			Models:  []string{"qwen-plus", "qwen-max", "qwen-turbo", "qwen-long", "qwen3-coder-plus"},
			Note:    "阿里云百炼 OpenAI 兼容模式地址，使用百炼平台的 API Key（sk- 开头）。",
			KeyURL:  "https://bailian.console.aliyun.com/",
		},
		{
			ID:      "openai",
			Name:    "OpenAI GPT",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.openai.com/v1",
			Models:  []string{"gpt-5", "gpt-5-mini", "gpt-4.1", "gpt-4o"},
			Note:    "OpenAI 官方地址；如果使用中转/代理网关，请把 Base URL 改成网关地址（同样兼容 OpenAI 格式）。",
			KeyURL:  "https://platform.openai.com/api-keys",
		},
		{
			ID:      "grok",
			Name:    "xAI Grok",
			APIFmt:  FormatOpenAI,
			BaseURL: "https://api.x.ai/v1",
			Models:  []string{"grok-4", "grok-4-fast", "grok-3", "grok-3-mini"},
			Note:    "xAI 官方 OpenAI 兼容地址，在 console.x.ai 创建 API Key。",
			KeyURL:  "https://console.x.ai/",
		},
		{
			ID:      "anthropic",
			Name:    "Anthropic Claude",
			APIFmt:  FormatAnthropic,
			BaseURL: "https://api.anthropic.com",
			Models:  []string{"claude-sonnet-4-5", "claude-opus-4-1", "claude-haiku-4-5"},
			Note:    "Anthropic 官方 Messages API（格式选 Anthropic）。",
			KeyURL:  "https://console.anthropic.com/settings/keys",
		},
		{
			ID:      "ollama",
			Name:    "Ollama 本地模型（离线兜底）",
			APIFmt:  FormatOpenAI,
			BaseURL: "http://127.0.0.1:11434/v1",
			Models:  []string{"qwen3:8b", "deepseek-r1:8b", "llama3.1:8b"},
			Note:    "本机已安装 Ollama 时可用，无需 API Key（本地地址允许留空）。请先在目标机执行 ollama serve 并拉取模型。",
			KeyURL:  "",
		},
		{
			ID:      "custom",
			Name:    "自定义接口",
			APIFmt:  FormatOpenAI,
			BaseURL: "",
			Models:  nil,
			Note:    "任意 OpenAI 兼容（/chat/completions）或 Anthropic（/v1/messages）接口。OpenAI 格式的 Base URL 一般要写到 /v1。",
			KeyURL:  "",
		},
	}
}
