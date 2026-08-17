package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewRandom(t *testing.T) {
	tok, err := NewRandom()
	if err != nil {
		t.Fatalf("NewRandom() error = %v", err)
	}
	if !tok.IsSet() {
		t.Fatal("NewRandom() returned empty token")
	}
	if len(tok.String()) != 64 {
		t.Fatalf("token length = %d, want 64", len(tok.String()))
	}

	tok2, err := NewRandom()
	if err != nil {
		t.Fatalf("NewRandom() error = %v", err)
	}
	if tok.String() == tok2.String() {
		t.Fatal("NewRandom() produced identical tokens")
	}
}

func TestFromString(t *testing.T) {
	tok := FromString("my-secret-token")
	if !tok.IsSet() {
		t.Fatal("FromString() returned empty token")
	}
	if tok.String() != "my-secret-token" {
		t.Fatalf("token = %q, want my-secret-token", tok.String())
	}
}

func TestEmptyTokenAllowsAll(t *testing.T) {
	tok := FromString("")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if !tok.Validate(req) {
		t.Fatal("empty token should validate all requests")
	}
}

func TestValidateBearerHeader(t *testing.T) {
	tok := FromString("secret123")

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer secret123")
	if !tok.Validate(req) {
		t.Fatal("valid Bearer token should validate")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	req2.Header.Set("Authorization", "Bearer wrong")
	if tok.Validate(req2) {
		t.Fatal("invalid Bearer token should not validate")
	}
}

func TestValidateQueryToken(t *testing.T) {
	tok := FromString("secret123")

	req := httptest.NewRequest(http.MethodGet, "/?token=secret123", nil)
	if !tok.Validate(req) {
		t.Fatal("valid query token should validate")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/?token=wrong", nil)
	if tok.Validate(req2) {
		t.Fatal("invalid query token should not validate")
	}
}

func TestValidateTimingSafe(t *testing.T) {
	tok := FromString("secret123")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer SECRET123")
	if tok.Validate(req) {
		t.Fatal("case-sensitive comparison should reject different case")
	}
}

func TestIsLocalhost(t *testing.T) {
	tests := []struct {
		name     string
		remote   string
		expected bool
	}{
		{"ipv4 localhost", "127.0.0.1:12345", true},
		{"ipv6 localhost", "[::1]:12345", true},
		{"remote ip", "192.168.1.50:12345", false},
		{"remote ipv6", "[::ffff:192.168.1.50]:12345", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tt.remote
			if got := IsLocalhost(req); got != tt.expected {
				t.Errorf("IsLocalhost(%q) = %v, want %v", tt.remote, got, tt.expected)
			}
		})
	}
}

func TestMiddleware(t *testing.T) {
	tok := FromString("secret123")
	handler := tok.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	t.Run("authorized", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Authorization", "Bearer secret123")
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
		}
	})

	t.Run("unauthorized", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusUnauthorized {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnauthorized)
		}
		if !strings.Contains(rr.Header().Get("WWW-Authenticate"), "Bearer") {
			t.Fatal("expected WWW-Authenticate: Bearer header")
		}
	})
}
