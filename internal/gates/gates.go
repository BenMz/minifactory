// Package gates holds deterministic checks. A gate says PASS or FAIL;
// it never "kind of" passes. Gates run inside the factory loop and block bad work.
package gates

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

type Result struct {
	Name     string
	Passed   bool
	Output   string
	Duration time.Duration
}

type Gate interface {
	Name() string
	Check(ctx context.Context, dir string) Result
}

type FmtGate struct {
	Command
}

func (f FmtGate) Check(ctx context.Context, dir string) Result {
	r := f.Command.Check(ctx, dir)
	r.Passed = r.Passed && strings.TrimSpace(r.Output) == ""
	return r
}

// Command is a gate that passes when the command exits 0.
type Command struct {
	Label   string
	Args    []string
	Timeout time.Duration
}

func (c Command) Name() string { return c.Label }

func (c Command) Check(ctx context.Context, dir string) Result {
	if c.Timeout == 0 {
		c.Timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	start := time.Now()
	cmd := exec.CommandContext(ctx, c.Args[0], c.Args[1:]...)
	cmd.Dir = dir
	cmd.Env = sandboxEnv()
	out, err := cmd.CombinedOutput()
	return Result{
		Name:     c.Label,
		Passed:   err == nil,
		Output:   Tail(string(out), 3000),
		Duration: time.Since(start),
	}
}

// Default orders gates cheap -> expensive, so most failures are caught fast.
//
// EXERCISE (Phase 2): add a "fmt" gate. Careful: `gofmt -l .` exits 0 even when
// files are unformatted. It prints their names instead. Your gate must fail when
// the output is non-empty. Write a new type that implements Gate.
func Default() []Gate {
	return []Gate{
		Command{Label: "build", Args: []string{"go", "build", "./..."}, Timeout: time.Minute},
		FmtGate{Command{Label: "fmt", Args: []string{"gofmt", "-l", "."}, Timeout: 2 * time.Minute}},
		Command{Label: "vet", Args: []string{"go", "vet", "./..."}, Timeout: time.Minute},
		Command{Label: "test", Args: []string{"go", "test", "-count=1", "./..."}, Timeout: 2 * time.Minute},
		Command{Label: "race", Args: []string{"go", "test", "-race", "./..."}, Timeout: 2 * time.Minute},
	}
}

// RunAll stops at the first failure: no point running tests if it doesn't build.
func RunAll(ctx context.Context, dir string, gs []Gate) ([]Result, bool) {
	var results []Result
	for _, g := range gs {
		r := g.Check(ctx, dir)
		results = append(results, r)
		if !r.Passed {
			return results, false
		}
	}
	return results, true
}

// Tail keeps the last n bytes: the end of a log is where the error is.
func Tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "...(truncated)...\n" + s[len(s)-n:]
}

// sandboxEnv passes only what go needs. Secrets in the parent env
// (API keys, GH_TOKEN) never reach model-written code.
func sandboxEnv() []string {
	env := []string{"GOWORK=off", "CGO_ENABLED=1"}
	for _, k := range []string{"PATH", "HOME", "GOPATH", "GOCACHE", "GOMODCACHE", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}
