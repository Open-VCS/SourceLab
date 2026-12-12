package authapi

import (
	"testing"
	"time"
)

func TestDBTimeParse(t *testing.T) {
	var d dbTime
	if err := d.parse("2026-12-07 17:08:00.123456789+02:00"); err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := time.Date(2026, 12, 7, 15, 8, 0, 123456789, time.UTC)
	if !d.Equal(want) || d.Location() != time.UTC {
		t.Fatalf("dbTime.parse = %v, want %v in UTC", d.Time, want)
	}
	d = dbTime{}
	if err := d.parse("not a timestamp"); err == nil {
		t.Fatal("expected parse error")
	}
	if !d.IsZero() {
		t.Fatal("dbTime must stay zero on parse failure")
	}
}
