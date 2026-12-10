package factory

import (
	"context"
	"minifactory/internal/llm"
	"strings"
	"testing"
)

// The harness itself gets tested, with the fake model: no API key needed.
func TestRetryLoopFixesWordcount(t *testing.T) {
	task := Task{Name: "wordcount", Dir: "../../tasks/wordcount"}
	m, err := FakeFor(task)
	if err != nil {
		t.Fatal(err)
	}
	run, err := RunTask(context.Background(), m, task, DefaultOptions(nil))
	if err != nil {
		t.Fatal(err)
	}
	if !run.Passed || len(run.Attempts) != 2 {
		t.Fatalf("want pass on attempt 2, got passed=%v attempts=%d", run.Passed, len(run.Attempts))
	}
	// The second attempt must have seen the gate failure in its prompt.
	last := m.Requests[len(m.Requests)-2].Messages
	fb := last[len(last)-1].Content[0].Text
	if !strings.Contains(fb, "FAILED") {
		t.Fatalf("feedback not sent to model: %q", fb)
	}
}

 func TestReviewerRejectThenApprove(t *testing.T) {
          task := Task{Name: "reverse", Dir: "../../tasks/reverse"}
          coder, err := FakeFor(task) // one correct attempt, then the script runs out
          if err != nil {
                  t.Fatal(err)
          }
          reviewer := &llm.Fake{Script: []llm.Response{
                  {Content: []llm.Block{{Type: "text", Text: "REJECT: empty input not handled"}}, StopReason: "end_turn"},
                  {Content: []llm.Block{{Type: "text", Text: "APPROVE"}}, StopReason: "end_turn"},
          }}

          opt := DefaultOptions(nil)
          opt.ReviewerModel = reviewer
          run, err := RunTask(context.Background(), coder, task, opt)
          if err != nil {
                  t.Fatal(err)
          }
          if !run.Passed || len(run.Attempts) != 2 {
                  t.Fatalf("want pass on attempt 2, got passed=%v attempts=%d", run.Passed, len(run.Attempts))
          }
          if len(reviewer.Requests) != 2 {
                  t.Fatalf("reviewer called %d times, want 2", len(reviewer.Requests))
          }
          // The coder's last request must carry the reviewer's reasons.
          last := coder.Requests[len(coder.Requests)-1].Messages
          fb := last[len(last)-1].Content[0].Text
          if !strings.Contains(fb, "empty input not handled") {
                  t.Fatalf("reject reasons not sent to coder: %q", fb)
          }
  }
