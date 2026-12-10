package llm

import (
	"context"
	"encoding/json"
	"sync"
)

// Fake replays a script of responses in order. It lets you run the whole
// factory (loops, gates, evals) with no API key and no cost.
type Fake struct {
	mu       sync.Mutex
	Script   []Response
	calls    int
	Requests []Request // everything the harness sent, for inspection in tests
}

func (f *Fake) Complete(_ context.Context, req Request) (Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Requests = append(f.Requests, req)
	if f.calls >= len(f.Script) {
		return Response{
			Content:    []Block{{Type: "text", Text: "(fake model: script finished, giving up)"}},
			StopReason: "end_turn",
		}, nil
	}
	r := f.Script[f.calls]
	f.calls++
	return r, nil
}

// WriteThenStop is one scripted "attempt": call write_file once, then finish.
func WriteThenStop(id, path, content string) []Response {
	input, _ := json.Marshal(map[string]string{"path": path, "content": content})
	return []Response{
		{
			Content:    []Block{{Type: "tool_use", ID: "toolu_fake_" + id, Name: "write_file", Input: input}},
			StopReason: "tool_use",
			Usage:      Usage{InputTokens: 900, OutputTokens: 250},
		},
		{
			Content:    []Block{{Type: "text", Text: "Wrote " + path + "."}},
			StopReason: "end_turn",
			Usage:      Usage{InputTokens: 1200, OutputTokens: 15},
		},
	}
}
