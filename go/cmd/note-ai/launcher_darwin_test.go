package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchRunningVersion(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		want    string
		wantOK  bool
	}{
		{
			name: "valid version",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"current":"0.9.0","latest":"0.9.0"}`))
			},
			want:   "0.9.0",
			wantOK: true,
		},
		{
			name: "not found",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.NotFound(w, r)
			},
			wantOK: false,
		},
		{
			name: "invalid json",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`not-json`))
			},
			wantOK: false,
		},
		{
			name: "empty current",
			handler: func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(`{"current":""}`))
			},
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()

			got, ok := fetchRunningVersion(srv.URL)
			if ok != tc.wantOK {
				t.Fatalf("fetchRunningVersion() ok = %v, want %v", ok, tc.wantOK)
			}
			if tc.wantOK && got != tc.want {
				t.Fatalf("fetchRunningVersion() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPortFromURL(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"http://127.0.0.1:8000", "8000"},
		{"http://127.0.0.1:8001", "8001"},
		{"http://localhost:9999", "9999"},
		{"not-a-url", ""},
		{"http://127.0.0.1", ""},
	}

	for _, tc := range tests {
		if got := portFromURL(tc.in); got != tc.want {
			t.Fatalf("portFromURL(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}