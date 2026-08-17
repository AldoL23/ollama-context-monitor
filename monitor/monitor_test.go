package monitor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

const defaultTestContextLength = 4096

func newMockOllamaServer(contextLength int) *httptest.Server {
	return newMockOllamaServerWithConfig(contextLength, 0, "", "")
}

func newMockOllamaServerWithPS(showContextLength, psContextLength int) *httptest.Server {
	return newMockOllamaServerWithConfig(showContextLength, psContextLength, "", "")
}

func newMockOllamaServerWithConfig(showContextLength, psContextLength int, modelfile, quantization string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/show":
			resp := map[string]interface{}{
				"model_info": map[string]interface{}{
					"llama.context_length": showContextLength,
				},
			}
			if modelfile != "" {
				resp["modelfile"] = modelfile
			}
			details := map[string]interface{}{}
			if quantization != "" {
				details["quantization_level"] = quantization
			}
			resp["details"] = details
			json.NewEncoder(w).Encode(resp)
		case "/api/ps":
			models := []interface{}{}
			if psContextLength > 0 {
				models = append(models, map[string]interface{}{
					"model": "test-model",
					"name":  "test-model",
					"details": map[string]interface{}{
						"context_length": psContextLength,
					},
				})
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"models": models})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestRecordPerTurnContext(t *testing.T) {
	server := newMockOllamaServer(1000)
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)

	m.Record("test-model", 100, 40, 10, 10.0, 150)
	m.Record("test-model", 150, 30, 5, 12.0, 100)

	history := m.GetHistory()
	if len(history) != 2 {
		t.Fatalf("expected 2 history entries, got %d", len(history))
	}

	first := history[0]
	if first.TurnNumber != 1 {
		t.Errorf("first turn number = %d, want 1", first.TurnNumber)
	}
	if first.TotalTokens != 150 {
		t.Errorf("first total tokens = %d, want 150", first.TotalTokens)
	}
	if first.RunningTotal != 150 {
		t.Errorf("first running total = %d, want 150", first.RunningTotal)
	}
	if first.AccumContextTokens != 150 {
		t.Errorf("first accum context tokens = %d, want 150", first.AccumContextTokens)
	}

	second := history[1]
	if second.TurnNumber != 2 {
		t.Errorf("second turn number = %d, want 2", second.TurnNumber)
	}
	if second.TotalTokens != 185 {
		t.Errorf("second total tokens = %d, want 185", second.TotalTokens)
	}
	// RunningTotal debe reflejar el contexto real del turno actual, no acumular.
	if second.RunningTotal != 185 {
		t.Errorf("second running total = %d, want 185", second.RunningTotal)
	}
	if second.AccumResponseTokens != 85 {
		t.Errorf("second accum response tokens = %d, want 85", second.AccumResponseTokens)
	}
	if second.ContextRemaining != defaultTestContextLength-185 {
		t.Errorf("second context remaining = %d, want %d", second.ContextRemaining, defaultTestContextLength-185)
	}
}

func TestRecordAlert(t *testing.T) {
	server := newMockOllamaServerWithPS(100, 100)
	defer server.Close()

	m := New(server.URL, 80.0, 100, defaultTestContextLength)

	m.Record("test-model", 90, 0, 0, 0, 0)

	latest := m.GetLatest()
	if latest == nil {
		t.Fatal("expected latest entry")
	}
	if !latest.Alert {
		t.Errorf("expected alert to be true, got %v", latest.Alert)
	}
	if latest.UsagePercent < 80.0 {
		t.Errorf("usage percent = %f, want >= 80", latest.UsagePercent)
	}
}

func TestRecordNewModelResetsSession(t *testing.T) {
	server := newMockOllamaServer(1000)
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)

	m.Record("model-a", 100, 10, 0, 0, 0)
	m.Record("model-b", 50, 5, 0, 0, 0)

	history := m.GetHistory()
	if len(history) != 2 {
		t.Fatalf("expected 2 history entries, got %d", len(history))
	}

	if history[0].TurnNumber != 1 || history[1].TurnNumber != 1 {
		t.Errorf("expected both turns to be 1, got %d and %d", history[0].TurnNumber, history[1].TurnNumber)
	}

	if history[1].RunningTotal != 55 {
		t.Errorf("model-b running total = %d, want 55", history[1].RunningTotal)
	}
}

func TestFetchContextLengthDefaultFallback(t *testing.T) {
	server := newMockOllamaServer(8192)
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)
	cl, err := m.GetContextLength("llama3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cl != defaultTestContextLength {
		t.Errorf("context length = %d, want %d (default fallback, not /api/show theoretical)", cl, defaultTestContextLength)
	}
}

func TestFetchContextLengthFromPS(t *testing.T) {
	server := newMockOllamaServerWithPS(131072, 4096)
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)
	cl, err := m.GetContextLength("test-model")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cl != 4096 {
		t.Errorf("context length = %d, want 4096 (real from /api/ps)", cl)
	}
}

func TestFetchContextLengthFromModelfile(t *testing.T) {
	modelfile := `FROM llama3.2
PARAMETER num_ctx 8192
`
	server := newMockOllamaServerWithConfig(131072, 0, modelfile, "")
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)
	cl, err := m.GetContextLength("llama3")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cl != 8192 {
		t.Errorf("context length = %d, want 8192 (from Modelfile)", cl)
	}
}

func TestModelInfoParsesTemperatureAndQuantization(t *testing.T) {
	modelfile := `FROM deepseek-r1:1.5b
PARAMETER num_ctx 16384
PARAMETER temperature 0.75
`
	server := newMockOllamaServerWithConfig(131072, 0, modelfile, "Q4_K_M")
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)
	info := m.GetModelInfo("deepseek-r1:1.5b")

	if info.ContextLength != 16384 {
		t.Errorf("context length = %d, want 16384", info.ContextLength)
	}
	if info.Temperature != 0.75 {
		t.Errorf("temperature = %f, want 0.75", info.Temperature)
	}
	if info.Quantization != "Q4_K_M" {
		t.Errorf("quantization = %q, want Q4_K_M", info.Quantization)
	}
}

func TestModelInfoCacheTTL(t *testing.T) {
	modelfile := `FROM test
PARAMETER num_ctx 4096
`
	server := newMockOllamaServerWithConfig(131072, 0, modelfile, "Q4_0")
	defer server.Close()

	m := New(server.URL, 85.0, 100, defaultTestContextLength)

	info1 := m.GetModelInfo("test")
	if info1.ContextLength != 4096 {
		t.Fatalf("first context length = %d, want 4096", info1.ContextLength)
	}

	// Simular que la caché expiró.
	m.mu.Lock()
	m.modelInfoCache["test"].ExpiresAt = time.Now().Add(-1 * time.Second)
	m.mu.Unlock()

	// Cambiar el mock (simular Modelfile modificado).
	server.Close()
	newServer := newMockOllamaServerWithConfig(131072, 0, `FROM test
PARAMETER num_ctx 8192
`, "Q4_0")
	defer newServer.Close()
	m.ollamaURL = newServer.URL

	info2 := m.GetModelInfo("test")
	if info2.ContextLength != 8192 {
		t.Errorf("second context length = %d, want 8192 (cache should have refreshed)", info2.ContextLength)
	}
}
