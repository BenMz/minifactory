// factory runs ONE task through the line: sandbox -> agent -> gates -> retry.
//
//	go run ./cmd/factory -task wordcount -fake      # no API key, scripted model
//	go run ./cmd/factory -task wordcount            # real model (needs OPENROUTER_API_KEY)
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"minifactory/internal/factory"
	"minifactory/internal/llm"
)

func main() {
	taskName := flag.String("task", "wordcount", "task folder name under -tasks")
	tasksDir := flag.String("tasks", "tasks", "folder that holds the tasks")
	fake := flag.Bool("fake", false, "use the scripted fake model (no API key, no cost)")
	attempts := flag.Int("attempts", 3, "max attempts before giving up")
	budget := flag.Int("budget", factory.TokenBudget, "token budget for the whole run (0 = no limit)")
	review := flag.Bool("review", false, "add a reviewer agent after the gates pass")
	flag.Parse()

	task := factory.Task{Name: *taskName, Dir: filepath.Join(*tasksDir, *taskName)}
	var m llm.Model
	var err error
	if *fake {
		m, err = factory.FakeFor(task)
	} else {
		m, err = llm.NewOpenRouterFromEnv()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	opt := factory.DefaultOptions(os.Stdout)
	opt.MaxAttempts = *attempts
	opt.TokenBudget = *budget
	if *review {
		opt.ReviewerModel, _ = llm.NewOpenRouterFromEnv()
	}
	run, err := factory.RunTask(context.Background(), m, task, opt)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	fmt.Printf("\nResult: passed=%v after %d attempt(s). Inspect the code: %s\n", run.Passed, len(run.Attempts), run.WorkDir)
	if !run.Passed {
		os.Exit(2)
	}
}
