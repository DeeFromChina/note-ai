package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const LLMConfigFileName = "llm_config.json"

type LLMConfig struct {
	APIKey         string `json:"api_key"`
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	MaxTokens      int    `json:"max_tokens,omitempty"`
}

type LLMConfigStore struct {
	path string
}

func NewLLMConfigStore(dataDir string) *LLMConfigStore {
	return &LLMConfigStore{path: filepath.Join(dataDir, LLMConfigFileName)}
}

func (s *LLMConfigStore) Path() string {
	return s.path
}

func (s *LLMConfigStore) Load() (LLMConfig, bool) {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return LLMConfig{}, false
	}
	var config LLMConfig
	if err := json.Unmarshal(raw, &config); err != nil {
		return LLMConfig{}, false
	}
	if strings.TrimSpace(config.APIKey) == "" {
		return LLMConfig{}, false
	}
	return config, true
}

func (s *LLMConfigStore) Save(config LLMConfig) error {
	return writeJSON(s.path, config)
}

func (s *LLMConfigStore) Clear() error {
	if err := os.Remove(s.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
