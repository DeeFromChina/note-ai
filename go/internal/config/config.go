package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Settings struct {
	APIKey         string
	BaseURL        string
	Model          string
	TimeoutSeconds int
	MaxTokens      int
	DataDir        string
	// PluginCenterURL 是插件中心地址，默认 https://showme.makelifebetter.top。
	// 环境变量 NOTE_AI_PLUGIN_CENTER_URL 可覆盖，本地联调可切 http://localhost:<端口>。
	PluginCenterURL string
	// PluginCenterPubKey 是校验中心目录签名用的 ed25519 公钥（base64 编码的 32 字节原始公钥）。
	// 默认内置线上中心的公开验签公钥（公开，无敏感信息）；环境变量 NOTE_AI_PLUGIN_CENTER_PUBKEY 可覆盖。
	// 为空时中心安装一律拒绝（fail closed），避免「没配公钥就当中心可信」。
	PluginCenterPubKey string
	// PluginCenterSubmitToken 是提交插件到插件中心时使用的鉴权令牌（X-Plugin-Token）。
	// 环境变量 NOTE_AI_PLUGIN_SUBMIT_TOKEN 覆盖；默认空（未配置时中心会拒绝提交）。
	PluginCenterSubmitToken string
}

func LoadDotEnv(path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || !strings.Contains(trimmed, "=") {
			continue
		}
		parts := strings.SplitN(trimmed, "=", 2)
		key := strings.TrimSpace(parts[0])
		value := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}

func FromEnv(projectRoot string) Settings {
	LoadDotEnv(filepath.Join(projectRoot, ".env"))

	dataDirValue := os.Getenv("NOTE_AI_DATA_DIR")
	if dataDirValue == "" {
		dataDirValue = "data"
	}
	if !filepath.IsAbs(dataDirValue) {
		dataDirValue = filepath.Join(projectRoot, dataDirValue)
	}

	timeout := 60
	if raw := os.Getenv("LLM_TIMEOUT_SECONDS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil {
			timeout = parsed
		}
	}

	baseURL := os.Getenv("LLM_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	modelName := os.Getenv("LLM_MODEL")
	if modelName == "" {
		modelName = "gpt-4o-mini"
	}

	maxTokens := 0
	if raw := os.Getenv("LLM_MAX_TOKENS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			maxTokens = parsed
		}
	}

	pluginCenterURL := strings.TrimSpace(os.Getenv("NOTE_AI_PLUGIN_CENTER_URL"))
	if pluginCenterURL == "" {
		// 默认指向线上中心；本地联调可用环境变量覆盖。
		pluginCenterURL = "https://showme.makelifebetter.top"
	}

	pluginCenterPubKey := strings.TrimSpace(os.Getenv("NOTE_AI_PLUGIN_CENTER_PUBKEY"))
	if pluginCenterPubKey == "" {
		// 默认内置线上中心的公开验签公钥（校验目录 ed25519 签名用）。
		pluginCenterPubKey = "NMdeZDkqU5Iw/F1gAalR7zFzTibz13mNaaoDXND/VSE="
	}

	return Settings{
		APIKey:                  os.Getenv("LLM_API_KEY"),
		BaseURL:                 baseURL,
		Model:                   modelName,
		TimeoutSeconds:          timeout,
		MaxTokens:               maxTokens,
		DataDir:                 dataDirValue,
		PluginCenterURL:         pluginCenterURL,
		PluginCenterPubKey:      pluginCenterPubKey,
		PluginCenterSubmitToken: strings.TrimSpace(os.Getenv("NOTE_AI_PLUGIN_SUBMIT_TOKEN")),
	}
}