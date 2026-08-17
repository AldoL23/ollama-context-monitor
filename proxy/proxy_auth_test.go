package proxy

import (
	"github.com/AldoL23/ollama-context-monitor/internal/auth"
	"github.com/AldoL23/ollama-context-monitor/monitor"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProxyRequiresAuth(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"response":"ok"}`))
	}))
	defer upstream.Close()

	mon := monitor.New(upstream.URL, 85.0, 100, 4096)
	defer mon.Stop()

	p, err := New(upstream.URL, mon, auth.FromString("secret"), false)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	t.Run("without auth", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
		rr := httptest.NewRecorder()
		p.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnauthorized)
		}
		if !strings.Contains(rr.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Fatal("expected WWW-Authenticate: Bearer header")
		}
	})

	t.Run("with auth", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
		req.Header.Set("Authorization", "Bearer secret")
		rr := httptest.NewRecorder()
		p.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
		}
	})
}

func TestProxyInvalidUpstream(t *testing.T) {
	mon := monitor.New("http://localhost:11434", 85.0, 100, 4096)
	defer mon.Stop()

	_, err := New("://invalid-url", mon, auth.FromString("secret"), false)
	if err == nil {
		t.Fatal("expected error for invalid upstream URL")
	}
}

func TestProxyInvalidUpstreamScheme(t *testing.T) {
	mon := monitor.New("http://localhost:11434", 85.0, 100, 4096)
	defer mon.Stop()

	_, err := New("ftp://localhost:11434", mon, auth.FromString("secret"), false)
	if err == nil {
		t.Fatal("expected error for non-http upstream scheme")
	}
}

func TestProxySkipsAuthForLocalhost(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"response":"ok"}`))
	}))
	defer upstream.Close()

	mon := monitor.New(upstream.URL, 85.0, 100, 4096)
	defer mon.Stop()

	p, err := New(upstream.URL, mon, auth.FromString("secret"), true)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	rr := httptest.NewRecorder()
	p.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
}

func TestProxyRequiresAuthFromRemoteWhenSkipLocalhost(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	mon := monitor.New(upstream.URL, 85.0, 100, 4096)
	defer mon.Stop()

	p, err := New(upstream.URL, mon, auth.FromString("secret"), true)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/tags", nil)
	req.RemoteAddr = "192.168.1.50:12345"
	rr := httptest.NewRecorder()
	p.ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnauthorized)
	}
}
