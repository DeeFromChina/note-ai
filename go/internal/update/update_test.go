package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newTestChecker(baseURL string) *Checker {
	return &Checker{
		BaseURL: baseURL,
		Client:  &http.Client{Timeout: 2 * time.Second},
	}
}

func TestStatusDetectsNewerRelease(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.0","html_url":"https://github.com/DeeFromChina/note-ai/releases/tag/v0.2.0"}`))
	}))
	defer server.Close()

	status := newTestChecker(server.URL).Status(context.Background(), "0.1.0")
	if !status.HasUpdate {
		t.Fatalf("expected has_update, got %+v", status)
	}
	if status.Latest != "0.2.0" {
		t.Fatalf("latest: got %q", status.Latest)
	}
	if status.URL == "" {
		t.Fatal("expected release url")
	}
}

func TestStatusSameVersionNoUpdate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.1.0","html_url":"https://example.com"}`))
	}))
	defer server.Close()

	status := newTestChecker(server.URL).Status(context.Background(), "0.1.0")
	if status.HasUpdate {
		t.Fatalf("same version should not report update: %+v", status)
	}
}

func TestStatusIgnoresDevBuild(t *testing.T) {
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`))
	}))
	defer server.Close()

	status := newTestChecker(server.URL).Status(context.Background(), "dev")
	if status.HasUpdate || status.Latest != "" {
		t.Fatalf("dev build should skip check: %+v", status)
	}
	if hits != 0 {
		t.Fatalf("dev build should not call github, got %d calls", hits)
	}
}

func TestStatusSurvivesNetworkFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	status := newTestChecker(server.URL).Status(context.Background(), "0.1.0")
	if status.HasUpdate {
		t.Fatalf("failed lookup should not report update: %+v", status)
	}
	if status.Current != "0.1.0" {
		t.Fatalf("current: got %q", status.Current)
	}
}

func TestIsNewerComparesSegments(t *testing.T) {
	cases := []struct {
		latest  string
		current string
		want    bool
	}{
		{"0.2.0", "0.1.0", true},
		{"0.1.10", "0.1.9", true},
		{"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"1.0.0", "0.9.9", true},
		{"0.1.0", "0.1", false},
	}
	for _, c := range cases {
		if got := isNewer(c.latest, c.current); got != c.want {
			t.Fatalf("isNewer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func TestStatusMarksOutdatedForVeryOldVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.2.0","html_url":"https://example.com"}`))
	}))
	defer server.Close()

	status := newTestChecker(server.URL).Status(context.Background(), "0.1.0")
	if !status.Outdated {
		t.Fatalf("0.1.0 should be outdated, got %+v", status)
	}
}

func TestStatusNotOutdatedForSupportedVersion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v0.3.0","html_url":"https://example.com"}`))
	}))
	defer server.Close()

	status := newTestChecker(server.URL).Status(context.Background(), "0.2.0")
	if status.Outdated {
		t.Fatalf("0.2.0 should not be outdated, got %+v", status)
	}
}

func TestAssetURLMatchesArch(t *testing.T) {
	assets := []releaseAsset{
		{Name: "NoteAI-macos-arm64.zip", BrowserDownloadURL: "https://example.com/arm64.zip"},
		{Name: "NoteAI-macos-amd64.zip", BrowserDownloadURL: "https://example.com/amd64.zip"},
	}
	if url, name := assetURL(assets, "arm64"); url != "https://example.com/arm64.zip" || name != "NoteAI-macos-arm64.zip" {
		t.Fatalf("arm64 match: %q %q", url, name)
	}
	if url, name := assetURL(assets, "386"); url != "" || name != "" {
		t.Fatalf("unmatched arch should be empty: %q %q", url, name)
	}
}
