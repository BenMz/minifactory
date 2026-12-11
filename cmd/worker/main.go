package main

// worker is LOOP 3: it polls GitHub for issues labeled "factory" and sends
// each one through the pipeline: claim -> build -> ship -> report.
//
//      go run ./cmd/worker -repo <repo> -once

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"minifactory/internal/factory"
	"minifactory/internal/ghapp"
	"minifactory/internal/llm"
	"minifactory/internal/pipeline"
	"minifactory/internal/tracker"
)

func main() {
	repo := flag.String("repo", "", "GitHub repo to watch, owner/name (required)")
	once := flag.Bool("once", false, "process the ready issues once, then exit")
	every := flag.Duration("every", 2*time.Minute, "how often to poll")
	flag.Parse()
	if *repo == "" {
		fmt.Fprintln(os.Stderr, "-repo is required")
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	m, err := llm.NewOpenRouterFromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	conf := pipeline.Config{
		Repo:     *repo,
		Model:    m,
		Opt:      factory.DefaultOptions(os.Stdout),
		BotName:  os.Getenv("FACTORY_BOT_NAME"),
		BotEmail: os.Getenv("FACTORY_BOT_EMAIL"),
	}

	for {
		tok, err := ghapp.Token(
			os.Getenv("FACTORY_APP_ID"),
			os.Getenv("FACTORY_INSTALLATION_ID"),
			os.Getenv("FACTORY_APP_KEY"))
		if err != nil {
			fmt.Fprintln(os.Stderr, "app token:", err)
			os.Exit(1)
		}
		conf.Token = tok
		conf.Tracker = tracker.GH{Repo: *repo, Token: tok}
		issues, err := conf.Tracker.ListReady(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "list issues:", err)
		}
		for _, iss := range issues {
			fmt.Printf("== issue #%d: %s\n", iss.Number, iss.Title)
			if err := pipeline.Process(ctx, conf, iss); err != nil {
				fmt.Printf("== issue #%d failed: %v\n", iss.Number, err)
			} else {
				fmt.Printf("== issue #%d: PR opened\n", iss.Number)
			}
		}
		if *once {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(*every):
		}
	}
}
