package web

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"noteai/internal/update"
)

func buildUpdateZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	if _, err := writer.Create("Note AI.app/"); err != nil {
		t.Fatalf("create app dir entry: %v", err)
	}
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := io.WriteString(entry, content); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	return buffer.Bytes()
}

func TestExtractAppBundle(t *testing.T) {
	zipBytes := buildUpdateZip(t, map[string]string{
		"Note AI.app/Contents/Info.plist": "<plist/>",
		"Note AI.app/Contents/MacOS/note-ai": "binary",
	})
	stageDir := t.TempDir()
	archivePath := filepath.Join(stageDir, "update.zip")
	if err := os.WriteFile(archivePath, zipBytes, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	appPath, err := extractAppBundle(archivePath, stageDir)
	if err != nil {
		t.Fatalf("extractAppBundle: %v", err)
	}
	if filepath.Base(appPath) != "Note AI.app" {
		t.Fatalf("app path = %q, want base Note AI.app", appPath)
	}
	plist, err := os.ReadFile(filepath.Join(appPath, "Contents", "Info.plist"))
	if err != nil {
		t.Fatalf("read Info.plist: %v", err)
	}
	if string(plist) != "<plist/>" {
		t.Fatalf("Info.plist content = %q", plist)
	}
}

func TestExtractAppBundleRejectsTraversal(t *testing.T) {
	zipBytes := buildUpdateZip(t, map[string]string{
		"Note AI.app/Contents/Info.plist":    "<plist/>",
		"Note AI.app/../../escape.txt":        "pwned",
	})
	stageDir := t.TempDir()
	archivePath := filepath.Join(stageDir, "update.zip")
	if err := os.WriteFile(archivePath, zipBytes, 0o644); err != nil {
		t.Fatalf("write archive: %v", err)
	}

	if _, err := extractAppBundle(archivePath, stageDir); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}

func TestDownloadUpdateApp(t *testing.T) {
	zipBytes := buildUpdateZip(t, map[string]string{
		"Note AI.app/Contents/Info.plist": "<plist/>",
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer server.Close()

	appPath, cleanup, err := downloadUpdateApp(server.URL)
	if err != nil {
		t.Fatalf("downloadUpdateApp: %v", err)
	}
	defer cleanup()
	if !strings.HasSuffix(appPath, "Note AI.app") {
		t.Fatalf("app path = %q, want suffix Note AI.app", appPath)
	}
	if _, err := os.Stat(filepath.Join(appPath, "Contents", "Info.plist")); err != nil {
		t.Fatalf("extracted app missing Info.plist: %v", err)
	}
}

func TestHandleUpdateInstallRequiresPost(t *testing.T) {
	server := &Server{}
	recorder := httptest.NewRecorder()
	server.handleUpdateInstall(recorder, httptest.NewRequest(http.MethodGet, "/api/update/install", nil))
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}

func TestHandleUpdateInstallRejectsOutdated(t *testing.T) {
	server := &Server{}
	// 标记 updateOnce 已完成，并预置过旧状态，避免触发真实网络检查。
	server.updateOnce.Do(func() {})
	server.updateStatus = update.Status{Outdated: true}

	recorder := httptest.NewRecorder()
	server.handleUpdateInstall(recorder, httptest.NewRequest(http.MethodPost, "/api/update/install", nil))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusConflict)
	}
	if !strings.Contains(recorder.Body.String(), "过旧") {
		t.Fatalf("body = %q, want 过旧提示", recorder.Body.String())
	}
}