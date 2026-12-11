package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

type Issue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
}

// Tracker is the factory's view of the issue tracker. GH talks to GitHub;
// tests use a fake.
type Tracker interface {
	ListReady(ctx context.Context) ([]Issue, error)
	Move(ctx context.Context, n int, from, to string) error // swap one label for another
	Comment(ctx context.Context, n int, body string) error
	OpenPR(ctx context.Context, branch, title, body string) (url string, err error)
}

type GH struct {
	Repo  string
	Token string
}

var _ Tracker = GH{} // compile error if GH is missing a method

func (g GH) gh(ctx context.Context, args ...string) ([]byte, error) {
	args = append(args, "-R", g.Repo)
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Env = append(os.Environ(), "GH_TOKEN="+g.Token)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
			return out, fmt.Errorf("gh %s: %v: %s", strings.Join(args, " "), err, stderr.String())
	}
	return out, nil
}

// ListReady returns open issues labeled "factory": waiting for the factory.
func (g GH) ListReady(ctx context.Context) ([]Issue, error) {
	out, err := g.gh(ctx, "issue", "list", "--label", "factory", "--state", "open", "--json", "number,title,body")
	if err != nil {
		return nil, err
	}
	var issues []Issue
	if err := json.Unmarshal(out, &issues); err != nil {
		return nil, fmt.Errorf("decode issue list: %w", err)
	}
	return issues, nil
}

// Move swaps one state label for another, e.g. factory -> factory:working.
func (g GH) Move(ctx context.Context, n int, from, to string) error {
	_, err := g.gh(ctx, "issue", "edit", strconv.Itoa(n), "--remove-label", from, "--add-label", to)
	return err
}

func (g GH) Comment(ctx context.Context, n int, body string) error {
	_, err := g.gh(ctx, "issue", "comment", strconv.Itoa(n), "--body", body)
	return err
}

// OpenPR opens a PR from an already-pushed branch into main and returns its URL.
func (g GH) OpenPR(ctx context.Context, branch, title, body string) (string, error) {
	out, err := g.gh(ctx, "pr", "create", "--head", branch, "--base", "main", "--title", title, "--body", body)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
