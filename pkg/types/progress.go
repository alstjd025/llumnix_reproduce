package types

import (
	"sync/atomic"

	"llumnix/pkg/gateway/protocol"
)

// ProgressReport is one request's streaming progress as the gateway observed it
// on the response it relays (gateway --notify-progress, scheduler /progress;
// research ticket C4, 2026-12-08).
//
// The gateway sits on the response path, so it knows exactly when the first
// output token left the engine and how many output tokens have been relayed
// since; the scheduler otherwise has to infer both from the engine's step
// counter (pkg/scheduler/policy/fluidserve_registry.go reconcile). The engine is
// not modified.
type ProgressReport struct {
	// Id is the request id the scheduler placed (the gateway's x-request-id).
	Id string `json:"id"`
	// FirstTokenMs is when the gateway received the first output token, in Unix
	// milliseconds on the gateway's clock; 0 when no output token has been
	// received yet.
	FirstTokenMs int64 `json:"first_token_ms"`
	// Tokens is the cumulative number of output tokens relayed so far, counted
	// from the stream (see pkg/gateway/handler/openai_handler.go countStreamTokens
	// for how a chunk is counted).
	Tokens int64 `json:"tokens"`
}

// ProgressNotice is the body of one /progress call: the reports a gateway
// batched since its previous call, or a single report sent at a request's first
// token.
type ProgressNotice struct {
	GatewayId string           `json:"gateway_id,omitempty"`
	Reports   []ProgressReport `json:"reports"`
}

// StreamProgress is what the gateway has observed of one request's response
// stream, for --notify-progress (research ticket C4). The handler goroutine
// that relays the stream writes it (NoteStreamOutput); the progress reporter
// reads it from another goroutine, hence the atomics.
type StreamProgress struct {
	firstTokenMs atomic.Int64
	tokens       atomic.Int64
}

// FirstTokenMs is the Unix millisecond at which the first output token was
// received, 0 before.
func (p *StreamProgress) FirstTokenMs() int64 { return p.firstTokenMs.Load() }

// Tokens is the cumulative output-token count observed so far.
func (p *StreamProgress) Tokens() int64 { return p.tokens.Load() }

// NoteStreamOutput records one relayed stream event that carried output: add
// tokens counted from the event, or, when absolute > 0, the event's own
// cumulative count (usage.completion_tokens with continuous usage statistics),
// which replaces the running count because it is exact. It reports whether this
// event carried the request's first output token.
func (req *RequestContext) NoteStreamOutput(add, absolute int64, nowMs int64) (first bool) {
	if req.StreamProgress == nil {
		req.StreamProgress = &StreamProgress{}
	}
	p := req.StreamProgress
	switch {
	case absolute > 0:
		if absolute > p.tokens.Load() {
			p.tokens.Store(absolute)
		}
	case add > 0:
		p.tokens.Add(add)
	default:
		return false
	}
	return p.tokens.Load() > 0 && p.firstTokenMs.CompareAndSwap(0, nowMs)
}

// FirstOutputTokenHooks is an optional extension of RequestStateManagementHooks:
// a hooks object that implements it is told when a request's first output token
// has been received (OnFirstOutputToken).
type FirstOutputTokenHooks interface {
	OnFirstOutputToken(req *RequestContext)
}

// OnFirstOutputToken invokes the first-output-token hook when the request's
// hooks implement it; otherwise it does nothing.
func (req *RequestContext) OnFirstOutputToken() {
	if h, ok := req.requestStateManagementHooks.(FirstOutputTokenHooks); ok {
		h.OnFirstOutputToken(req)
	}
}

// CountStreamTokens is how the gateway counts output tokens in one event of an
// engine's streaming /v1/completions response (the gateway converts chat
// requests to completions before forwarding, so every engine stream it relays
// has this form). It returns (add, absolute):
//
//   - absolute = usage.completion_tokens when the event carries usage with a
//     positive completion count. vLLM sends usage on every event when the
//     request asks for stream_options {include_usage, continuous_usage_stats},
//     which the gateway sets on every chat request it converts
//     (pkg/gateway/processor/request_completion_convertor.go); with
//     include_usage alone it sends one final usage-only event. The value is the
//     engine's own cumulative count, so it is exact whatever the event held.
//   - otherwise add = 1 for an event that carries at least one choice. In
//     vLLM's streaming completion server every event with a choice is one
//     RequestOutput delta of the request, and with the default stream_interval
//     of 1, no speculative decoding and n = 1 the engine produces one such
//     delta per engine step that sampled a token for the request: one token. An
//     event whose text is empty still counts (the detokenizer holds back an
//     incomplete UTF-8 sequence or a possible stop string, but the token was
//     produced; vLLM skips an event only when it has neither text nor token ids
//     nor earlier tokens, i.e. a prefill chunk that sampled nothing). The text
//     is not re-tokenized: detokenize-then-tokenize does not round-trip, so the
//     count of events is the exact quantity and the text length is not.
//
// Cases where one event holds several tokens and add = 1 undercounts (the
// direction that makes the scheduler's slack smaller, i.e. more conservative):
// an engine run with stream_interval > 1 (vLLM groups that many tokens per
// event), speculative decoding (accepted draft tokens arrive together), and n
// > 1 or best_of (several choices; the gateway rejects more than one choice for
// completions anyway). In those cases the request should ask for continuous
// usage statistics, and the absolute count is used. Events without a choice
// (the final usage-only event without usage counts, an error object, the
// "[DONE]" marker) add nothing.
func CountStreamTokens(resp *protocol.CompletionResponse) (add, absolute int64) {
	if resp == nil {
		return 0, 0
	}
	if resp.Usage != nil && resp.Usage.CompletionTokens > 0 {
		return 0, int64(resp.Usage.CompletionTokens)
	}
	if len(resp.Choices) > 0 {
		return 1, 0
	}
	return 0, 0
}
