package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Autumn-27/norma/llm"
)

// captureAnthropic builds a provider against a fake Anthropic endpoint and returns
// the JSON body of one Complete call made with req.
func captureAnthropic(t *testing.T, model, thinking, effort string, req llm.CompletionRequest) map[string]any {
	t.Helper()
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(b, &body); err != nil {
			t.Errorf("request body is not JSON: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	}))
	defer srv.Close()
	c := ConfigFrom("anthropic", model, srv.URL, "test-key", "")
	c.ThinkingType = thinking
	c.ReasoningEffort = effort
	prov, err := c.NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := prov.Complete(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	return body
}

func thinkingOf(body map[string]any) string {
	m, _ := body["thinking"].(map[string]any)
	s, _ := m["type"].(string)
	return s
}

func auxRequest() llm.CompletionRequest {
	temp := 0.0
	return llm.CompletionRequest{
		System:      []string{"judge"},
		Messages:    []llm.Message{llm.UserText("x")},
		MaxTokens:   1024,
		Temperature: &temp,
		Thinking:    "disabled",
	}
}

// Claude Opus 5.5 rejects thinking "disabled" and sampling values: an auxiliary
// "thinking off" call must go out as adaptive, without temperature, with room for
// the thinking it can no longer switch off.
func TestCompatAlwaysThinkingModelAuxCall(t *testing.T) {
	body := captureAnthropic(t, "claude-opus-5-5", "", "", auxRequest())
	if got := thinkingOf(body); got != "adaptive" {
		t.Fatalf("thinking.type = %q, want adaptive", got)
	}
	if _, ok := body["temperature"]; ok {
		t.Fatalf("temperature must not be sent: %v", body)
	}
	if mt, _ := body["max_tokens"].(float64); mt < alwaysThinkingMinTokens {
		t.Fatalf("max_tokens = %v, want >= %d", mt, alwaysThinkingMinTokens)
	}
}

// Models that can switch thinking off keep the auxiliary call cheap (disabled,
// small max_tokens) and only lose the sampling value.
func TestCompatOpus48KeepsDisabledDropsTemperature(t *testing.T) {
	body := captureAnthropic(t, "claude-opus-4-8", "", "", auxRequest())
	if got := thinkingOf(body); got != "disabled" {
		t.Fatalf("thinking.type = %q, want disabled", got)
	}
	if _, ok := body["temperature"]; ok {
		t.Fatalf("temperature must not be sent: %v", body)
	}
	if mt, _ := body["max_tokens"].(float64); mt != 1024 {
		t.Fatalf("max_tokens = %v, want 1024", mt)
	}
}

// "enabled" without budget_tokens is invalid on every Anthropic model; the profile
// value is sent as adaptive.
func TestCompatEnabledProfileBecomesAdaptive(t *testing.T) {
	body := captureAnthropic(t, "claude-opus-4-8", "enabled", "high", llm.CompletionRequest{Messages: []llm.Message{llm.UserText("x")}})
	if got := thinkingOf(body); got != "adaptive" {
		t.Fatalf("thinking.type = %q, want adaptive", got)
	}
}

func TestAnthropicAlwaysThinks(t *testing.T) {
	cases := []struct {
		model, effort string
		want          bool
	}{
		{"claude-opus-5-5", "", true},
		{"us.anthropic.claude-sonnet-5-5", "", true},
		{"claude-fable-5-2", "", true},
		{"claude-opus-5", "high", false},
		{"claude-opus-5", "max", true},
		{"claude-haiku-5-5", "xhigh", true},
		{"claude-opus-4-8", "max", false},
		{"claude-sonnet-4-6", "", false},
	}
	for _, c := range cases {
		if got := anthropicAlwaysThinks(c.model, c.effort); got != c.want {
			t.Errorf("anthropicAlwaysThinks(%q, %q) = %v, want %v", c.model, c.effort, got, c.want)
		}
	}
}
