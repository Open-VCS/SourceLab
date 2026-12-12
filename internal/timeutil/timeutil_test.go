package timeutil

import (
	"testing"
	"time"
)

func TestFormatTimestamp(t *testing.T) {
	loc := time.FixedZone("UTC+2", 2*60*60)
	got := FormatTimestamp(time.Date(2026, 12, 7, 17, 8, 0, 0, loc))
	if got != "2026-12-07T15:08:00Z" {
		t.Fatalf("FormatTimestamp = %q", got)
	}
}

func TestParseFirstPreservesLayoutOrder(t *testing.T) {
	// The date-only layout must not win over a layout that consumes the full
	// value, so order matters: RFC 3339 first, date-only last.
	layouts := []string{time.RFC3339Nano, "2006-01-02"}
	got, ok := ParseFirst("2026-12-07T17:08:00Z", layouts)
	if !ok {
		t.Fatal("expected a parse")
	}
	if want := time.Date(2026, 12, 7, 17, 8, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("ParseFirst = %v, want %v", got, want)
	}

	// A date-only input falls through to the later layout.
	got, ok = ParseFirst("2026-12-07", layouts)
	if !ok || !got.Equal(time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date-only ParseFirst = %v, %v", got, ok)
	}
}

func TestParseFirstRejectsUnknown(t *testing.T) {
	if _, ok := ParseFirst("not a timestamp", []string{time.RFC3339Nano}); ok {
		t.Fatal("expected parse failure")
	}
	if _, ok := ParseFirst("2026-12-07", nil); ok {
		t.Fatal("expected parse failure with no layouts")
	}
}

func TestParseFirstDoesNotTrim(t *testing.T) {
	if _, ok := ParseFirst(" 2026-12-07T17:08:00Z", []string{time.RFC3339Nano}); ok {
		t.Fatal("ParseFirst must leave trimming to the caller")
	}
}
