package pipeline

import (
	"context"
	"fmt"
	"minifactory/internal/factory"
	"minifactory/internal/llm"
	"minifactory/internal/tracker"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Config struct {
	Repo    string
	Tracker tracker.Tracker
	Model   llm.Model
	Opt     factory.Options
}

func git(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

func Process(ctx context.Context, conf Config, iss tracker.Issue) (err error) {
	if err := conf.Tracker.Move(ctx, iss.Number, "factory", "factory:working"); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			bg := context.Background() // still report even if ctx was cancelled
			conf.Tracker.Move(bg, iss.Number, "factory:working", "factory:failed")
			conf.Tracker.Comment(bg, iss.Number, "Factory failed:\n```\n"+err.Error()+"\n```")
		}
	}()

	dir, err := checkout(ctx, conf.Repo, iss) //err is reused
	if err != nil {
		return err
	}
	run, err := factory.RunIn(ctx, conf.Model, fmt.Sprintf("issue-%d", iss.Number), dir, conf.Opt)
	if err != nil {
		return err
	}
	if !run.Passed {
		return fmt.Errorf("gates did not pass after %d attempt(s), %d tokens", len(run.Attempts), run.Usage.Total())
	}
	url, err := ship(ctx, conf, iss, dir, run)
	if err != nil {
		return err
	}
	if err := conf.Tracker.Move(ctx, iss.Number, "factory:working", "factory:pr-opened"); err != nil {
		return err
	}
	return conf.Tracker.Comment(ctx, iss.Number, "Opened "+url)

}

// checkout clones the repo into a temp dir and writes the issue as spec.md,
// which is excluded from git so it never ends up in the PR.
func checkout(ctx context.Context, repo string, iss tracker.Issue) (string, error) {
	dir, err := os.MkdirTemp("", fmt.Sprintf("issue-%d-", iss.Number))
	if err != nil {
		return "", err
	}
	if out, err := exec.CommandContext(ctx, "gh", "repo", "clone", repo, dir).CombinedOutput(); err != nil {
		return "", fmt.Errorf("gh repo clone: %v: %s", err, out)
	}
	spec := "# " + iss.Title + "\n\n" + iss.Body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "spec.md"), []byte(spec), 0o644); err != nil {
		return "", err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".git", "info", "exclude"), os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, err = f.WriteString("spec.md\n")
	return dir, err
}

// ship commits the work on a new branch, pushes it and opens a PR.
// It never touches main: a human merges after review.
func ship(ctx context.Context, c Config, iss tracker.Issue, dir string, run factory.Run) (string, error) {
	branch := fmt.Sprintf("factory/issue-%d", iss.Number)
	steps := [][]string{
		{"checkout", "-b", branch},
		{"add", "-A"},
		{"commit", "-m", fmt.Sprintf("factory: %s (#%d)", iss.Title, iss.Number)},
		{"push", "-u", "origin", branch},
	}
	for _, s := range steps {
		if err := git(ctx, dir, s...); err != nil {
			return "", err
		}
	}
	body := fmt.Sprintf("Closes #%d\n\nBuilt by minifactory: gates passed after %d attempt(s), %d tokens, %d tool calls.",
		iss.Number, len(run.Attempts), run.Usage.Total(), run.ToolCalls)
	return c.Tracker.OpenPR(ctx, branch, iss.Title, body)
}
