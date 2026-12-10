// Package agent is LOOP 1, the agent loop: model -> tool -> observe -> repeat.
package agent

import (
	"context"

	"minifactory/internal/llm"
)

type Config struct {
	System    string
	MaxTurns  int // stop rule: never loop forever
	MaxTokens int
}

type Result struct {
	FinalText string
	Turns     int
	ToolCalls int
	Usage     llm.Usage
	Stopped   string // "end_turn", "max_turns", ...
}

// Run keeps calling the model until it stops asking for tools or hits MaxTurns.
// It returns the full message history so an outer loop can continue the
// same conversation (for example, to feed back gate failures).
func Run(ctx context.Context, m llm.Model, ws Workspace, cfg Config, history []llm.Message) (Result, []llm.Message, error) {
	if cfg.MaxTurns == 0 {
		cfg.MaxTurns = 20
	}
	msgs := history
	var res Result

	for res.Turns < cfg.MaxTurns {
		res.Turns++
		resp, err := m.Complete(ctx, llm.Request{
			System:    cfg.System,
			Messages:  msgs,
			Tools:     ws.Tools(),
			MaxTokens: cfg.MaxTokens,
		})
		if err != nil {
			return res, msgs, err
		}
		res.Usage.Add(resp.Usage)
		msgs = append(msgs, llm.Message{Role: "assistant", Content: resp.Content})

		// 1. Model is done talking -> loop ends.
		if resp.StopReason != "tool_use" {
			res.FinalText = llm.TextOf(resp.Content)
			res.Stopped = resp.StopReason
			return res, msgs, nil
		}

		// 2. Model asked for tools -> run each, send results back.
		var results []llm.Block
		for _, b := range resp.Content {
			if b.Type != "tool_use" {
				continue
			}
			res.ToolCalls++
			out, err := ws.Execute(ctx, b.Name, b.Input)
			// check if context was cancelled after tool use
			if err := ctx.Err(); err != nil {
				return res, msgs, err
			}
			blk := llm.Block{Type: "tool_result", ToolUseID: b.ID, Content: out}
			if err != nil {
				// Errors go back to the model as data. It can read them and recover.
				blk.Content, blk.IsError = err.Error(), true
			}
			if blk.Content == "" {
				blk.Content = "(empty)"
			}
			results = append(results, blk)
		}
		msgs = append(msgs, llm.Message{Role: "user", Content: results})
	}
	res.Stopped = "max_turns"
	return res, msgs, nil
}
