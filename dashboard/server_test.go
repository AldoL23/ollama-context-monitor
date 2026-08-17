package dashboard

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"github.com/AldoL23/ollama-context-monitor/internal/auth"
	"github.com/AldoL23/ollama-context-monitor/monitor"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func newTestServer(t *testing.T, token auth.Token) (*Server, string) {
	return newTestServerWithSkipLocalhost(t, token, false)
}

func newTestServerWithSkipLocalhost(t *testing.T, token auth.Token, skipLocalhost bool) (*Server, string) {
	t.Helper()
	mon := monitor.New("http://localhost:11434", 85.0, 100, 4096)
	srv := New(mon, "127.0.0.1:9090", false, token, skipLocalhost)

	mux := http.NewServeMux()
	mux.HandleFunc("/", srv.serveIndex)
	mux.HandleFunc("/ws", srv.handleWebSocket)
	mux.HandleFunc("/api/history", srv.withAuth(srv.handleHistory))
	mux.HandleFunc("/api/status", srv.withAuth(srv.handleStatus))
	mux.HandleFunc("/api/mode", srv.withAuth(srv.handleMode))
	mux.HandleFunc("/metrics", srv.withAuth(srv.handleMetrics))

	httpSrv := httptest.NewServer(withCORS(mux))
	t.Cleanup(httpSrv.Close)
	t.Cleanup(func() { srv.Stop(); mon.Stop() })

	return srv, httpSrv.URL
}

func TestServeIndexNoAuth(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	resp, err := http.Get(baseURL + "/")
	if err != nil {
		t.Fatalf("GET / error: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("Content-Type = %q, want text/html", resp.Header.Get("Content-Type"))
	}
}

func TestAPIRequiresAuth(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	endpoints := []string{"/api/history", "/api/status", "/api/mode"}
	for _, path := range endpoints {
		t.Run(path+"_without_auth", func(t *testing.T) {
			resp, err := http.Get(baseURL + path)
			if err != nil {
				t.Fatalf("GET %s error: %v", path, err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
			}
		})

		t.Run(path+"_with_auth", func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, baseURL+path, nil)
			req.Header.Set("Authorization", "Bearer secret")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("GET %s error: %v", path, err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
			}
		})
	}
}

func TestMetricsRequiresAuth(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	resp, err := http.Post(baseURL+"/metrics", "application/json", strings.NewReader(`{"model":"test"}`))
	if err != nil {
		t.Fatalf("POST /metrics error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusUnauthorized)
	}
}

func TestWebSocketRequiresAuth(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	u, _ := url.Parse(baseURL)
	u.Scheme = "ws"
	u.Path = "/ws"

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	_, _, err := websocket.Dial(ctx, u.String(), nil)
	if err == nil {
		t.Fatal("expected WebSocket without auth to fail")
	}
}

func TestWebSocketWithAuth(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	u, _ := url.Parse(baseURL)
	u.Scheme = "ws"
	u.Path = "/ws"
	u.RawQuery = "token=secret"

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	ws, _, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": []string{"http://localhost:9091"}},
	})
	if err != nil {
		t.Fatalf("WebSocket dial error: %v", err)
	}
	defer ws.CloseNow()

	// Read the initial history message.
	readCtx, cancelRead := context.WithTimeout(ctx, 2*time.Second)
	defer cancelRead()

	_, data, err := ws.Read(readCtx)
	if err != nil {
		t.Fatalf("read message error: %v", err)
	}
	if !strings.Contains(string(data), `"type":"history"`) {
		t.Fatalf("expected history message, got %s", string(data))
	}
}

func TestCORSAllowedOrigin(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	req, _ := http.NewRequest(http.MethodOptions, baseURL+"/api/history", nil)
	req.Header.Set("Origin", "http://localhost:9091")
	req.Header.Set("Access-Control-Request-Method", "GET")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("OPTIONS error: %v", err)
	}
	defer resp.Body.Close()

	if resp.Header.Get("Access-Control-Allow-Origin") != "http://localhost:9091" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want http://localhost:9091",
			resp.Header.Get("Access-Control-Allow-Origin"))
	}
}

func TestSkipLocalhostAuth(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServerWithSkipLocalhost(t, tok, true)

	tests := []struct {
		path   string
		method string
		body   string
	}{
		{"/api/history", http.MethodGet, ""},
		{"/api/status", http.MethodGet, ""},
		{"/api/mode", http.MethodGet, ""},
		{"/metrics", http.MethodPost, `{"model":"test"}`},
	}

	for _, tt := range tests {
		t.Run(tt.path+"_localhost_no_auth", func(t *testing.T) {
			var bodyReader *strings.Reader
			if tt.body != "" {
				bodyReader = strings.NewReader(tt.body)
			} else {
				bodyReader = strings.NewReader("")
			}
			req, _ := http.NewRequest(tt.method, baseURL+tt.path, bodyReader)
			// httptest.Server requests come from 127.0.0.1, so localhost auth skip applies.
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("%s %s error: %v", tt.method, tt.path, err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusOK)
			}
		})
	}
}

func TestCORSRejectedOrigin(t *testing.T) {
	tok := auth.FromString("secret")
	_, baseURL := newTestServer(t, tok)

	req, _ := http.NewRequest(http.MethodOptions, baseURL+"/api/history", nil)
	req.Header.Set("Origin", "http://evil.com")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("OPTIONS error: %v", err)
	}
	defer resp.Body.Close()

	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("Access-Control-Allow-Origin should be empty, got %q",
			resp.Header.Get("Access-Control-Allow-Origin"))
	}
}
