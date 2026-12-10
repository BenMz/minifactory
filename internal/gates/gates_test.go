package gates

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestFmtGate(t *testing.T) {
	cases := []struct {
		name     string
		src      string
		wantPass bool
	}{
		{
			"unformatted",
			"package p\n\nfunc  Add(a,b int) int {\nreturn a+b\n}\n",
			false,
		},
		{
			"formatted",
			"package p\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n",
			true,
		},
		{
			"syntax error",
			"package p\n\nfunc Add(a, b int) int {\n\treturn a +\n}\n",
			false,
		},
	}
	var gate Gate
	for _, g := range Default() {
		if g.Name() == "fmt" {
			gate = g
		}
	}
	if gate == nil {
		t.Fatal("no fmt gate in Default()")
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "x.go"), []byte(tc.src), 0o644); err != nil {
				t.Fatal(err)
			}

			r := gate.Check(context.Background(), dir)
			if r.Passed != tc.wantPass {
				t.Fatalf("passed=%v, want %v\n%s", r.Passed, tc.wantPass, r.Output)
			}
		})
	}
}
