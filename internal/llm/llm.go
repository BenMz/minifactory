// Package llm holds the factory's internal message format (blocks: text, tool_use,
// tool_result), a Model interface, a scripted Fake, and the OpenRouter adapter.
package llm

import (
	"context"
	"encoding/json"
)

// Block is one content block: text, tool_use (model asks to run a tool)
// or tool_result (we answer that request).
type Block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   string          `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

type Message struct {
	Role    string  `json:"role"` // "user" or "assistant"
	Content []Block `json:"content"`
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type Request struct {
	System    string
	Messages  []Message
	Tools     []Tool
	MaxTokens int
}

type Usage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

func (u *Usage) Add(o Usage) {
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
}

func (u Usage) Total() int { return u.InputTokens + u.OutputTokens }

type Response struct {
	Content    []Block `json:"content"`
	StopReason string  `json:"stop_reason"` // "tool_use", "end_turn", "max_tokens", ...
	Usage      Usage   `json:"usage"`
}

// Model is anything that can answer one turn. Real API, fake, or a router
// that picks a cheaper model for easy tasks (exercise in README).
type Model interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// UserText builds a plain user message.
func UserText(s string) Message {
	return Message{Role: "user", Content: []Block{{Type: "text", Text: s}}}
}

// TextOf joins the text blocks of a response.
func TextOf(blocks []Block) string {
	out := ""
	for _, b := range blocks {
		if b.Type == "text" {
			out += b.Text
		}
	}
	return out
}
