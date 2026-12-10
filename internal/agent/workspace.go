package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"minifactory/internal/gates"
	"minifactory/internal/llm"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Workspace is the sandbox the agent works in. Every tool call is confined
// to Root. This is part of the HARNESS: rules the code enforces, not rules
// the prompt merely asks for.
type Workspace struct {
	Root     string
	ReadOnly bool
}

// resolve maps an agent-supplied path into Root. "../../etc/passwd" becomes
// Root/etc/passwd, so the agent cannot escape the sandbox.
func (w Workspace) resolve(p string) string {
	return filepath.Join(w.Root, filepath.Clean("/"+p))
}

func (w Workspace) Tools() []llm.Tool {
	tools := []llm.Tool{
		{
			Name:        "list_files",
			Description: "List every file in the workspace, one path per line.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{}}`),
		},
		{
			Name:        "read_file",
			Description: "Read a UTF-8 file from the workspace.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
		},
	}
	if !w.ReadOnly {
		tools = append(tools, []llm.Tool{
			{
				Name:        "write_file",
				Description: "Create or overwrite a file in the workspace. Test files (*_test.go) are read-only.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"}},"required":["path","content"]}`),
			},
			{
				Name:        "run_tests",
				Description: "Run the Go tests in the workspace and return PASS or FAIL plus the output (last 3000 bytes). Use it after write_file to check your work before you finish. Optional run: a regex that limits which tests run, same as go test -run.",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"run":{"type":"string","description":"Optional regex for go test -run, e.g. ^TestVisible"}}}`),
			},
		}...)
	}
	return tools

}

// Execute runs one tool call and returns the text the model will see.
func (w Workspace) Execute(ctx context.Context, name string, raw json.RawMessage) (string, error) {
	var in struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Run     string `json:"run"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return "", fmt.Errorf("bad input for %s: %v", name, err)
		}
	}

	switch name {
	case "list_files":
		var files []string
		err := filepath.WalkDir(w.Root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(w.Root, p)
			files = append(files, rel)
			return nil
		})
		return strings.Join(files, "\n"), err

	case "read_file":
		b, err := os.ReadFile(w.resolve(in.Path))
		return string(b), err

	case "write_file":
		if w.ReadOnly {
			return "", fmt.Errorf("refused:  workspace privilege is read-only")
		}
		// Guardrail: the agent may not edit the tests that judge it.
		if strings.HasSuffix(in.Path, "_test.go") {
			return "", fmt.Errorf("refused: %s is a test file and is read-only", in.Path)
		}
		full := w.resolve(in.Path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(full, []byte(in.Content), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("wrote %d bytes to %s", len(in.Content), in.Path), nil
	case "run_tests":
		if w.ReadOnly {
			return "", fmt.Errorf("refused: workspace privilege is read-only")
		}
		args := []string{"go", "test", "-count=1"}
		if in.Run != "" {
			args = append(args, "-run", in.Run)
		}
		args = append(args, "./...")
		r := gates.Command{Label: "run_tests", Args: args, Timeout: 2 * time.Minute}.Check(ctx, w.Root)
		status := "PASS"
		if !r.Passed {
			status = "FAIL"
		}
		// check if context was cancelled
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return "run_tests: " + status + "\n" + r.Output, nil
	}
	return "", fmt.Errorf("unknown tool %q", name)
}
