package dashboard

import (
	"context"
	"embed"
	"encoding/json"
	"log/slog"
	"net/http"
	"github.com/AldoL23/ollama-context-monitor/internal/auth"
	"github.com/AldoL23/ollama-context-monitor/internal/config"
	"github.com/AldoL23/ollama-context-monitor/monitor"
	"os"
	"sync"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

//go:embed static/index.html
var staticFiles embed.FS

// allowedOrigins lists the origins allowed for CORS and WebSocket.
var allowedOrigins = map[string]bool{
	"http://localhost:9091":  true,
	"http://127.0.0.1:9091":  true,
	"https://localhost:9091": true,
	"https://127.0.0.1:9091": true,
}

func isOriginAllowed(origin string) bool {
	if origin == "" {
		return false
	}
	return allowedOrigins[origin]
}

type metricsPayload struct {
	Model           string  `json:"model"`
	PromptTokens    int     `json:"prompt_tokens"`
	ResponseTokens  int     `json:"response_tokens"`
	ReasoningTokens int     `json:"reasoning_tokens"`
	TokensPerSecond float64 `json:"tokens_per_second"`
	TimeToFirstMs   int64   `json:"time_to_first_ms"`
	Reasoning       bool    `json:"reasoning_detected"`
}

type Server struct {
	monitor           *monitor.Monitor
	wsClients         map[*websocket.Conn]bool
	wsMu              sync.Mutex
	bind              string
	transparent       bool
	auth              auth.Token
	skipLocalhostAuth bool
	shutdown          chan struct{}
}

func New(mon *monitor.Monitor, bind string, transparent bool, token auth.Token, skipLocalhostAuth bool) *Server {
	return &Server{
		monitor:           mon,
		wsClients:         make(map[*websocket.Conn]bool),
		bind:              bind,
		transparent:       transparent,
		auth:              token,
		skipLocalhostAuth: skipLocalhostAuth,
		shutdown:          make(chan struct{}),
	}
}

func (s *Server) Start(addr string) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.serveIndex)
	mux.HandleFunc("/ws", s.handleWebSocket)
	mux.HandleFunc("/api/history", s.withAuth(s.handleHistory))
	mux.HandleFunc("/api/status", s.withAuth(s.handleStatus))
	mux.HandleFunc("/api/mode", s.withAuth(s.handleMode))
	mux.HandleFunc("/metrics", s.withAuth(s.handleMetrics))

	go s.subscribeToUpdates()

	slog.Info("dashboard listening", "addr", "http://"+addr)
	if err := http.ListenAndServe(addr, withCORS(mux)); err != nil {
		slog.Error("dashboard server error", "error", err)
		os.Exit(1)
	}
}

func (s *Server) Stop() {
	close(s.shutdown)
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	for conn := range s.wsClients {
		conn.Close(websocket.StatusGoingAway, "server shutting down")
	}
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if isOriginAllowed(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthorized(r) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	}
}

func (s *Server) isAuthorized(r *http.Request) bool {
	if s.skipLocalhostAuth && auth.IsLocalhost(r) {
		return true
	}
	return s.auth.Validate(r)
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, err := staticFiles.ReadFile("static/index.html")
	if err != nil {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(data)
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	if !s.isAuthorized(r) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	s.wsMu.Lock()
	if len(s.wsClients) >= config.MaxWSClients {
		s.wsMu.Unlock()
		http.Error(w, "Too many WebSocket clients", http.StatusServiceUnavailable)
		return
	}
	s.wsMu.Unlock()

	acceptOpts := &websocket.AcceptOptions{
		OriginPatterns: []string{"localhost:9091", "127.0.0.1:9091"},
	}
	conn, err := websocket.Accept(w, r, acceptOpts)
	if err != nil {
		slog.Warn("websocket accept error", "error", err)
		return
	}

	s.wsMu.Lock()
	s.wsClients[conn] = true
	s.wsMu.Unlock()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	defer func() {
		s.wsMu.Lock()
		delete(s.wsClients, conn)
		s.wsMu.Unlock()
		conn.Close(websocket.StatusNormalClosure, "")
	}()

	history := s.monitor.GetHistory()
	historyMsg := map[string]interface{}{
		"type": "history",
		"data": history,
	}
	if err := wsjson.Write(ctx, conn, historyMsg); err != nil {
		slog.Warn("failed to send history message", "error", err)
		return
	}

	// Keep the connection alive by reading messages with a timeout.
	for {
		readCtx, cancelRead := context.WithTimeout(ctx, config.WSReadTimeout)
		_, _, err := conn.Read(readCtx)
		cancelRead()
		if err != nil {
			break
		}
	}
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	history := s.monitor.GetHistory()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(history)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	status := s.monitor.GetStatus()
	latest := s.monitor.GetLatest()

	response := map[string]interface{}{
		"model":          status.Model,
		"context_length": status.ContextLength,
		"loaded_at":      status.LoadedAt,
		"temperature":    status.Temperature,
		"quantization":   status.Quantization,
	}

	if latest != nil {
		response["latest"] = latest
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"bind":        s.bind,
		"transparent": s.transparent,
	})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, config.MaxRequestBodySize)
	var payload metricsPayload
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if payload.Model == "" {
		http.Error(w, "model is required", http.StatusBadRequest)
		return
	}

	s.monitor.Record(payload.Model, payload.PromptTokens, payload.ResponseTokens, payload.ReasoningTokens, payload.TokensPerSecond, payload.TimeToFirstMs)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func (s *Server) subscribeToUpdates() {
	ch := make(chan monitor.ContextUsage, 100)
	s.monitor.Subscribe(ch)
	defer s.monitor.Unsubscribe(ch)

	for {
		select {
		case <-s.shutdown:
			return
		case usage, ok := <-ch:
			if !ok {
				return
			}
			s.broadcast(usage)
		}
	}
}

func (s *Server) broadcast(usage monitor.ContextUsage) {
	msg := map[string]interface{}{
		"type":                  "update",
		"model":                 usage.Model,
		"prompt_tokens":         usage.PromptTokens,
		"response_tokens":       usage.ResponseTokens,
		"reasoning_tokens":      usage.ReasoningTokens,
		"total_tokens":          usage.TotalTokens,
		"context_length":        usage.ContextLength,
		"usage_percent":         usage.UsagePercent,
		"timestamp":             usage.Timestamp,
		"threshold":             usage.Threshold,
		"alert":                 usage.Alert,
		"turn_number":           usage.TurnNumber,
		"accum_context_tokens":  usage.AccumContextTokens,
		"accum_response_tokens": usage.AccumResponseTokens,
		"running_total":         usage.RunningTotal,
		"running_percent":       usage.RunningPercent,
		"context_remaining":     usage.ContextRemaining,
		"duration_ms":           usage.DurationMs,
		"tokens_per_second":     usage.TokensPerSecond,
		"time_to_first_ms":      usage.TimeToFirstMs,
		"reasoning_detected":    usage.ReasoningDetected,
		"temperature":           usage.Temperature,
		"quantization":          usage.Quantization,
	}

	s.wsMu.Lock()
	defer s.wsMu.Unlock()

	ctx := context.Background()
	var toClose []*websocket.Conn
	for conn := range s.wsClients {
		if err := wsjson.Write(ctx, conn, msg); err != nil {
			toClose = append(toClose, conn)
		}
	}
	for _, conn := range toClose {
		conn.Close(websocket.StatusInternalError, "write failed")
		delete(s.wsClients, conn)
	}
}
