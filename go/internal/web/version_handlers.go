package web

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"time"

	"noteai/internal/update"
	"noteai/internal/version"
)

const versionCheckTimeout = 5 * time.Second

type versionResponse struct {
	update.Status
	BootID       string `json:"boot_id"`
	ShouldNotify bool   `json:"should_notify"`
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	status := s.currentUpdateStatus()
	shouldNotify := status.HasUpdate && s.markUpdateNotified()
	writeJSON(w, http.StatusOK, versionResponse{
		Status:       status,
		BootID:       s.bootID,
		ShouldNotify: shouldNotify,
	})
}

func (s *Server) currentUpdateStatus() update.Status {
	s.updateOnce.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), versionCheckTimeout)
		defer cancel()
		s.updateStatus = s.updateChecker.Status(ctx, version.Current())
	})
	return s.updateStatus
}

func (s *Server) markUpdateNotified() bool {
	if s.notifyStore == nil {
		return true
	}
	s.notifyMu.Lock()
	defer s.notifyMu.Unlock()
	if s.notifyStore.NotifiedBoot() == s.bootID {
		return false
	}
	_ = s.notifyStore.MarkNotified(s.bootID)
	return true
}

func newBootID() string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return "boot"
	}
	return hex.EncodeToString(buffer)
}
