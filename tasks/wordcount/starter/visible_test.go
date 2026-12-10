package wordcount

import "testing"

func check(t *testing.T, in string, want map[string]int) {
	t.Helper()
	got := WordCount(in)
	if len(got) != len(want) {
		t.Fatalf("WordCount(%q) = %v, want %v", in, got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("WordCount(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestVisibleWordCount(t *testing.T) {
	check(t, "Go go GO", map[string]int{"go": 3})
	check(t, "", map[string]int{})
}
