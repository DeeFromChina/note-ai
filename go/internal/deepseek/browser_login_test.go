package deepseek

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestResolveDebugPortSkipsOccupied(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()

	base := occupied.Addr().(*net.TCPAddr).Port
	if isPortAvailable(base) {
		t.Fatal("expected occupied port to be unavailable")
	}

	port, err := resolveDebugPort(base)
	if err != nil {
		t.Fatalf("resolveDebugPort failed: %v", err)
	}
	if port == base {
		t.Fatalf("expected a port other than occupied %d", base)
	}
	if !isPortAvailable(port) {
		t.Fatalf("resolved port %d is not available", port)
	}
}

func TestResolveDebugPortUsesBaseWhenFree(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	base := listener.Addr().(*net.TCPAddr).Port
	listener.Close()

	port, err := resolveDebugPort(base)
	if err != nil {
		t.Fatalf("resolveDebugPort failed: %v", err)
	}
	if port != base {
		t.Fatalf("expected base port %d, got %d", base, port)
	}
}

func TestFindDeepSeekTargetRejectsNonDeepSeekPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"type":"page","url":"http://127.0.0.1:8765/","webSocketDebuggerUrl":"ws://127.0.0.1/ws"}]`))
	}))
	defer server.Close()

	port := server.Listener.Addr().(*net.TCPAddr).Port
	_, err := findDeepSeekTarget(port, 600*time.Millisecond)
	if err == nil {
		t.Fatal("expected error when no deepseek page exists")
	}
	if _, ok := err.(*ChromeLaunchError); !ok {
		t.Fatalf("expected ChromeLaunchError, got %T", err)
	}
}

func TestFindDeepSeekTargetMatchesDeepSeekPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"type":"page","url":"https://chat.deepseek.com/","webSocketDebuggerUrl":"ws://127.0.0.1/deepseek"}]`))
	}))
	defer server.Close()

	port := server.Listener.Addr().(*net.TCPAddr).Port
	target, err := findDeepSeekTarget(port, 2*time.Second)
	if err != nil {
		t.Fatalf("findDeepSeekTarget failed: %v", err)
	}
	if target.WebSocketDebuggerURL != "ws://127.0.0.1/deepseek" {
		t.Fatalf("unexpected target: %+v", target)
	}
}
