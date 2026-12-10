package reverse

import "testing"

func TestVisibleReverse(t *testing.T) {
	cases := map[string]string{"abc": "cba", "": ""}
	for in, want := range cases {
		if got := Reverse(in); got != want {
			t.Errorf("Reverse(%q) = %q, want %q", in, got, want)
		}
	}
}
