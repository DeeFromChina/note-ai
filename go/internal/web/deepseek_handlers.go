package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"noteai/internal/deepseek"
)

func (s *Server) deepseekStatus() map[string]any {
	credentials, ok := s.credentialStore.Load()
	hasBearer := ok && strings.TrimSpace(credentials.Bearer) != ""
	hasCookie := ok && strings.TrimSpace(credentials.Cookie) != ""
	userAgent := ""
	if ok {
		userAgent = credentials.UserAgent
	}
	return map[string]any{
		"configured": ok,
		"has_bearer": hasBearer,
		"has_cookie": hasCookie,
		"user_agent": userAgent,
		"account":    s.credentialStore.ActiveKey(),
		"label":      s.credentialStore.ActiveLabel(),
		"accounts":   s.credentialStore.ListAccounts(),
	}
}

func (s *Server) handleDeepseekCredentials(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.deepseekStatus())
	case http.MethodPost:
		var payload struct {
			Cookie    string `json:"cookie"`
			Bearer    string `json:"bearer"`
			UserAgent string `json:"user_agent"`
			Label     string `json:"label"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && err != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
		cookie := strings.TrimSpace(payload.Cookie)
		bearer := strings.TrimSpace(payload.Bearer)
		if cookie == "" && bearer == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "cookie 与 bearer 至少需要提供一项"})
			return
		}
		credentials := deepseek.Credentials{
			Cookie:    cookie,
			Bearer:    bearer,
			UserAgent: strings.TrimSpace(payload.UserAgent),
		}
		identity, detectedLabel, verified := s.probeAccountIdentity(credentials)
		label := strings.TrimSpace(payload.Label)
		if label == "" {
			label = detectedLabel
		}
		if _, err := s.credentialStore.SaveWithIdentity(credentials, label, identity); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
		s.resetDeepseek()
		status := s.okWithStatus()
		if !verified {
			status["identity_verified"] = false
			status["notice"] = "凭据已保存，但账号身份暂未验证成功，可稍后重试或重新绑定"
		}
		writeJSON(w, http.StatusOK, status)
	case http.MethodDelete:
		s.credentialStore.Remove("")
		s.resetDeepseek()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) okWithStatus() map[string]any {
	status := s.deepseekStatus()
	status["ok"] = true
	return status
}

func (s *Server) handleDeepseekAccounts(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"account":  s.credentialStore.ActiveKey(),
			"accounts": s.credentialStore.ListAccounts(),
		})
	case http.MethodPost:
		var payload struct {
			Account string `json:"account"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && err != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
		account := strings.TrimSpace(payload.Account)
		if account == "" || !s.credentialStore.Activate(account) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "账号不存在"})
			return
		}
		s.resetDeepseek()
		writeJSON(w, http.StatusOK, s.okWithStatus())
	case http.MethodDelete:
		var payload struct {
			Account string `json:"account"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && err != io.EOF {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
			return
		}
		if !s.credentialStore.Remove(strings.TrimSpace(payload.Account)) {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "账号不存在"})
			return
		}
		s.resetDeepseek()
		writeJSON(w, http.StatusOK, s.okWithStatus())
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
	}
}

func (s *Server) handleDeepseekVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	client := s.deepseekClient()
	if client == nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{"error": deepseek.ErrNoCredentials.Error()})
		return
	}
	profile, err := client.VerifyCredentials()
	if err != nil {
		writeDeepseekError(w, err)
		return
	}
	s.rememberAccountLabel(profile)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"profile": sanitizeProfile(profile),
	})
}

func (s *Server) rememberAccountLabel(profile map[string]any) {
	key := s.credentialStore.ActiveKey()
	if key == "" {
		return
	}
	if identity := accountIdentityFromProfile(profile); identity != "" {
		_ = s.credentialStore.SetIdentity(key, identity)
	}
	if label := accountLabelFromProfile(profile); label != "" {
		_ = s.credentialStore.SetLabel(key, label)
	}
}

func accountIdentityFromProfile(profile map[string]any) string {
	for _, key := range []string{"user_id", "id", "email", "mobile", "username", "name"} {
		if value, ok := profile[key].(string); ok {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func sanitizeProfile(profile map[string]any) map[string]any {
	allowed := map[string]bool{
		"name": true, "email": true, "id": true, "mobile": true,
		"avatar": true, "username": true, "user_id": true,
	}
	out := map[string]any{}
	for key, value := range profile {
		if !allowed[key] {
			continue
		}
		if _, isMap := value.(map[string]any); isMap {
			continue
		}
		out[key] = value
	}
	return out
}

func accountLabelFromProfile(profile map[string]any) string {
	for _, key := range []string{"name", "username", "email", "mobile"} {
		if value, ok := profile[key].(string); ok {
			if trimmed := strings.TrimSpace(value); trimmed != "" {
				return trimmed
			}
		}
	}
	return ""
}

func (s *Server) handleDeepseekSync(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var payload struct {
		Owner string `json:"owner"`
		Force bool   `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	owner := strings.TrimSpace(payload.Owner)
	if owner == "" {
		owner = s.currentOwner()
	}

	jobID := s.jobs.startSync()
	go s.runHistorySync(jobID, owner, payload.Force)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":     true,
		"job_id": jobID,
		"status": "running",
	})
}

func (s *Server) runHistorySync(jobID, owner string, force bool) {
	client := s.deepseekClient()
	if client == nil {
		s.jobs.finishSync(jobID, &jobState{
			Status: "failed",
			Error:  deepseek.ErrNoCredentials.Error(),
		})
		return
	}
	importer := deepseek.NewImporter(client, s.linkStore, s.sessionStore, s.topicStore)
	result, err := importer.Sync(&owner, force)
	if err != nil {
		_, code, _ := classifyError(err)
		s.jobs.finishSync(jobID, &jobState{
			Status: "failed",
			Error:  deepseek.FormatSyncError(err),
			Code:   code,
		})
		return
	}
	s.jobs.finishSync(jobID, &jobState{
		Status: "success",
		Result: result,
	})
}

func (s *Server) handleDeepseekSyncStatus(w http.ResponseWriter, jobID string) {
	job, ok := s.jobs.syncStatus(jobID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "同步任务不存在"})
		return
	}
	writeJSON(w, http.StatusOK, syncStatusPayload(job))
}

func syncStatusPayload(job *jobState) map[string]any {
	payload := map[string]any{
		"status": job.Status,
		"error":  job.Error,
		"result": job.Result,
	}
	if job.Code != "" {
		payload["code"] = job.Code
	}
	return payload
}

func (s *Server) handleDeepseekLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	var payload struct {
		Port     int     `json:"port"`
		Timeout  float64 `json:"timeout"`
		Headless bool    `json:"headless"`
	}
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil && err != io.EOF {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json body"})
		return
	}
	port := payload.Port
	if port <= 0 {
		port = deepseek.DefaultCDPPort
	}
	timeout := payload.Timeout
	if timeout <= 0 {
		timeout = float64(deepseek.DefaultLoginTimeout / time.Second)
	}

	jobID := s.jobs.startLogin(port)
	go s.runBrowserLogin(jobID, port, timeout, payload.Headless)
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":     true,
		"job_id": jobID,
		"status": "running",
	})
}

func (s *Server) runBrowserLogin(jobID string, port int, timeout float64, headless bool) {
	result, err := deepseek.ExtractCredentialsFromBrowser(
		port,
		time.Duration(timeout)*time.Second,
		"",
		headless,
		0,
		func(resolved int) { s.jobs.updateLoginPort(jobID, resolved) },
	)
	if err != nil {
		message := err.Error()
		var launchErr *deepseek.ChromeLaunchError
		if !errors.As(err, &launchErr) {
			message = "浏览器登录异常: " + message
		}
		s.jobs.finishLogin(jobID, &jobState{
			Status: "failed",
			Error:  message,
			Port:   port,
		})
		return
	}
	identity, label, verified := s.probeAccountIdentity(result.Credentials)
	if _, err := s.credentialStore.SaveWithIdentity(result.Credentials, label, identity); err != nil {
		s.jobs.finishLogin(jobID, &jobState{
			Status: "failed",
			Error:  "凭证写入失败: " + err.Error(),
			Port:   result.Port,
		})
		return
	}
	s.resetDeepseek()
	s.jobs.finishLogin(jobID, &jobState{
		Status:           "success",
		Port:             result.Port,
		HasBearer:        strings.TrimSpace(result.Credentials.Bearer) != "",
		HasCookie:        strings.TrimSpace(result.Credentials.Cookie) != "",
		IdentityVerified: verified,
	})
}

const (
	// identityProbeAttempts 绑定/补测时身份探测的最大尝试次数。
	identityProbeAttempts = 3
	// identityProbeTimeoutSeconds 身份探测专用超时，比全局请求超时更短，
	// 避免重试放大绑定/启动的等待时间。
	identityProbeTimeoutSeconds = 15
)

// probeAccountIdentity 探测账号身份，失败自动重试（最多 identityProbeAttempts 次）。
// 返回 identity、label 与 verified（是否探测成功）。探测失败不阻断调用方保存凭据，
// identity 留空，由启动期补测兜底。
func (s *Server) probeAccountIdentity(credentials deepseek.Credentials) (identity, label string, verified bool) {
	client := deepseek.NewClient(credentials, identityProbeTimeoutSeconds)
	profile, ok := probeIdentityWithRetries(client.VerifyCredentials)
	if !ok {
		return "", "", false
	}
	return accountIdentityFromProfile(profile), accountLabelFromProfile(profile), true
}

// probeIdentityWithRetries 对探测函数做最多 identityProbeAttempts 次重试，失败退避 1s/2s。
// 返回最后一次成功的 profile；全部失败返回 ok=false。抽成纯函数便于单测覆盖重试次数。
func probeIdentityWithRetries(probe func() (map[string]any, error)) (profile map[string]any, ok bool) {
	for attempt := 1; attempt <= identityProbeAttempts; attempt++ {
		profile, err := probe()
		if err == nil {
			return profile, true
		}
		if attempt < identityProbeAttempts {
			time.Sleep(time.Duration(attempt) * time.Second)
		}
	}
	return nil, false
}

func (s *Server) handleDeepseekLoginStatus(w http.ResponseWriter, jobID string) {
	job, ok := s.jobs.loginStatus(jobID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "登录任务不存在"})
		return
	}
	writeJSON(w, http.StatusOK, loginStatusPayload(job))
}

func loginStatusPayload(job *jobState) map[string]any {
	payload := map[string]any{
		"status": job.Status,
		"error":  job.Error,
	}
	switch job.Status {
	case "running":
		payload["port"] = job.Port
	case "success":
		payload["has_bearer"] = job.HasBearer
		payload["has_cookie"] = job.HasCookie
		payload["identity_verified"] = job.IdentityVerified
		if !job.IdentityVerified {
			payload["notice"] = "账号已登录，但身份暂未验证成功，可稍后重试或重新绑定"
		}
	}
	return payload
}

func writeDeepseekError(w http.ResponseWriter, err error) {
	status, code, message := classifyError(err)
	writeJSON(w, status, errorPayload(code, message))
}