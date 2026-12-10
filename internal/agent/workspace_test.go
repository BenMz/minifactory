package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkspaceCannotEscapeRoot(t *testing.T) {
	root := t.TempDir()
	ws := Workspace{Root: root}
	in, _ := json.Marshal(map[string]string{"path": "../../escape.txt", "content": "x"})
	if _, err := ws.Execute(context.Background(), "write_file", in); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "escape.txt")); err != nil {
		t.Fatalf("file should land inside root: %v", err)
	}
}

func TestWorkspaceRefusesTestEdits(t *testing.T) {
	ws := Workspace{Root: t.TempDir()}
	in, _ := json.Marshal(map[string]string{"path": "x_test.go", "content": "package x"})
	_, err := ws.Execute(context.Background(), "write_file", in)
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Fatalf("want read-only refusal, got %v", err)
	}
}

func TestExcludedPathsRefused(t *testing.T) {
	ws := Workspace{Root: t.TempDir()}
	for _, p := range []string{".git/hooks/pre-commit", "a/../.git/config", "../.git/x"} {
		in, _ := json.Marshal(map[string]string{"path": p, "content": "x"})
		if _, err := ws.Execute(context.Background(), "write_file", in); err == nil {
			t.Errorf("write_file %q: want refused, got nil error", p)
		}
		if _, err := ws.Execute(context.Background(), "read_file", in); err == nil {
			t.Errorf("read_file %q: want refused, got nil error", p)
		}
	}
}
