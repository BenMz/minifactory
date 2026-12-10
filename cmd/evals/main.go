// evals runs EVERY task, scores each with sealed tests, prints a table and
// appends the report to results.jsonl so you can compare runs.
//
//	go run ./cmd/evals -fake -label demo
//	go run ./cmd/evals -label baseline -workers 3
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"minifactory/internal/evals"
	"minifactory/internal/factory"
	"minifactory/internal/llm"
)

func main() {
	tasksDir := flag.String("tasks", "tasks", "folder that holds the tasks")
	fake := flag.Bool("fake", false, "use the scripted fake model")
	label := flag.String("label", "baseline", "name for this run, e.g. prompt-v2")
	workers := flag.Int("workers", 3, "how many tasks run in parallel")
	out := flag.String("out", "results.jsonl", "append the report here")
	verbose := flag.Bool("v", false, "print the factory log for every task")
	review := flag.Bool("review", false, "add a reviewer agent after the gates pass")
	flag.Parse()

	tasks, err := factory.LoadTasks(*tasksDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	newModel := func(t factory.Task) (llm.Model, error) {
		if *fake {
			return factory.FakeFor(t)
		}
		return llm.NewOpenRouterFromEnv()
	}

	opt := factory.DefaultOptions(nil)
	if *verbose {
		opt.Log = os.Stdout
	}
  if *review {
      opt.ReviewerModel, err = llm.NewOpenRouterFromEnv()
      if err != nil {
          fmt.Fprintln(os.Stderr, err)
          os.Exit(1)
      }
  }

	scores := evals.Run(context.Background(), tasks, newModel, opt, *workers)
	evals.Print(os.Stdout, *label, scores)

	if err := evals.Append(*out, evals.Report{Label: *label, When: time.Now(), Scores: scores}); err != nil {
		fmt.Fprintln(os.Stderr, "could not save report:", err)
	} else {
		fmt.Printf("\nsaved to %s\n", *out)
	}
}
