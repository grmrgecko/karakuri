package ai

import "context"

// opaqueOpenAIResponses keys the platform Responses API's replayed output
// items. It differs from the Codex key because platform reasoning items carry
// encrypted content the Codex backend never issued.
const opaqueOpenAIResponses = "openai-platform-responses"

// openaiResponsesWire speaks OpenAI's Responses API for API-key connections.
// Newer OpenAI models refuse function tools with reasoning_effort on Chat
// Completions, so chat runs over POST /responses. Model listing, embeddings,
// and window detection stay on the embedded chat-completions wire.
type openaiResponsesWire struct {
	openaiWire
}

// Chat runs one invocation over the Responses API. The reply is assembled
// from the same SSE stream ChatStream forwards.
func (w *openaiResponsesWire) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	return w.chat(ctx, req, nil)
}

// ChatStream forwards Responses API output-text deltas while retaining the
// complete event sequence for the Transcript output.
func (w *openaiResponsesWire) ChatStream(ctx context.Context, req ChatRequest, emit func(string) error) (*ChatResponse, error) {
	return w.chat(ctx, req, emit)
}

func (w *openaiResponsesWire) chat(ctx context.Context, req ChatRequest, emit func(string) error) (*ChatResponse, error) {
	return postResponses(ctx, w.base+"/responses", w.headers(), w.responsesBody(req), emit, opaqueOpenAIResponses, "OpenAI")
}

// responsesBody builds the request. Nothing is stored at OpenAI, so
// reasoning items return with their encrypted content and replay on the next
// tool round.
func (w *openaiResponsesWire) responsesBody(req ChatRequest) map[string]any {
	body := map[string]any{
		"model":   req.Model,
		"input":   responsesInput(req.Messages, opaqueOpenAIResponses),
		"store":   false,
		"stream":  true,
		"include": []string{"reasoning.encrypted_content"},
	}
	if req.System != "" {
		body["instructions"] = req.System
	}
	if len(req.Tools) > 0 {
		body["tools"] = responsesTools(req.Tools)
	}
	if req.Temperature != nil {
		body["temperature"] = *req.Temperature
	}
	if req.MaxTokens > 0 {
		body["max_output_tokens"] = req.MaxTokens
	}
	if req.ReasoningEffort != "" {
		body["reasoning"] = map[string]any{"effort": req.ReasoningEffort, "summary": "auto"}
	}
	if req.CacheKey != "" {
		body["prompt_cache_key"] = req.CacheKey
	}
	if req.JSONOutput {
		format := map[string]any{"type": "json_object"}
		if len(req.JSONSchema) > 0 {
			format = map[string]any{"type": "json_schema", "name": "response", "schema": req.JSONSchema}
		}
		body["text"] = map[string]any{"format": format}
	}
	return body
}
