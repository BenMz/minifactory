// Package evals is LOOP 4, the improvement loop. Gates block one change;
// evals MEASURE the whole factory over a fixed task suite, using sealed tests
// the agent never saw. Change one thing, re-run, compare the numbers.
package evals

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"minifactory/internal/factory"
	"minifactory/internal/gates"
	"minifactory/internal/llm"
)

type Score struct {
	Task       string  `json:"task"`
	GatePass   bool    `json:"gate_pass"`   // passed the visible gates
	HiddenPass bool    `json:"hidden_pass"` // passed the sealed tests: the real score
	FirstTry   bool    `json:"first_try"`   // hidden pass AND gates passed on attempt 1
	Attempts   int     `json:"attempts"`
	ToolCalls  int     `json:"tool_calls"`
	Tokens     int     `json:"tokens"`
	Seconds    float64 `json:"seconds"`
	Error      string  `json:"error,omitempty"`
}

type Report struct {
	Label  string    `json:"label"`
	When   time.Time `json:"when"`
	Scores []Score   `json:"scores"`
}

// ModelFor lets each task get its own model (the fake needs a fresh script each).
type ModelFor func(factory.Task) (llm.Model, error)

// Run is ORCHESTRATION in its simplest form: fan out tasks to a pool of
// workers (goroutines), fan the scores back in.
func Run(ctx context.Context, tasks []factory.Task, newModel ModelFor, opt factory.Options, workers int) []Score {
	if workers < 1 {
		workers = 1
	}
	scores := make([]Score, len(tasks))
	jobs := make(chan int)
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				scores[i] = scoreOne(ctx, tasks[i], newModel, opt)
			}
		}()
	}
	for i := range tasks {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return scores
}

func scoreOne(ctx context.Context, task factory.Task, newModel ModelFor, opt factory.Options) Score {
	s := Score{Task: task.Name}
	m, err := newModel(task)
	if err != nil {
		s.Error = err.Error()
		return s
	}

	run, err := factory.RunTask(ctx, m, task, opt)
	s.Attempts, s.ToolCalls, s.Tokens, s.Seconds = len(run.Attempts), run.ToolCalls, run.Usage.Total(), run.Duration.Seconds()
	s.GatePass = run.Passed
	if err != nil {
		s.Error = err.Error()
		return s
	}
	if run.WorkDir != "" {
		defer os.RemoveAll(run.WorkDir)
	}

	// Unseal the hidden tests only now, after the agent is finished.
	sealed := filepath.Join(task.Dir, "sealed", "hidden_test.go.txt")
	if err := factory.CopyFile(sealed, filepath.Join(run.WorkDir, "hidden_test.go")); err != nil {
		s.Error = err.Error()
		return s
	}
	hidden := gates.Command{Label: "hidden", Args: []string{"go", "test", "-count=1", "-run", "^TestHidden", "./..."}}
	r := hidden.Check(ctx, run.WorkDir)
	s.HiddenPass = r.Passed
	s.FirstTry = r.Passed && len(run.Attempts) == 1 && run.Passed
	if !r.Passed {
		s.Error = "hidden tests failed: " + firstLine(r.Output)
	}
	return s
}

// Print writes a table plus the three numbers to watch.
func Print(w io.Writer, label string, scores []Score) {
	fmt.Fprintf(w, "\nEVAL %q\n", label)
	fmt.Fprintf(w, "%-10s %-5s %-6s %-8s %-6s %-7s %s\n", "task", "gates", "hidden", "attempts", "tools", "tokens", "note")
	var gate, hid, first, tok, att int
	for _, s := range scores {
		fmt.Fprintf(w, "%-10s %-5s %-6s %-8d %-6d %-7d %s\n", s.Task, yn(s.GatePass), yn(s.HiddenPass), s.Attempts, s.ToolCalls, s.Tokens, s.Error)
		if s.GatePass {
			gate++
		}
		if s.HiddenPass {
			hid++
		}
		if s.FirstTry {
			first++
		}
		tok += s.Tokens
		att += s.Attempts
	}
	n := len(scores)
	if n == 0 {
		return
	}
	fmt.Fprintf(w, "\ngate pass   %d/%d  (what the factory believes)\n", gate, n)
	fmt.Fprintf(w, "hidden pass %d/%d  (what is actually true)\n", hid, n)
	fmt.Fprintf(w, "first try   %d/%d  avg attempts %.1f  total tokens %d\n", first, n, float64(att)/float64(n), tok)
}

// Append adds one report as a JSON line, so runs can be compared over time.
func Append(path string, rep Report) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(rep)
}

func yn(b bool) string {
	if b {
		return "yes"
	}
	return "NO"
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "want") || strings.Contains(line, "got") {
			return line
		}
	}
	return "see output"
}
