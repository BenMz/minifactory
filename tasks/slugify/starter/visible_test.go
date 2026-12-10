package slugify

import "testing"

func TestVisibleSlugify(t *testing.T) {
	if got := Slugify("Hello World"); got != "hello-world" {
		t.Errorf("Slugify(%q) = %q, want %q", "Hello World", got, "hello-world")
	}
}
