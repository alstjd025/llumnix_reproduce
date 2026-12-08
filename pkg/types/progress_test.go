package types

import (
	"testing"

	"llumnix/pkg/gateway/protocol"
)

// How the gateway counts a relayed stream (--notify-progress, research ticket C4):
// one token per event with a choice, the event's usage.completion_tokens when present.
func TestCountStreamTokens(t *testing.T) {
	for _, tc := range []struct {
		name          string
		resp          *protocol.CompletionResponse
		add, absolute int64
	}{
		{"nil", nil, 0, 0},
		{"one choice", &protocol.CompletionResponse{Choices: []protocol.CompletionChoice{{Text: "a"}}}, 1, 0},
		{"empty text still a token", &protocol.CompletionResponse{Choices: []protocol.CompletionChoice{{Text: ""}}}, 1, 0},
		{"continuous usage", &protocol.CompletionResponse{Choices: []protocol.CompletionChoice{{Text: "a"}},
			Usage: &protocol.Usage{CompletionTokens: 7}}, 0, 7},
		{"usage-only final event", &protocol.CompletionResponse{Usage: &protocol.Usage{CompletionTokens: 9}}, 0, 9},
		{"no choice, no usage", &protocol.CompletionResponse{}, 0, 0},
	} {
		add, abs := CountStreamTokens(tc.resp)
		if add != tc.add || abs != tc.absolute {
			t.Errorf("%s: (%d, %d), want (%d, %d)", tc.name, add, abs, tc.add, tc.absolute)
		}
	}
}

func TestNoteStreamOutput(t *testing.T) {
	req := &RequestContext{}
	if req.NoteStreamOutput(0, 0, 100) {
		t.Fatalf("an event without output is not a first token")
	}
	if !req.NoteStreamOutput(1, 0, 200) {
		t.Fatalf("the first counted token is the first token")
	}
	if req.NoteStreamOutput(1, 0, 300) {
		t.Fatalf("only one first token")
	}
	if got := req.StreamProgress.FirstTokenMs(); got != 200 {
		t.Fatalf("first token at %d, want 200", got)
	}
	req.NoteStreamOutput(0, 10, 400)
	if got := req.StreamProgress.Tokens(); got != 10 {
		t.Fatalf("absolute count replaces the running count: %d", got)
	}
	req.NoteStreamOutput(0, 4, 500)
	if got := req.StreamProgress.Tokens(); got != 10 {
		t.Fatalf("a smaller absolute count does not lower the count: %d", got)
	}
}
