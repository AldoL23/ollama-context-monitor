package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"strings"
)

// Token represents a shared Bearer authentication token used by both the proxy
// and the dashboard. It is compared in constant time to prevent timing attacks.
type Token string

// NewRandom generates a random 32-byte token formatted as hexadecimal.
func NewRandom() (Token, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return Token(hex.EncodeToString(b)), nil
}

// FromString creates a Token from a user-provided string.
func FromString(s string) Token {
	return Token(s)
}

// IsSet indicates whether a token has been configured.
func (t Token) IsSet() bool {
	return t != ""
}

// String returns the textual representation of the token.
func (t Token) String() string {
	return string(t)
}

// Validate extracts the token from the request (Authorization Bearer header or
// query token) and compares it in constant time against the configured token.
func (t Token) Validate(r *http.Request) bool {
	if !t.IsSet() {
		return true
	}

	provided := r.URL.Query().Get("token")
	if provided == "" {
		authHeader := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if strings.HasPrefix(authHeader, prefix) {
			provided = authHeader[len(prefix):]
		}
	}

	return subtle.ConstantTimeCompare([]byte(provided), []byte(t)) == 1
}

// IsLocalhost reports whether the request originates from the loopback
// interface (127.0.0.1 or ::1).
func IsLocalhost(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	return host == "127.0.0.1" || host == "::1"
}

// Middleware wraps an http.Handler and rejects unauthorized requests.
func (t Token) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !t.Validate(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
