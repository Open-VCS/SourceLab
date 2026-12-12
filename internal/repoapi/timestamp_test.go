package repoapi

import "testing"

func TestNormalizeTimestamp(t *testing.T) {
	cases := map[string]string{
		"2026-12-07T17:08:00Z":                "2026-12-07T17:08:00Z",
		"2026-12-07 17:08:00.123456789+02:00": "2026-12-07T15:08:00Z",
		"2026-12-07 17:08:00":                 "2026-12-07T17:08:00Z",
		"2026-12-07":                          "2026-12-07",
		"not a timestamp":                     "not a timestamp",
	}
	for input, want := range cases {
		if got := normalizeTimestamp(input); got != want {
			t.Errorf("normalizeTimestamp(%q) = %q, want %q", input, got, want)
		}
	}
}
