package ai

import (
	"context"
	"math"
)

const (
	// outputTokenFallback is the output limit for a model the catalog does
	// not list.
	outputTokenFallback = 32000
	// outputTokenMax caps the output limit however much a model allows.
	outputTokenMax = 256000
	// outputTokenMin is the smallest output limit requested, reached only
	// when the prompt has nearly filled the window.
	outputTokenMin = 1024
	// estimateError widens the four-characters-per-token prompt estimate,
	// which runs low on dense text such as code and JSON.
	estimateError = 0.15
	// windowHeadroom is the share of the window left unused when the output
	// limit is fitted to the room the prompt leaves. Providers count a few
	// tokens more than the estimate (chat templates, tool schemas), and
	// strict ones reject a prompt plus output past the window.
	windowHeadroom = 0.01
)

// outputLimit is the output token limit requested when a caller sets none:
// the model's listed output cap, or the fallback, fitted to the room the
// estimated prompt leaves in the context window.
func outputLimit(limits ModelLimits, inputTokens int) int {
	requested := limits.Output
	if requested <= 0 {
		requested = outputTokenFallback
	}
	requested = min(requested, outputTokenMax)
	if inputTokens <= 0 || limits.Context <= 0 {
		return requested
	}
	room := int(math.Floor(float64(limits.Context)*(1-windowHeadroom))) - int(math.Ceil(float64(inputTokens)*(1+estimateError)))
	return min(requested, max(outputTokenMin, room))
}

// ModelLimits returns the context window and output cap for a model on this
// connection. The window follows ContextWindow; the output cap comes from
// the model catalog. Zero means unknown.
func (d *Driver) ModelLimits(ctx context.Context, model string) ModelLimits {
	return ModelLimits{
		Context: d.ContextWindow(ctx, model),
		Output:  CatalogLimits(d.provider, d.baseURL, model).Output,
	}
}

// withOutputLimit fills the output limit of a request that sets none. The
// ChatGPT account backend chooses its own limit, so its requests are left
// unchanged.
func (d *Driver) withOutputLimit(ctx context.Context, req ChatRequest) ChatRequest {
	if req.MaxTokens > 0 {
		return req
	}
	if _, ok := d.wire.(*codexWire); ok {
		return req
	}
	req.MaxTokens = outputLimit(d.ModelLimits(ctx, req.Model), estimateRequest(req))
	return req
}
