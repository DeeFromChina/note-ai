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
	SingleUser     bool
	// PluginCenterURL 是插件中心地址（如 https://plugins.example.com）。
	// 为空时宿主只支持本地包与用户手填地址安装。
	PluginCenterURL string
	// PluginCenterPubKey 是校验中心目录签名用的 ed25519 公钥（base64 编码的 32 字节原始公钥）。
	// 为空时中心安装一律拒绝（fail closed），避免「没配公钥就当中心可信」。
	PluginCenterPubKey string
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

	return Settings{
		APIKey:             os.Getenv("LLM_API_KEY"),
		BaseURL:            baseURL,
		Model:              modelName,
		TimeoutSeconds:     timeout,
		MaxTokens:          maxTokens,
		DataDir:            dataDirValue,
		SingleUser:         envFlag("NOTE_AI_SINGLE_USER", false),
		PluginCenterURL:    strings.TrimSpace(os.Getenv("NOTE_AI_PLUGIN_CENTER_URL")),
		PluginCenterPubKey: strings.TrimSpace(os.Getenv("NOTE_AI_PLUGIN_CENTER_PUBKEY")),
	}
}

func envFlag(name string, fallback bool) bool {
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return fallback
}
