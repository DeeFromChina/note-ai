package web

import "net/http"

// handleComposerPending 是前端轮询端点：取走插件投递到输入框的文本，
// 并告知前端会话列表是否需要刷新（官方插件写回主题文档后会置位）。
// 该端点走浏览器会话鉴权，插件拿不到；插件只能通过 bridge 的 composer/insert 投递。
func (s *Server) handleComposerPending(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	user := s.currentUser(r)
	if user == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "请先登录"})
		return
	}
	if s.composerHub == nil {
		writeJSON(w, http.StatusOK, map[string]any{"inserts": []any{}, "sessions_dirty": false})
		return
	}
	inserts, sessionsDirty := s.composerHub.Drain(user)
	writeJSON(w, http.StatusOK, map[string]any{
		"inserts":        inserts,
		"sessions_dirty": sessionsDirty,
	})
}
