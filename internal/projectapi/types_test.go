package projectapi

import (
	"strings"
	"testing"
	"time"
)

func TestValidUUID(t *testing.T) {
	valid := []string{
		"00000000-0000-0000-0000-000000000000",
		"11111111-1111-4111-8111-111111111111",
		strings.ReplaceAll("11111111111141118111111111111111", "-", ""),
	}
	for _, s := range valid {
		if !validUUID(s) {
			t.Errorf("validUUID(%q) = false", s)
		}
	}
	invalid := []string{"", "bad", "11111111-1111-4111-8111", "zzzzzzzz-zzzz-zzzz-zzzz-zzzzzzzzzzzz"}
	for _, s := range invalid {
		if validUUID(s) {
			t.Errorf("validUUID(%q) = true", s)
		}
	}
}

func TestNewUUIDShape(t *testing.T) {
	id := newUUID()
	if !validUUID(id) {
		t.Fatalf("newUUID = %q", id)
	}
	if id[14] != '4' {
		t.Errorf("newUUID version = %c, want 4", id[14])
	}
	if !strings.Contains("89ab", string(id[19])) {
		t.Errorf("newUUID variant = %c", id[19])
	}
}

func TestParseTimeValue(t *testing.T) {
	want := time.Date(2026, 12, 5, 12, 30, 45, 123000000, time.UTC)
	cases := []any{
		want,
		"2026-12-05T12:30:45.123Z",
		[]byte("2026-12-05T12:30:45.123Z"),
		"2026-12-05 12:30:45.123+00:00",
	}
	for _, value := range cases {
		got := parseTimeValue(value)
		if !got.Equal(want) {
			t.Errorf("parseTimeValue(%v) = %v, want %v", value, got, want)
		}
	}
	if !parseTimeValue("not a time").IsZero() {
		t.Error("unparseable time should be zero")
	}
}
