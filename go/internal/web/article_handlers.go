package web

import (
	"encoding/json"
	"net/http"
	"strings"

	"noteai/internal/article"
	"noteai/internal/model"
)

func (s *Server) handleArticles(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		items, err := s.llmArticles().List(user)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"articles": items})
	case http.MethodPost:
		var payload map[string]any
		if err := decodeJSONBody(r, &payload); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
		sessionID := strings.TrimSpace(asText(payload["session_id"]))
		mode := strings.TrimSpace(asText(payload["mode"]))
		title := strings.TrimSpace(asText(payload["title"]))
		var (
			created *model.Article
			err     error
		)
		if mode == "split" {
			created, err = s.llmArticles().Split(user, sessionID, title)
		} else {
			created, err = s.llmArticles().Generate(user, sessionID)
		}
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"article": created})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) handleArticle(w http.ResponseWriter, r *http.Request) {
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/article/"), "/")
	if rest == "" {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "Not found: " + r.URL.Path})
		return
	}
	parts := strings.Split(rest, "/")
	articleID := parts[0]

	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			item, err := s.llmArticles().Get(user, articleID)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			if item == nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "article not found"})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"article": item})
		case http.MethodDelete:
			if err := s.llmArticles().Delete(user, articleID); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"article_id": articleID, "deleted": true})
		default:
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		}
		return
	}

	action := parts[1]
	if action == "markdown" {
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
			return
		}
		content, err := s.llmArticles().Markdown(user, articleID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"markdown": content})
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var payload map[string]any
	if err := decodeJSONBody(r, &payload); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}

	switch action {
	case "segment":
		index := int(asNumber(payload["index"], -1))
		item, err := s.llmArticles().UpdateSegment(user, articleID, index, asText(payload["md"]))
		s.writeArticleResult(w, item, err)
	case "plan":
		plan := &model.ArticlePlan{
			Channel: strings.TrimSpace(asText(payload["channel"])),
			At:      strings.TrimSpace(asText(payload["at"])),
			Status:  strings.TrimSpace(asText(payload["status"])),
		}
		if plan.Status == "" {
			plan.Status = "scheduled"
		}
		status := strings.TrimSpace(asText(payload["article_status"]))
		if status == "" && plan.Channel != "" {
			status = "planned"
		}
		item, err := s.llmArticles().UpdatePlan(user, articleID, plan, status)
		s.writeArticleResult(w, item, err)
	case "publish":
		existing, err := s.llmArticles().Get(user, articleID)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		if existing == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "article not found"})
			return
		}
		plan := existing.Plan
		if plan == nil {
			plan = &model.ArticlePlan{}
		}
		plan.Status = "published"
		item, err := s.llmArticles().UpdatePlan(user, articleID, plan, "published")
		s.writeArticleResult(w, item, err)
	case "regenerate":
		item, err := s.llmArticles().Regenerate(user, articleID)
		s.writeArticleResult(w, item, err)
	case "revise":
		scope := strings.TrimSpace(asText(payload["scope"]))
		index := int(asNumber(payload["index"], -1))
		item, err := s.llmArticles().Revise(user, articleID, scope, index, asText(payload["instruction"]))
		s.writeArticleResult(w, item, err)
	default:
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "unknown action: " + action})
	}
}

func (s *Server) writeArticleResult(w http.ResponseWriter, item *model.Article, err error) {
	if err != nil {
		if err == article.ErrEmptyInstruction || err == article.ErrInvalidScope || err == article.ErrEmptySession {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"article": item})
}

func asNumber(value any, fallback int) float64 {
	switch item := value.(type) {
	case json.Number:
		number, err := item.Float64()
		if err == nil {
			return number
		}
	case float64:
		return item
	case int:
		return float64(item)
	}
	return float64(fallback)
}
