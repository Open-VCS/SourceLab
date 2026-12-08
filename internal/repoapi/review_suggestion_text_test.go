package repoapi

import "testing"

func TestReviewSuggestionText(t *testing.T) {
	for _, c := range []struct {
		old, replacement, want string
		start, end             int
	}{
		{"prefix\r\nold\r\nsuffix\r\n", "one\ntwo", "prefix\r\none\r\ntwo\r\nsuffix\r\n", 2, 2},
		{"one\nlast", "next", "one\nnext", 2, 2},
		{"one\nlast\n", "", "one\n", 2, 2},
		{"one\ntwo\nlast\n", "", "last\n", 1, 2},
	} {
		got, err := replaceSuggestion([]byte(c.old), c.start, c.end, c.replacement)
		if err != nil || string(got) != c.want {
			t.Fatalf("got %q (%v), want %q", got, err, c.want)
		}
	}
	for _, bad := range []string{"one\r\ntwo\n", "one\x00two\n", "\xff", "replacement\n"} {
		if _, err := replaceSuggestion([]byte(bad), 1, 1, "replacement"); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}
