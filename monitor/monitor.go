package monitor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AldoL23/ollama-context-monitor/internal/config"
)

const (
	modelInfoTTL       = 30 * time.Second
	pollInterval       = 5 * time.Second
	heuristicTokenSize = 4 // caracteres aproximados por token
)

var (
	httpClient = &http.Client{
		Timeout: config.HTTPClientTimeout,
	}

	numCtxRegex      = regexp.MustCompile(`(?im)^\s*PARAMETER\s+num_ctx\s+(\d+)\s*$`)
	temperatureRegex = regexp.MustCompile(`(?im)^\s*PARAMETER\s+temperature\s+([0-9]*\.?[0-9]+)\s*$`)

	// modelNameRegex valida nombres de modelo Ollama permitidos.
	modelNameRegex = regexp.MustCompile(`^[a-zA-Z0-9._:-]+$`)
)

type ContextUsage struct {
	Model               string  `json:"model"`
	PromptTokens        int     `json:"prompt_tokens"`
	ResponseTokens      int     `json:"response_tokens"`
	ReasoningTokens     int     `json:"reasoning_tokens"`
	TotalTokens         int     `json:"total_tokens"`
	ContextLength       int     `json:"context_length"`
	UsagePercent        float64 `json:"usage_percent"`
	Timestamp           int64   `json:"timestamp"`
	Threshold           float64 `json:"threshold"`
	Alert               bool    `json:"alert"`
	TurnNumber          int     `json:"turn_number"`
	AccumContextTokens  int     `json:"accum_context_tokens"`
	AccumResponseTokens int     `json:"accum_response_tokens"`
	RunningTotal        int     `json:"running_total"`
	RunningPercent      float64 `json:"running_percent"`
	ContextRemaining    int     `json:"context_remaining"`
	DurationMs          int64   `json:"duration_ms"`
	TokensPerSecond     float64 `json:"tokens_per_second"`
	TimeToFirstMs       int64   `json:"time_to_first_ms"`
	ReasoningDetected   bool    `json:"reasoning_detected"`
	Temperature         float64 `json:"temperature,omitempty"`
	Quantization        string  `json:"quantization,omitempty"`
}

type ModelStatus struct {
	Model         string  `json:"model"`
	ContextLength int     `json:"context_length"`
	LoadedAt      int64   `json:"loaded_at"`
	Temperature   float64 `json:"temperature,omitempty"`
	Quantization  string  `json:"quantization,omitempty"`
}

type ModelInfo struct {
	ContextLength int
	Temperature   float64
	Quantization  string
	ExpiresAt     time.Time
}

type SessionState struct {
	Model               string
	StartedAt           time.Time
	TurnNumber          int
	TotalResponseTokens int
	TotalContextTokens  int
}

type Monitor struct {
	mu                   sync.RWMutex
	ollamaURL            string
	threshold            float64
	defaultContextLength int
	modelCache           map[string]int
	modelInfoCache       map[string]*ModelInfo
	history              []ContextUsage
	maxHistory           int
	subscribers          []chan ContextUsage
	subMu                sync.Mutex
	sessionMu            sync.Mutex
	activeSession        *SessionState
	status               ModelStatus
	stopCh               chan struct{}
}

func New(ollamaURL string, threshold float64, maxHistory int, defaultContextLength int) *Monitor {
	if defaultContextLength <= 0 {
		defaultContextLength = config.DefaultContextLength
	}
	m := &Monitor{
		ollamaURL:            strings.TrimSuffix(ollamaURL, "/"),
		threshold:            threshold,
		defaultContextLength: defaultContextLength,
		modelCache:           make(map[string]int),
		modelInfoCache:       make(map[string]*ModelInfo),
		history:              make([]ContextUsage, 0, maxHistory),
		maxHistory:           maxHistory,
		status:               ModelStatus{Model: "", ContextLength: 0, LoadedAt: 0},
		stopCh:               make(chan struct{}),
	}
	go m.pollOllamaStatus()
	return m
}

func (m *Monitor) Subscribe(ch chan ContextUsage) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	m.subscribers = append(m.subscribers, ch)
}

func (m *Monitor) Unsubscribe(ch chan ContextUsage) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	newSubs := make([]chan ContextUsage, 0, len(m.subscribers))
	for _, sub := range m.subscribers {
		if sub != ch {
			newSubs = append(newSubs, sub)
		}
	}
	m.subscribers = newSubs
}

func (m *Monitor) notify(usage ContextUsage) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for _, ch := range m.subscribers {
		select {
		case ch <- usage:
		default:
		}
	}
}

func (m *Monitor) GetHistory() []ContextUsage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	result := make([]ContextUsage, len(m.history))
	copy(result, m.history)
	return result
}

func (m *Monitor) GetLatest() *ContextUsage {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if len(m.history) == 0 {
		return nil
	}
	last := m.history[len(m.history)-1]
	return &last
}

func (m *Monitor) GetStatus() ModelStatus {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.status
}

// GetModelInfo returns static model information (context length, temperature,
// quantization) obtained from the Modelfile via /api/show. The information is
// cached for 30 seconds to detect changes automatically.
func (m *Monitor) GetModelInfo(model string) ModelInfo {
	if !isValidModelName(model) {
		return ModelInfo{ExpiresAt: time.Now().Add(modelInfoTTL)}
	}

	m.mu.RLock()
	if info, ok := m.modelInfoCache[model]; ok && time.Now().Before(info.ExpiresAt) {
		m.mu.RUnlock()
		return *info
	}
	m.mu.RUnlock()

	info, err := m.fetchModelInfo(model)
	if err != nil {
		slog.Warn("failed to fetch model info", "model", model, "error", err)
		info = &ModelInfo{
			ContextLength: 0,
			Temperature:   0,
			Quantization:  "",
			ExpiresAt:     time.Now().Add(modelInfoTTL),
		}
	}

	m.mu.Lock()
	m.modelInfoCache[model] = info
	m.mu.Unlock()

	return *info
}

func (m *Monitor) GetModelTemperature(model string) float64 {
	return m.GetModelInfo(model).Temperature
}

func (m *Monitor) GetModelQuantization(model string) string {
	return m.GetModelInfo(model).Quantization
}

func (m *Monitor) GetContextLength(model string) (int, error) {
	if !isValidModelName(model) {
		return 0, fmt.Errorf("invalid model name: %q", model)
	}

	m.mu.RLock()
	if cl, ok := m.modelCache[model]; ok {
		m.mu.RUnlock()
		return cl, nil
	}
	m.mu.RUnlock()

	// 1. Prefer the real context length with which Ollama loaded the model.
	if cl, ok := m.fetchContextLengthFromPS(model); ok {
		m.mu.Lock()
		m.modelCache[model] = cl
		m.mu.Unlock()
		return cl, nil
	}

	// 2. Fallback to Modelfile PARAMETER num_ctx.
	info := m.GetModelInfo(model)
	if info.ContextLength > 0 {
		cl := info.ContextLength
		m.mu.Lock()
		m.modelCache[model] = cl
		m.mu.Unlock()
		return cl, nil
	}

	// 3. Fallback to the configured default context length. We never use the
	// theoretical maximum from /api/show because it does not reflect the real
	// context with which Ollama loaded the model.
	cl := m.defaultContextLength
	m.mu.Lock()
	m.modelCache[model] = cl
	m.mu.Unlock()

	return cl, nil
}

// fetchModelInfo queries /api/show and extracts num_ctx, temperature and quantization.
func (m *Monitor) fetchModelInfo(model string) (*ModelInfo, error) {
	payload, err := json.Marshal(map[string]string{"model": model})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	resp, err := httpClient.Post(
		m.ollamaURL+"/api/show",
		"application/json",
		bytes.NewReader(payload),
	)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch model info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("ollama returned %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Modelfile string                 `json:"modelfile"`
		Details   map[string]interface{} `json:"details"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to parse model info: %w", err)
	}

	info := &ModelInfo{
		ExpiresAt: time.Now().Add(modelInfoTTL),
	}

	if result.Modelfile != "" {
		if matches := numCtxRegex.FindStringSubmatch(result.Modelfile); len(matches) > 1 {
			if v, err := strconv.Atoi(matches[1]); err == nil {
				info.ContextLength = v
			}
		}
		if matches := temperatureRegex.FindStringSubmatch(result.Modelfile); len(matches) > 1 {
			if v, err := strconv.ParseFloat(matches[1], 64); err == nil {
				info.Temperature = v
			}
		}
	}

	if q, ok := result.Details["quantization_level"]; ok {
		switch v := q.(type) {
		case string:
			info.Quantization = v
		case float64:
			info.Quantization = strconv.FormatInt(int64(v), 10)
		}
	}

	return info, nil
}

// fetchContextLengthFromPS queries /api/ps and returns the real context_length
// with which Ollama has the model loaded in memory.
func (m *Monitor) fetchContextLengthFromPS(model string) (int, bool) {
	resp, err := httpClient.Get(m.ollamaURL + "/api/ps")
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, false
	}

	var result struct {
		Models []struct {
			Model   string                 `json:"model"`
			Name    string                 `json:"name"`
			Details map[string]interface{} `json:"details"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return 0, false
	}

	for _, mm := range result.Models {
		name := mm.Model
		if name == "" {
			name = mm.Name
		}
		if name == "" || name != model {
			continue
		}
		clRaw, ok := mm.Details["context_length"]
		if !ok {
			continue
		}
		switch v := clRaw.(type) {
		case float64:
			return int(v), true
		case json.Number:
			n, err := v.Int64()
			if err != nil {
				return 0, false
			}
			return int(n), true
		}
	}

	return 0, false
}

func (m *Monitor) getOrCreateSession(model string) *SessionState {
	m.sessionMu.Lock()
	defer m.sessionMu.Unlock()

	sess := m.activeSession
	if sess != nil && sess.Model == model {
		return sess
	}

	newSess := &SessionState{
		Model:     model,
		StartedAt: time.Now(),
	}
	m.activeSession = newSess
	return newSess
}

func (m *Monitor) Record(model string, promptTokens, responseVisibleTokens, reasoningTokens int, tokensPerSecond float64, timeToFirstMs int64) {
	if !isValidModelName(model) {
		slog.Warn("attempted to record invalid model", "model", model)
		return
	}

	if responseVisibleTokens < 0 {
		responseVisibleTokens = 0
	}
	totalOutputTokens := responseVisibleTokens + reasoningTokens

	cl, err := m.GetContextLength(model)
	if err != nil {
		slog.Warn("could not get context length, using default", "model", model, "error", err, "default", m.defaultContextLength)
		cl = m.defaultContextLength
	}

	info := m.GetModelInfo(model)

	sess := m.getOrCreateSession(model)

	// Ollama's prompt_eval_count already includes all the history that could be
	// loaded into context, so the real context used this turn is prompt + output.
	// It is not accumulated across turns.
	totalUsedThisTurn := promptTokens + totalOutputTokens

	m.sessionMu.Lock()
	sess.TurnNumber++
	sess.TotalResponseTokens += totalOutputTokens
	sess.TotalContextTokens = totalUsedThisTurn
	turnNumber := sess.TurnNumber
	accumResp := sess.TotalResponseTokens
	accumCtx := sess.TotalContextTokens
	durationMs := time.Since(sess.StartedAt).Milliseconds()
	m.sessionMu.Unlock()

	usagePercent := float64(totalUsedThisTurn) / float64(cl) * 100
	alert := usagePercent >= m.threshold

	// The real context Ollama has in memory is the one from the current turn.
	runningTotal := totalUsedThisTurn
	runningPercent := float64(runningTotal) / float64(cl) * 100
	contextRemaining := cl - runningTotal
	if contextRemaining < 0 {
		contextRemaining = 0
	}

	usage := ContextUsage{
		Model:               model,
		PromptTokens:        promptTokens,
		ResponseTokens:      responseVisibleTokens,
		ReasoningTokens:     reasoningTokens,
		TotalTokens:         totalUsedThisTurn,
		ContextLength:       cl,
		UsagePercent:        usagePercent,
		Timestamp:           time.Now().UnixMilli(),
		Threshold:           m.threshold,
		Alert:               alert,
		TurnNumber:          turnNumber,
		AccumContextTokens:  accumCtx,
		AccumResponseTokens: accumResp,
		RunningTotal:        runningTotal,
		RunningPercent:      runningPercent,
		ContextRemaining:    contextRemaining,
		DurationMs:          durationMs,
		TokensPerSecond:     tokensPerSecond,
		TimeToFirstMs:       timeToFirstMs,
		ReasoningDetected:   reasoningTokens > 0,
		Temperature:         info.Temperature,
		Quantization:        info.Quantization,
	}

	m.mu.Lock()
	m.history = append(m.history, usage)
	if len(m.history) > m.maxHistory {
		m.history = m.history[len(m.history)-m.maxHistory:]
	}
	m.status.Model = model
	m.status.ContextLength = cl
	m.status.Temperature = info.Temperature
	m.status.Quantization = info.Quantization
	if m.status.LoadedAt == 0 {
		m.status.LoadedAt = time.Now().UnixMilli()
	}
	m.mu.Unlock()

	m.notify(usage)

	if alert {
		slog.Warn("context usage alert",
			"model", model,
			"usage_percent", usagePercent,
			"used", totalUsedThisTurn,
			"max", cl,
			"turn", turnNumber,
			"input", promptTokens,
			"output", responseVisibleTokens,
			"reasoning", reasoningTokens,
		)
	} else {
		slog.Info("context usage",
			"model", model,
			"usage_percent", usagePercent,
			"used", totalUsedThisTurn,
			"max", cl,
			"turn", turnNumber,
			"input", promptTokens,
			"output", responseVisibleTokens,
			"reasoning", reasoningTokens,
			"tps", tokensPerSecond,
		)
	}
}

func (m *Monitor) Stop() {
	close(m.stopCh)
}

func (m *Monitor) pollOllamaStatus() {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.updateStatusFromOllama()
		}
	}
}

func (m *Monitor) updateStatusFromOllama() {
	resp, err := httpClient.Get(m.ollamaURL + "/api/ps")
	if err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return
	}

	var result struct {
		Models []struct {
			Model   string                 `json:"model"`
			Name    string                 `json:"name"`
			Details map[string]interface{} `json:"details"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return
	}

	if len(result.Models) == 0 {
		return
	}

	modelName := result.Models[0].Model
	if modelName == "" {
		modelName = result.Models[0].Name
	}
	if modelName == "" || !isValidModelName(modelName) {
		return
	}

	// Use the real context_length from /api/ps if available.
	cl := 0
	if clRaw, ok := result.Models[0].Details["context_length"]; ok {
		switch v := clRaw.(type) {
		case float64:
			cl = int(v)
		case json.Number:
			n, err := v.Int64()
			if err == nil {
				cl = int(n)
			}
		}
	}
	if cl == 0 {
		var err error
		cl, err = m.GetContextLength(modelName)
		if err != nil {
			return
		}
	} else {
		m.mu.Lock()
		m.modelCache[modelName] = cl
		m.mu.Unlock()
	}

	info := m.GetModelInfo(modelName)

	m.mu.Lock()
	m.status.Model = modelName
	m.status.ContextLength = cl
	m.status.Temperature = info.Temperature
	m.status.Quantization = info.Quantization
	if m.status.LoadedAt == 0 {
		m.status.LoadedAt = time.Now().UnixMilli()
	}
	m.mu.Unlock()
}

// isValidModelName verifies that the model name only contains characters
// allowed by Ollama.
func isValidModelName(model string) bool {
	return model != "" && modelNameRegex.MatchString(model)
}
