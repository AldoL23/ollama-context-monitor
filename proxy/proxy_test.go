package proxy

import (
	"strings"
	"testing"
)

func TestExtractReasoning(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "think block closed",
			input:    "<think>reasoning</think>answer",
			expected: "<think>reasoning</think>",
		},
		{
			name:     "thought block closed",
			input:    "<thought>step 1</thought>answer",
			expected: "<thought>step 1</thought>",
		},
		{
			name:     "reasoning block closed",
			input:    "<reasoning>step 1</reasoning>answer",
			expected: "<reasoning>step 1</reasoning>",
		},
		{
			name:     "multiple blocks",
			input:    "<think>a</think> visible <thought>b</thought>",
			expected: "<think>a</think>\n<thought>b</thought>",
		},
		{
			name:     "unclosed think block",
			input:    "answer <think>still thinking",
			expected: "<think>still thinking",
		},
		{
			name:     "no reasoning",
			input:    "just an answer",
			expected: "",
		},
		{
			name:     "case insensitive",
			input:    "<THINK>reasoning</THINK>answer",
			expected: "<THINK>reasoning</THINK>",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractReasoning(tt.input)
			if got != tt.expected {
				t.Errorf("extractReasoning(%q) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestHeuristicTokenCount(t *testing.T) {
	tests := []struct {
		input    string
		expected int
	}{
		{"", 0},
		{"a", 1},
		{"abcd", 1},
		{"abcde", 2},
		{"abcdefghij", 3},
	}

	for _, tt := range tests {
		got := heuristicTokenCount(tt.input)
		if got != tt.expected {
			t.Errorf("heuristicTokenCount(%q) = %d, want %d", tt.input, got, tt.expected)
		}
	}
}

func TestExtractReasoningDoesNotUseBackreferences(t *testing.T) {
	// Ensure the regex compilation at init time did not panic due to \1.
	// If we reach here, the package initialized successfully.
	if thinkRegex == nil || thoughtRegex == nil || reasoningTagRegex == nil {
		t.Fatal("reasoning regexes were not compiled")
	}
}

func TestExtractReasoningIgnoresUnmatchedCloseTag(t *testing.T) {
	input := "<think>a</think> random </think>"
	got := extractReasoning(input)
	if !strings.Contains(got, "<think>a</think>") {
		t.Errorf("expected first closed block, got %q", got)
	}
}
