// Package factory is LOOP 2, the verification loop:
// agent works -> gates check -> failures go back to the agent -> retry.
package factory

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"minifactory/internal/agent"
	"minifactory/internal/gates"
	"minifactory/internal/llm"
)

const TokenBudget = 20000
const CoderSystem = `You are a careful Go engineer working inside a sandboxed Go module.
1. Call list_files, then read spec.md and the visible tests.
2. Implement exactly the API the spec describes with write_file.
3. Never edit *_test.go files.
Before ending, call run_tests tool and only finish when it passes. reply with one line saying what you wrote, and make no more tool calls.
`

const ReviewerSystem = `You are a strict code reviewer. You cannot edit files or run code.
  1. Call list_files, then read spec.md and every non-test .go file.
  2. Check the code against every rule in spec.md. Only spec violations count; ignore style.
  3. Your final message must be exactly one line, with no tool calls:
     APPROVE
     or
     REJECT: <which rule is broken, and an input that shows it>
`

// const CoderSystem = `You are a careful Go engineer working inside a sandboxed Go module.
//  1. Call list_files, then read spec.md and the visible tests.
//  2. Before writing code, list the edge cases the spec implies but the tests do not show:
//     empty input, extra whitespace, unicode, punctuation, repeated separators.
//  3. Implement exactly the API the spec describes with write_file. Handle every edge case you listed.
//  4. Call run_tests. If anything fails, fix it and run again.
//  5. Never edit *_test.go files.
//
// // Before ending, call run_tests tool and only finish when it passes. reply with one line saying what you wrote, and make no more tool calls.`
// Task is a folder: starter/ (copied into the sandbox), sealed/ (hidden eval
// tests the agent never sees) and fake/ (scripted attempts for -fake mode).
type Task struct {
	Name string
	Dir  string
}

type Options struct {
	MaxAttempts   int // stop rule for the outer loop
	TokenBudget   int
	Gates         []gates.Gate
	Agent         agent.Config
	Log           io.Writer
	ReviewerModel llm.Model // nil = no review
}

type Attempt struct {
	N      int
	Gates  []gates.Result
	Passed bool
}

type Run struct {
	Task      string
	WorkDir   string
	Attempts  []Attempt
	Passed    bool
	Usage     llm.Usage
	ToolCalls int
	Duration  time.Duration
}

func DefaultOptions(log io.Writer) Options {
	return Options{
		MaxAttempts: 3,
		Gates:       gates.Default(),
		Agent:       agent.Config{System: CoderSystem, MaxTurns: 15, MaxTokens: 4096},
		Log:         log,
		TokenBudget: TokenBudget,
	}
}

// RunTask is the whole station: sandbox -> agent -> gates -> feedback -> retry.
//
// EXERCISE (Phase 4): after gates pass, hand the diff to a REVIEWER agent with a
// different system prompt and no write_file tool. If it rejects, feed its
// reasons back like a failed gate.
//
// EXERCISE (Phase 5): add a token budget to Options and stop when Usage.Total()
// goes over it. Budgets are stop rules too.
func RunTask(ctx context.Context, m llm.Model, task Task, opt Options) (Run, error) {
	start := time.Now()
	logf := func(format string, a ...any) {
		if opt.Log != nil {
			fmt.Fprintf(opt.Log, "[%s] "+format+"\n", append([]any{task.Name}, a...)...)
		}
	}

	work, err := os.MkdirTemp("", "factory-"+task.Name+"-")
	if err != nil {
		return Run{}, err
	}
	if err := copyDir(filepath.Join(task.Dir, "starter"), work); err != nil {
		return Run{}, err
	}
	run := Run{Task: task.Name, WorkDir: work}
	logf("sandbox %s", work)

	spec, _ := os.ReadFile(filepath.Join(work, "spec.md"))
	history := []llm.Message{llm.UserText("Implement the task in spec.md.\n\n" + string(spec))}

	for n := 1; n <= opt.MaxAttempts; n++ {
		res, h, err := agent.Run(ctx, m, agent.Workspace{Root: work}, opt.Agent, history)
		history = h
		run.Usage.Add(res.Usage)
		run.ToolCalls += res.ToolCalls
		if err != nil {
			return run, fmt.Errorf("attempt %d: %w", n, err)
		}
		logf("attempt %d: agent stopped (%s) after %d turns, %d tool calls", n, res.Stopped, res.Turns, res.ToolCalls)

		results, ok := gates.RunAll(ctx, work, opt.Gates)
		run.Attempts = append(run.Attempts, Attempt{N: n, Gates: results, Passed: ok})
		for _, r := range results {
			mark := "PASS"
			if !r.Passed {
				mark = "FAIL"
			}
			logf("  gate %-5s %s (%s)", r.Name, mark, r.Duration.Round(time.Millisecond))
		}
/*  
	What the switch does:
	- Gates fail: the gate feedback goes back to the coder, as before.
	- Gates pass, no reviewer: the run passes, as before.
	- Gates pass, reviewer approves: the run passes.
	- Gates pass, reviewer rejects: the reasons go back to the coder and it gets another attempt.
	- Any failure: the budget check still runs before the feedback is sent.		
  */
		var feedback string
		switch {
		case !ok:
			feedback = Feedback(results)
		case opt.ReviewerModel == nil:
			run.Passed = true
		default:
			approved, reasons, u, err := Review(ctx, opt.ReviewerModel, work)
			run.Usage.Add(u)
			if err != nil {
				return run, fmt.Errorf("attempt %d: %w", n, err)
			}
			if approved {
				logf("  review APPROVE")
				run.Passed = true
			} else {
				logf("  review REJECT: %s", reasons)
				feedback = "The gates passed, but a code reviewer rejected your code. Fix this and keep every gate passing:\n" + reasons
			}
		}
		if run.Passed {
			break
		}
		if opt.TokenBudget > 0 && run.Usage.Total() > opt.TokenBudget {
			logf("  token budget exceeded: %d > %d", run.Usage.Total(), opt.TokenBudget)
			break
		}
		history = append(history, llm.UserText(feedback))

	}

	run.Duration = time.Since(start)
	logf("done: passed=%v attempts=%d tokens=%d", run.Passed, len(run.Attempts), run.Usage.Total())

	return run, nil
}

// Feedback turns failed gates into the next prompt. Precise, short, with the
// actual error text: this message is most of your "loop engineering".
func Feedback(results []gates.Result) string {
	var b strings.Builder
	b.WriteString("The quality gates failed. Fix the code so every gate passes. Do not edit tests.\n")
	for _, r := range results {
		if r.Passed {
			continue
		}
		fmt.Fprintf(&b, "\n### gate %q FAILED\n```\n%s\n```\n", r.Name, strings.TrimSpace(r.Output))
	}
	return b.String()
}

// Review runs a second, read-only agent that checks the code against spec.md.
// It returns approved=true on APPROVE, false plus the reasons on REJECT, and an
// error if the reviewer gave no clear verdict.
func Review(ctx context.Context, m llm.Model, work string) (approved bool, reasons string, usage llm.Usage, err error) {
	history := []llm.Message{llm.UserText("Review the code in this workspace against spec.md.")}
	cfg := agent.Config{System: ReviewerSystem, MaxTurns: 10, MaxTokens: 2048}

	res, _, err := agent.Run(ctx, m, agent.Workspace{Root: work, ReadOnly: true}, cfg, history)
	if err != nil {
		return false, "", res.Usage, fmt.Errorf("reviewer: %w", err)
	}

	verdict := lastLine(res.FinalText)
	switch {
	case strings.HasPrefix(verdict, "APPROVE"):
		return true, "", res.Usage, nil
	case strings.HasPrefix(verdict, "REJECT"):
		return false, strings.TrimSpace(strings.TrimPrefix(verdict, "REJECT:")), res.Usage, nil
	}
	return false, "", res.Usage, fmt.Errorf("reviewer gave no verdict (stopped: %s): %q", res.Stopped, verdict)
}

// lastLine returns the last non-empty line, so a reviewer that adds
// analysis before its verdict is still parsed correctly.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// LoadTasks returns every task folder under dir, sorted by name.
func LoadTasks(dir string) ([]Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Task
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, Task{Name: e.Name(), Dir: filepath.Join(dir, e.Name())})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// FakeFor builds a scripted model from task/fake/attempt*.go.txt.
// Each file is one attempt: the fake "writes" it, then stops.
func FakeFor(task Task) (*llm.Fake, error) {
	files, err := filepath.Glob(filepath.Join(task.Dir, "fake", "attempt*.go.txt"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	f := &llm.Fake{}
	for i, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		f.Script = append(f.Script, llm.WriteThenStop(fmt.Sprint(i+1), task.Name+".go", string(b))...)
	}
	return f, nil
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}

// CopyFile is used by evals to drop sealed tests into a finished sandbox.
func CopyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}
