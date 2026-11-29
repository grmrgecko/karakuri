package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOpenAIResponsesWireToolRound pins the platform Responses API contract.
// gpt-6.1-sol returns 400 "Function tools with reasoning_effort are not
// supported ... in /v1/chat/completions", so API-key OpenAI connections send
// tools and reasoning to /v1/responses. With store false, reasoning only
// replays when its encrypted content was requested. The stream events are
// trimmed from api.openai.com responses captured on 2026-11-29.
func TestOpenAIResponsesWireToolRound(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/responses", r.URL.Path, "tools with reasoning are only accepted on the Responses API")
		assert.Equal(t, "Bearer sk-test", r.Header.Get("Authorization"))
		body = captureJSON(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: response.output_item.done\n" +
			`data: {"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"type":"reasoning","id":"rs_1","encrypted_content":"gAAA","summary":[{"type":"summary_text","text":"Need the weather tool."}]}}` + "\n\n" +
			"event: response.output_item.done\n" +
			`data: {"type":"response.output_item.done","sequence_number":9,"output_index":1,"item":{"type":"function_call","id":"fc_1","call_id":"call_8db6","name":"weather","arguments":"{\"city\":\"Paris\"}","status":"completed"}}` + "\n\n" +
			"event: response.completed\n" +
			`data: {"type":"response.completed","sequence_number":10,"response":{"status":"completed","usage":{"input_tokens":61,"input_tokens_details":{"cached_tokens":0},"output_tokens":19}}}` + "\n\n"))
	}))
	defer srv.Close()

	w := &openaiResponsesWire{openaiWire: openaiWire{base: srv.URL + "/v1", key: "sk-test"}}
	resp, err := w.Chat(context.Background(), ChatRequest{
		Model:           "gpt-6.1-sol",
		System:          "Use tools.",
		CacheKey:        "conversation-1",
		MaxTokens:       2000,
		ReasoningEffort: "low",
		JSONOutput:      true,
		JSONSchema:      map[string]any{"type": "object"},
		Tools:           []ToolDef{{Name: "weather", Description: "Get weather", Schema: map[string]any{"type": "object"}}},
		Messages:        []Message{{Role: RoleUser, Text: "What is the weather in Paris?"}},
	})
	require.NoError(t, err)

	// Request shape.
	assert.NotContains(t, body, "reasoning_effort", "effort rides the Responses reasoning object")
	assert.Equal(t, map[string]any{"effort": "low", "summary": "auto"}, body["reasoning"])
	assert.Equal(t, "Use tools.", body["instructions"], "the system prompt is the Responses instructions field")
	assert.Equal(t, false, body["store"], "conversations are not retained at OpenAI")
	assert.Equal(t, []any{"reasoning.encrypted_content"}, body["include"], "store false needs encrypted reasoning to replay it")
	assert.EqualValues(t, 2000, body["max_output_tokens"])
	assert.Equal(t, "conversation-1", body["prompt_cache_key"])
	assert.Equal(t, map[string]any{"format": map[string]any{"type": "json_schema", "name": "response", "schema": map[string]any{"type": "object"}}},
		body["text"], "structured output uses text.format, not response_format")
	tool := body["tools"].([]any)[0].(map[string]any)
	assert.Equal(t, "weather", tool["name"], "Responses tools are flat, not nested under function")

	// Response and replay.
	require.Len(t, resp.ToolCalls, 1)
	assert.Equal(t, ToolCall{ID: "call_8db6", Name: "weather", Args: map[string]any{"city": "Paris"}}, resp.ToolCalls[0])
	assert.Equal(t, "Need the weather tool.", resp.ReasoningSummary)
	assert.Equal(t, Usage{InputTokens: 61, OutputTokens: 19}, resp.Usage)
	require.Contains(t, resp.OpaqueState, opaqueOpenAIResponses, "platform output items are kept apart from Codex replay state")
	replay := responsesInput([]Message{
		{Role: RoleAssistant, ToolCalls: resp.ToolCalls, OpaqueState: resp.OpaqueState},
		{Role: RoleTool, ToolCallID: "call_8db6", Text: "18C sunny"},
	}, opaqueOpenAIResponses)
	require.Len(t, replay, 3, "reasoning and the raw function call replay ahead of the tool output")
	var reasoning map[string]any
	require.NoError(t, json.Unmarshal(replay[0].(json.RawMessage), &reasoning))
	assert.Equal(t, "gAAA", reasoning["encrypted_content"], "encrypted reasoning returns unchanged on the next round")
	codex := responsesInput([]Message{{Role: RoleAssistant, ToolCalls: resp.ToolCalls, OpaqueState: resp.OpaqueState}}, opaqueCodexResponses)
	_, rebuilt := codex[0].(map[string]any)
	assert.True(t, rebuilt, "the Codex wire rebuilds the call instead of replaying platform reasoning")
}
