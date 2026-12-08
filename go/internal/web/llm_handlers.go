package web

import (
	"net/http"
	"strings"

	"noteai/internal/config"
	"noteai/internal/llm"
	"noteai/internal/store"
)

func (s *Server) llmConfigPayload() map[string]any {
	current := s.currentLLMSettings()
	stored, ok := s.llmConfigStore.Load()
	payload := map[string]any{
		"api_key":         "",
		"base_url":        current.BaseURL,
		"model":           current.Model,
		"timeout_seconds": current.TimeoutSeconds,
		"max_tokens":      current.MaxTokens,
		"configured":      ok,
		"source":          "env",
		"path":            s.llmConfigStore.Path(),
	}
	if !ok {
		return payload
	}
	payload["api_key"] = stored.APIKey
	payload["base_url"] = stored.BaseURL
	payload["model"] = stored.Model
	if stored.TimeoutSeconds > 0 {
		payload["timeout_seconds"] = stored.TimeoutSeconds
	}
	if stored.MaxTokens > 0 {
		payload["max_tokens"] = stored.MaxTokens
	}
	payload["source"] = "file"
	return payload
}

func (s *Server) handleLLMModels(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}

	var payload struct {
		APIKey  string `json:"api_key"`
		BaseURL string `json:"base_url"`
	}
	if r.Method == http.MethodPost {
		if err := decodeJSONBody(r, &payload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
	}

	current := s.currentLLMSettings()
	apiKey := strings.TrimSpace(payload.APIKey)
	baseURL := strings.TrimSpace(payload.BaseURL)
	if apiKey == "" {
		apiKey = current.APIKey
	}
	if baseURL == "" {
		baseURL = current.BaseURL
	}

	models, err := llm.ListModels(baseURL, apiKey, current.TimeoutSeconds)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": err.Error()})
		return
	}
	if len(models) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"models": []string{}, "error": "该地址未返回任何模型"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"models": models})
}

func (s *Server) handleLLMConfig(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.llmConfigPayload())
	case http.MethodPost:
		var payload struct {
			APIKey         string `json:"api_key"`
			BaseURL        string `json:"base_url"`
			Model          string `json:"model"`
			TimeoutSeconds int    `json:"timeout_seconds"`
			MaxTokens      int    `json:"max_tokens"`
		}
		if err := decodeJSONBody(r, &payload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
		apiKey := strings.TrimSpace(payload.APIKey)
		baseURL := strings.TrimSpace(payload.BaseURL)
		model := strings.TrimSpace(payload.Model)
		if apiKey == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "API Key 不能为空"})
			return
		}
		current := s.currentLLMSettings()
		if baseURL == "" {
			baseURL = current.BaseURL
		}
		if model == "" {
			model = current.Model
		}
		timeoutSeconds := payload.TimeoutSeconds
		if timeoutSeconds <= 0 {
			timeoutSeconds = current.TimeoutSeconds
		}
		maxTokens := payload.MaxTokens
		if maxTokens < 0 {
			maxTokens = 0
		}
		if err := s.llmConfigStore.Save(store.LLMConfig{
			APIKey:         apiKey,
			BaseURL:        baseURL,
			Model:          model,
			TimeoutSeconds: timeoutSeconds,
			MaxTokens:      maxTokens,
		}); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.updateLLMSettings(func(settings *config.Settings) {
			settings.APIKey = apiKey
			settings.BaseURL = baseURL
			settings.Model = model
			settings.TimeoutSeconds = timeoutSeconds
			settings.MaxTokens = maxTokens
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":              true,
			"api_key":         apiKey,
			"base_url":        baseURL,
			"model":           model,
			"timeout_seconds": timeoutSeconds,
			"max_tokens":      maxTokens,
			"configured":      true,
			"source":          "file",
			"path":            s.llmConfigStore.Path(),
		})
	case http.MethodDelete:
		if err := s.llmConfigStore.Clear(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.updateLLMSettings(func(settings *config.Settings) {
			settings.APIKey = ""
			settings.BaseURL = DefaultLLMBaseURL
			settings.Model = DefaultLLMModel
			settings.MaxTokens = 0
		})
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "configured": false})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}
