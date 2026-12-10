package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A fake OpenRouter server: checks what we send, replies with a tool call.
// Tests the adapter in both directions without a key or network.
func TestOpenRouterRoundTrip(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("bad request: %s %q", r.URL.Path, r.Header.Get("Authorization"))
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got)
		io.WriteString(w, `{"choices":[{"finish_reason":"tool_calls","message":{"role":"assistant","content":null,
		  "tool_calls":[{"id":"call_1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"spec.md\"}"}}]}}],
		  "usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
	}))
	defer srv.Close()

	o := &OpenRouter{APIKey: "k", Model: "m", BaseURL: srv.URL, HTTP: srv.Client()}
	req := Request{
		System: "sys",
		Messages: []Message{
			UserText("hi"),
			{Role: "assistant", Content: []Block{{Type: "tool_use", ID: "call_0", Name: "list_files", Input: json.RawMessage(`{}`)}}},
			{Role: "user", Content: []Block{{Type: "tool_result", ToolUseID: "call_0", Content: "spec.md"}}},
		},
		Tools: []Tool{{Name: "read_file", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}},
	}
	resp, err := o.Complete(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}

	// Outgoing: system first, tool result became role "tool".
	msgs := got["messages"].([]any)
	roles := []string{}
	for _, m := range msgs {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	if strings.Join(roles, ",") != "system,user,assistant,tool" {
		t.Fatalf("roles = %v", roles)
	}

	// Incoming: tool call became a tool_use block.
	if resp.StopReason != "tool_use" || len(resp.Content) != 1 || resp.Content[0].Name != "read_file" {
		t.Fatalf("resp = %+v", resp)
	}
	if string(resp.Content[0].Input) != `{"path":"spec.md"}` || resp.Usage.Total() != 15 {
		t.Fatalf("input %s usage %d", resp.Content[0].Input, resp.Usage.Total())
	}
}

func TestOpenRouterErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		io.WriteString(w, `{"error":{"code":401,"message":"No auth credentials found"}}`)
	}))
	defer srv.Close()
	o := &OpenRouter{APIKey: "bad", Model: "m", BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := o.Complete(context.Background(), Request{Messages: []Message{UserText("x")}})
	if err == nil || !strings.Contains(err.Error(), "No auth") {
		t.Fatalf("want auth error, got %v", err)
	}
}
