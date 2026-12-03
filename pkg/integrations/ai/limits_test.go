package ai

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// TestParseCatalogLimits reads a catalog excerpt shaped like the published
// models.dev api.json (2026-12): first-party providers carry no API URL and
// are found by provider name; gateways list an OpenAI-compatible base URL
// matched against the connection's, with or without /v1. Models without
// limits and entries that do not decode are skipped, not fatal.
func TestParseCatalogLimits(t *testing.T) {
	raw := []byte(`{
		"anthropic": {"id": "anthropic", "env": ["ANTHROPIC_API_KEY"], "npm": "@ai-sdk/anthropic", "name": "Anthropic",
			"models": {
				"claude-opus-5-5": {"id": "claude-opus-5-5", "tool_call": true, "limit": {"context": 1000000, "output": 128000}, "cost": {"input": 4, "output": 20}},
				"claude-unlisted": {"id": "claude-unlisted"},
				"broken": "not an object"
			}},
		"openrouter": {"id": "openrouter", "api": "https://openrouter.ai/api/v1", "name": "OpenRouter",
			"models": {"openai/gpt-5": {"id": "openai/gpt-5", "limit": {"context": 400000, "input": 272000, "output": 128000}}}},
		"google": {"id": "google", "name": "Google",
			"models": {"gemini-2.5-pro": {"id": "gemini-2.5-pro", "limit": {"context": 1048576, "output": 65536}}}},
		"empty": {"id": "empty", "models": {}}
	}`)
	providers, err := parseCatalog(raw)
	require.NoError(t, err)
	assert.NotContains(t, providers, "empty", "a provider with no listed limits is dropped")
	c := newModelCatalog(catalogFile{Providers: providers})

	cases := []struct {
		name     string
		provider string
		baseURL  string
		model    string
		want     ModelLimits
	}{
		{"first-party provider by name", ProviderAnthropic, "https://api.anthropic.com", "claude-opus-5-5", ModelLimits{Context: 1000000, Output: 128000}},
		{"model without limits", ProviderAnthropic, "https://api.anthropic.com", "claude-unlisted", ModelLimits{}},
		{"gateway by base URL", ProviderOpenAICompat, "https://openrouter.ai/api/v1/", "openai/gpt-5", ModelLimits{Context: 400000, Output: 128000}},
		{"gateway without /v1", ProviderOpenAICompat, "https://OpenRouter.ai/api", "openai/gpt-5", ModelLimits{Context: 400000, Output: 128000}},
		{"Gemini resource name", ProviderGemini, "https://generativelanguage.googleapis.com", "models/gemini-2.5-pro", ModelLimits{Context: 1048576, Output: 65536}},
		{"unknown local server", ProviderOllama, "http://localhost:11434/v1", "openai/gpt-5", ModelLimits{}},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, c.lookup(tc.provider, tc.baseURL, tc.model), "limits for %s", tc.name)
	}

	_, err = parseCatalog([]byte(`{"anthropic": {"models": {}}}`))
	assert.Error(t, err, "a catalog that lists no limits must not replace a working one")
}

// TestOutputLimit pins the default reply size: the model's listed output cap
// (32,000 when unlisted, never above 256,000), lowered to the room the
// prompt leaves in the window after 1% headroom and a 15% estimate margin,
// and never below 1,024.
func TestOutputLimit(t *testing.T) {
	cases := []struct {
		name   string
		limits ModelLimits
		input  int
		want   int
	}{
		{"listed cap with ample room", ModelLimits{Context: 1000000, Output: 128000}, 20000, 128000},
		{"unlisted model", ModelLimits{}, 20000, 32000},
		{"cap above the ceiling", ModelLimits{Output: 400000}, 0, 256000},
		// 32,768 × 0.99 = 32,440; 20,000 × 1.15 = 23,000; 32,440 − 23,000 = 9,440.
		{"fitted to the window", ModelLimits{Context: 32768, Output: 32000}, 20000, 9440},
		// 8,192 × 0.99 = 8,110; 8,000 × 1.15 = 9,200 leaves no room, so the floor holds.
		{"floor when the window is full", ModelLimits{Context: 8192}, 8000, 1024},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, outputLimit(tc.limits, tc.input), "output limit for %s", tc.name)
	}
}

// TestDriverFillsAnthropicMaxTokensFromCatalog pins the regression where
// every Anthropic request without a configured limit asked for 4,096 output
// tokens, which cut large tool calls off mid-argument. The shipped catalog
// lists Claude Opus 5.5 at a 128,000-token output cap.
func TestDriverFillsAnthropicMaxTokensFromCatalog(t *testing.T) {
	var captured map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captured = captureJSON(t, r)
		_, _ = w.Write([]byte(`{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()

	d := &Driver{
		kind: KindAI, provider: ProviderAnthropic, baseURL: srv.URL,
		wire: &anthropicWire{base: srv.URL}, log: zap.NewNop(),
		reported: map[string]reportedWindow{}, learned: map[string]int{},
	}
	_, err := d.Chat(context.Background(), ChatRequest{Model: "claude-opus-5-5", Messages: []Message{{Role: RoleUser, Text: "hello"}}})
	require.NoError(t, err)
	assert.Equal(t, float64(128000), captured["max_tokens"], "an unset limit must follow the model's catalog output cap")
}

// TestAnthropicWireStreamTruncatedToolCall replays the stream Anthropic sends
// when max_tokens cuts a tool call off: input_json_delta stops mid-object and
// message_delta carries stop_reason "max_tokens". The response must survive
// with the call marked invalid, its raw input kept for the error result, and
// empty input in the replay, since the API requires an object there.
func TestAnthropicWireStreamTruncatedToolCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(
			"event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":40}}}\n\n" +
				"event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"tool_use\",\"id\":\"toolu_1\",\"name\":\"patch_flow_graph\",\"input\":{}}}\n\n" +
				"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":\"{\\\"flow_id\\\":\\\"f1\\\",\\\"nodes\\\":[{\\\"id\"}}\n\n" +
				"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n" +
				"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"max_tokens\"},\"usage\":{\"output_tokens\":4096}}\n\n" +
				"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n",
		))
	}))
	defer srv.Close()

	resp, err := (&anthropicWire{base: srv.URL}).ChatStream(context.Background(), ChatRequest{
		Model: "claude-test", Messages: []Message{{Role: RoleUser, Text: "edit"}},
	}, func(string) error { return nil })
	require.NoError(t, err, "a cut-off tool call must reach the caller as a response, not a failed request")
	assert.True(t, resp.OutputLimited(), "max_tokens is Anthropic's output-limit stop reason")
	require.Len(t, resp.ToolCalls, 1)
	call := resp.ToolCalls[0]
	assert.True(t, call.Invalid())
	assert.Equal(t, `{"flow_id":"f1","nodes":[{"id`, call.InvalidInput)
	assert.Empty(t, call.Args)
	assert.Contains(t, call.InputError(true), "output token limit", "the model must learn why the call did not run")
	assert.Contains(t, call.InputError(true), `{"flow_id":"f1","nodes":[{"id`, "the error quotes the input the model sent")
	assert.JSONEq(t, `[{"type":"tool_use","id":"toolu_1","name":"patch_flow_graph","input":{}}]`, string(resp.OpaqueState["anthropic"]))
}
