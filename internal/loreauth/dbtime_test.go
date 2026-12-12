package loreauth

import (
	"testing"
	"time"
)

func TestParseTimeString(t *testing.T) {
	cases := map[string]time.Time{
		"2026-12-07T17:08:00+02:00":           time.Date(2026, 12, 7, 15, 8, 0, 0, time.UTC),
		"2026-12-07 17:08:00.123456789+00:00": time.Date(2026, 12, 7, 17, 8, 0, 123456789, time.UTC),
		"2026-12-07 17:08:00":                 time.Date(2026, 12, 7, 17, 8, 0, 0, time.UTC),
	}
	for input, want := range cases {
		got, err := parseTimeString(input)
		if err != nil {
			t.Fatalf("parseTimeString(%q): %v", input, err)
		}
		if !got.Equal(want) || got.Location() != time.UTC {
			t.Errorf("parseTimeString(%q) = %v, want %v in UTC", input, got, want)
		}
	}
	if _, err := parseTimeString("not a timestamp"); err == nil {
		t.Error("expected error for unparseable timestamp")
	}
}
