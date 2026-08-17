package proxy

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"github.com/AldoL23/ollama-context-monitor/internal/auth"
	"github.com/AldoL23/ollama-context-monitor/internal/config"
	"github.com/AldoL23/ollama-context-monitor/monitor"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	maxAccumulatedResponseSize = 4 * 1024 * 1024 // 4 MiB
	maxScannerTokenSize        = 1 * 1024 * 1024 // 1 MiB
)

type ctxKeyType string

const ctxKey ctxKeyType = "startTime"

var (
	httpClient = &http.Client{
		Timeout: config.HTTPClientTimeout,
	}

	// modelNameRegex validates allowed Ollama model names.
	modelNameRegex = regexp.MustCompile(`^[a-zA-Z0-9._:-]+$`)

	// Go's regexp package does not support backreferences (\1), so we compile
	// one pattern per supported reasoning tag.
	thinkRegex        = regexp.MustCompile(`(?is)<think[^>]*>.*?</think>`)
	thoughtRegex      = regexp.MustCompile(`(?is)<thought[^>]*>.*?</thought>`)
	reasoningTagRegex = regexp.MustCompile(`(?is)<reasoning[^>]*>.*?</reasoning>`)

	thinkStartRegex     = regexp.MustCompile(`(?is)<think[^>]*>.*`)
	thoughtStartRegex   = regexp.MustCompile(`(?is)<thought[^>]*>.*`)
	reasoningStartRegex = regexp.MustCompile(`(?is)<reasoning[^>]*>.*`)
)

type Proxy struct {
	monitor           *monitor.Monitor
	backend           *url.URL
	proxy             *httputil.ReverseProxy
	auth              auth.Token
	skipLocalhostAuth bool
}

func New(target string, mon *monitor.Monitor, token auth.Token, skipLocalhostAuth bool) (*Proxy, error) {
	backend, err := url.Parse(target)
	if err != nil {
		return nil, fmt.Errorf("invalid upstream URL: %w", err)
	}
	if backend.Scheme != "http" && backend.Scheme != "https" {
		return nil, fmt.Errorf("upstream URL must use http or https scheme")
	}

	p := &Proxy{
		monitor:           mon,
		backend:           backend,
		auth:              token,
		skipLocalhostAuth: skipLocalhostAuth,
	}

	proxy := httputil.NewSingleHostReverseProxy(backend)
	originalDirector := proxy.Director
	proxy.Director = func(req *http.Request) {
		originalDirector(req)
		req.Host = backend.Host
	}
	proxy.ModifyResponse = p.modifyResponse
	// Ensure the reverse proxy does not silently ignore connection errors.
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		slog.Error("proxy upstream error", "error", err)
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
	}

	p.proxy = proxy
	return p, nil
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !p.isAuthorized(r) {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	slog.Info("proxy request", "method", r.Method, "path", r.URL.Path, "remote_addr", r.RemoteAddr)
	r = r.WithContext(context.WithValue(r.Context(), ctxKey, time.Now()))
	p.proxy.ServeHTTP(w, r)
}

func (p *Proxy) isAuthorized(r *http.Request) bool {
	if p.skipLocalhostAuth && auth.IsLocalhost(r) {
		return true
	}
	return p.auth.Validate(r)
}

func (p *Proxy) modifyResponse(resp *http.Response) error {
	path := resp.Request.URL.Path

	isGenerate := path == "/api/generate"
	isChat := path == "/api/chat"

	if !isGenerate && !isChat {
		return nil
	}

	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "application/x-ndjson") &&
		!strings.Contains(contentType, "application/json") &&
		!strings.Contains(contentType, "text/event-stream") {
		return nil
	}

	startTs := time.Now()
	if v := resp.Request.Context().Value(ctxKey); v != nil {
		if t, ok := v.(time.Time); ok {
			startTs = t
		}
	}

	resp.Body = newStreamBody(resp.Body, p.monitor, p.backend.String(), isChat, startTs)
	return nil
}

type ollamaResponse struct {
	Model           string        `json:"model"`
	Done            bool          `json:"done"`
	PromptEvalCount int           `json:"prompt_eval_count"`
	EvalCount       int           `json:"eval_count"`
	Response        string        `json:"response"`
	Message         ollamaMessage `json:"message"`
	DoneReason      string        `json:"done_reason"`
}

type ollamaMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type tokenizeRequest struct {
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
}

type tokenizeResponse struct {
	Tokens []int `json:"tokens"`
}

type streamBody struct {
	inner     io.ReadCloser
	mu        sync.Mutex
	acc       []byte
	recorded  bool
	monitor   *monitor.Monitor
	ollamaURL string
	isChat    bool
	startTs   time.Time
	firstTs   time.Time
}

func newStreamBody(inner io.ReadCloser, mon *monitor.Monitor, ollamaURL string, isChat bool, startTs time.Time) *streamBody {
	if startTs.IsZero() {
		startTs = time.Now()
	}
	return &streamBody{
		inner:     inner,
		monitor:   mon,
		ollamaURL: strings.TrimSuffix(ollamaURL, "/"),
		isChat:    isChat,
		startTs:   startTs,
	}
}

func (s *streamBody) Read(p []byte) (int, error) {
	n, err := s.inner.Read(p)
	if n > 0 {
		s.mu.Lock()
		if len(s.acc) < maxAccumulatedResponseSize {
			s.acc = append(s.acc, p[:n]...)
		}
		if s.firstTs.IsZero() {
			s.firstTs = time.Now()
		}
		s.mu.Unlock()

		s.tryRecord()
	}
	return n, err
}

func (s *streamBody) tryRecord() {
	s.mu.Lock()
	if s.recorded {
		s.mu.Unlock()
		return
	}
	data := make([]byte, len(s.acc))
	copy(data, s.acc)
	s.mu.Unlock()

	var finalMsg *ollamaResponse
	var fullText strings.Builder

	scanner := bufio.NewScanner(bytes.NewReader(data))
	scanner.Buffer(make([]byte, 1024), maxScannerTokenSize)
	scanner.Split(scanLines)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg ollamaResponse
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if s.isChat && msg.Message.Role == "assistant" {
			fullText.WriteString(msg.Message.Content)
		} else if !s.isChat {
			fullText.WriteString(msg.Response)
		}
		if msg.Done {
			finalMsg = &msg
		}
	}

	if finalMsg == nil {
		return
	}

	s.mu.Lock()
	if s.recorded {
		s.mu.Unlock()
		return
	}
	s.recorded = true
	endTs := time.Now()
	firstTs := s.firstTs
	startTs := s.startTs
	s.mu.Unlock()

	fullResponse := fullText.String()
	reasoningText := extractReasoning(fullResponse)
	reasoningDetected := reasoningText != ""

	var tokensPerSecond float64
	var ttftMs int64
	if !firstTs.IsZero() {
		if firstTs.After(startTs) {
			ttftMs = firstTs.Sub(startTs).Milliseconds()
		}
		genDuration := endTs.Sub(startTs).Seconds()
		if genDuration > 0.001 && finalMsg.EvalCount > 0 {
			tokensPerSecond = float64(finalMsg.EvalCount) / genDuration
		}
	}

	reasoningTokens := 0
	if reasoningDetected && finalMsg.Model != "" {
		reasoningTokens = s.countReasoningTokens(finalMsg.Model, reasoningText)
	}

	if reasoningTokens > finalMsg.EvalCount {
		reasoningTokens = finalMsg.EvalCount
	}

	slog.Info("recording metrics",
		"model", finalMsg.Model,
		"prompt_eval", finalMsg.PromptEvalCount,
		"eval", finalMsg.EvalCount,
		"reasoning", reasoningTokens,
		"response_visible", finalMsg.EvalCount-reasoningTokens,
		"tps", tokensPerSecond,
		"ttft_ms", ttftMs,
	)

	if finalMsg.Model != "" && finalMsg.PromptEvalCount >= 0 {
		responseVisibleTokens := finalMsg.EvalCount - reasoningTokens
		if responseVisibleTokens < 0 {
			responseVisibleTokens = 0
		}
		s.monitor.Record(finalMsg.Model, finalMsg.PromptEvalCount, responseVisibleTokens, reasoningTokens, tokensPerSecond, ttftMs)
	}
}

func (s *streamBody) countReasoningTokens(model, text string) int {
	if !modelNameRegex.MatchString(model) {
		slog.Warn("invalid model name for tokenization, using heuristic", "model", model)
		return heuristicTokenCount(text)
	}

	payload := tokenizeRequest{Model: model, Prompt: text}
	body, err := json.Marshal(payload)
	if err != nil {
		slog.Warn("failed to marshal tokenize request, using heuristic", "error", err)
		return heuristicTokenCount(text)
	}

	resp, err := httpClient.Post(s.ollamaURL+"/api/tokenize", "application/json", bytes.NewReader(body))
	if err != nil {
		slog.Warn("tokenize request failed, using heuristic", "error", err)
		return heuristicTokenCount(text)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		slog.Warn("tokenize request returned non-OK status, using heuristic", "status", resp.StatusCode)
		return heuristicTokenCount(text)
	}

	var result tokenizeResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		slog.Warn("failed to decode tokenize response, using heuristic", "error", err)
		return heuristicTokenCount(text)
	}

	return len(result.Tokens)
}

func extractReasoning(text string) string {
	var matches []string
	matches = append(matches, thinkRegex.FindAllString(text, -1)...)
	matches = append(matches, thoughtRegex.FindAllString(text, -1)...)
	matches = append(matches, reasoningTagRegex.FindAllString(text, -1)...)
	if len(matches) > 0 {
		return strings.Join(matches, "\n")
	}

	// If the model opened a reasoning block but did not close it, capture from
	// the first detected opening tag to the end of the text.
	firstIdx := len(text)
	for _, re := range []*regexp.Regexp{thinkStartRegex, thoughtStartRegex, reasoningStartRegex} {
		loc := re.FindStringIndex(text)
		if loc != nil && loc[0] < firstIdx {
			firstIdx = loc[0]
		}
	}
	if firstIdx < len(text) {
		return text[firstIdx:]
	}
	return ""
}

func heuristicTokenCount(text string) int {
	if text == "" {
		return 0
	}
	const charsPerToken = 4 // conservative approximation for English/Spanish
	return (len(text) + charsPerToken - 1) / charsPerToken
}

func (s *streamBody) Close() error {
	s.tryRecord()
	return s.inner.Close()
}

func scanLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[0:i], nil
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
