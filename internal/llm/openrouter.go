package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// OpenRouter talks to OpenRouter's OpenAI-compatible Chat Completions API.
//
// The rest of the factory speaks one internal format (blocks: text, tool_use,
// tool_result). This file is an ADAPTER: it translates that format to the
// OpenAI wire format and back. Swap providers by writing another adapter;
// the agent loop, gates and evals never change.
type OpenRouter struct {
	APIKey  string
	Model   string // e.g. "anthropic/claude-sonnet-5", "openai/gpt-5-mini"
	BaseURL string // default https://openrouter.ai/api/v1
	HTTP    *http.Client
}

func NewOpenRouterFromEnv() (*OpenRouter, error) {
	key := os.Getenv("OPENROUTER_API_KEY")
	if key == "" {
		return nil, errors.New("OPENROUTER_API_KEY is not set (add -fake to run without it)")
	}
	model := os.Getenv("OPENROUTER_MODEL")
	if model == "" {
		model = "meta/muse-ember-1.1:free"
		// model = "nvidia/nemotron-3.5-lightning:free"
	}
	return &OpenRouter{
		APIKey:  key,
		Model:   model,
		BaseURL: "https://openrouter.ai/api/v1",
		HTTP:    &http.Client{Timeout: 5 * time.Minute},
	}, nil
}

// ---- wire format (OpenAI style) ----

type orMessage struct {
	Role       string       `json:"role"`    // system, user, assistant, tool
	Content    *string      `json:"content"` // null allowed when tool_calls is set
	ToolCalls  []orToolCall `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
}

type orToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"` // "function"
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // JSON encoded as a STRING
	} `json:"function"`
}

type orTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters,omitempty"`
	} `json:"function"`
}

type orResponse struct {
	Choices []struct {
		Message      orMessage `json:"message"`
		FinishReason string    `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func str(s string) *string { return &s }

// toWire converts our internal request into OpenAI-style messages and tools.
func toWire(req Request) ([]orMessage, []orTool) {
	var msgs []orMessage
	if req.System != "" {
		msgs = append(msgs, orMessage{Role: "system", Content: str(req.System)})
	}
	for _, m := range req.Messages {
		switch m.Role {
		case "assistant":
			out := orMessage{Role: "assistant"}
			text := TextOf(m.Content)
			if text != "" {
				out.Content = str(text)
			}
			for _, b := range m.Content {
				if b.Type != "tool_use" {
					continue
				}
				var tc orToolCall
				tc.ID, tc.Type = b.ID, "function"
				tc.Function.Name = b.Name
				tc.Function.Arguments = string(b.Input)
				if tc.Function.Arguments == "" {
					tc.Function.Arguments = "{}"
				}
				out.ToolCalls = append(out.ToolCalls, tc)
			}
			if out.Content == nil && len(out.ToolCalls) == 0 {
				out.Content = str("")
			}
			msgs = append(msgs, out)

		default: // "user": plain text, or tool results (each becomes its own "tool" message)
			text := ""
			for _, b := range m.Content {
				switch b.Type {
				case "tool_result":
					content := b.Content
					if b.IsError {
						content = "ERROR: " + content
					}
					msgs = append(msgs, orMessage{Role: "tool", ToolCallID: b.ToolUseID, Content: str(content)})
				case "text":
					text += b.Text
				}
			}
			if text != "" {
				msgs = append(msgs, orMessage{Role: "user", Content: str(text)})
			}
		}
	}

	var tools []orTool
	for _, t := range req.Tools {
		var ot orTool
		ot.Type = "function"
		ot.Function.Name = t.Name
		ot.Function.Description = t.Description
		ot.Function.Parameters = t.InputSchema
		tools = append(tools, ot)
	}
	return msgs, tools
}

// fromWire converts the first choice back into our internal Response.
func fromWire(r orResponse) (Response, error) {
	if r.Error != nil {
		return Response{}, fmt.Errorf("openrouter error %v: %s", r.Error.Code, r.Error.Message)
	}
	if len(r.Choices) == 0 {
		return Response{}, errors.New("openrouter: response has no choices")
	}
	c := r.Choices[0]
	out := Response{Usage: Usage{InputTokens: r.Usage.PromptTokens, OutputTokens: r.Usage.CompletionTokens}}

	if c.Message.Content != nil && *c.Message.Content != "" {
		out.Content = append(out.Content, Block{Type: "text", Text: *c.Message.Content})
	}
	for _, tc := range c.Message.ToolCalls {
		args := tc.Function.Arguments
		if args == "" {
			args = "{}"
		}
		if !json.Valid([]byte(args)) {
			// Some models emit broken JSON. Send it back as a tool error
			// instead of crashing; the agent loop handles errors as data.
			b, _ := json.Marshal(map[string]string{"_invalid_json": args})
			args = string(b)
		}
		out.Content = append(out.Content, Block{Type: "tool_use", ID: tc.ID, Name: tc.Function.Name, Input: json.RawMessage(args)})
	}

	switch {
	case len(c.Message.ToolCalls) > 0:
		out.StopReason = "tool_use"
	case c.FinishReason == "length":
		out.StopReason = "max_tokens"
	case c.FinishReason == "content_filter":
		out.StopReason = "refusal"
	case c.FinishReason == "error":
		return Response{}, fmt.Errorf("openrouter: generation failed (finish_reason=error)")
	default: // "stop", or anything new/unknown
		out.StopReason = "end_turn"
	}
	return out, nil
}

func (o *OpenRouter) Complete(ctx context.Context, req Request) (Response, error) {
	if req.MaxTokens == 0 {
		req.MaxTokens = 4096
	}
	msgs, tools := toWire(req)
	body := map[string]any{
		"model":                 o.Model,
		"messages":              msgs,
		"max_completion_tokens": req.MaxTokens,
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}

	// Retry loop for rate limits and provider hiccups: 3 tries, growing backoff.
	var lastErr error
	for try := range 3 {
		if try > 0 {
			select {
			case <-ctx.Done():
				return Response{}, ctx.Err()
			case <-time.After(time.Duration(try*try*2) * time.Second):
			}
		}
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/chat/completions", bytes.NewReader(buf))
		if err != nil {
			return Response{}, err
		}
		httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("X-Title", "minifactory") // optional: shows your app name in OpenRouter's dashboard

		resp, err := o.HTTP.Do(httpReq)
		if err != nil {
			lastErr = err
			continue
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("openrouter %s: %s", resp.Status, data)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return Response{}, fmt.Errorf("openrouter %s: %s", resp.Status, data)
		}
		var r orResponse
		if err := json.Unmarshal(data, &r); err != nil {
			return Response{}, fmt.Errorf("decode response: %w", err)
		}
		return fromWire(r)
	}
	return Response{}, lastErr
}
