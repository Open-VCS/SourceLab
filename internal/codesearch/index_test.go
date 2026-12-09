package codesearch

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestIndexQueriesLiteralPinnedPerPrincipalAndBudgets(t *testing.T) {
	m, err := New(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	pin := Key{Actor: "reader", Repository: "repo", Native: "native", Branch: "branch", Revision: "rev"}
	calls := make(chan struct{}, 1)
	status, err := m.Start(pin, func(_ context.Context, add func(string, []byte) error) (Coverage, error) {
		calls <- struct{}{}
		return Coverage{}, add("file.go", []byte("Line one\nstd::vector<int> \"literal\"\n"))
	})
	if err != nil || status.Stage != "building" {
		t.Fatalf("start: %+v %v", status, err)
	}
	for until := time.Now().Add(time.Second); m.Status(pin).Stage == "building" && time.Now().Before(until); {
		time.Sleep(5 * time.Millisecond)
	}
	data, truncated, err := m.Search(t.Context(), pin, `vector<int> "`)
	if err != nil || truncated || len(data) != 1 || data[0].Line != 2 {
		t.Fatalf("literal search: %+v %v %v", data, truncated, err)
	}
	if _, _, err := m.Search(t.Context(), pin, "STD::"); err != nil {
		t.Fatal(err)
	}
	other := pin
	other.Actor = "another"
	if got := m.Status(other); got.Stage != "missing" {
		t.Fatalf("actor index leaked: %+v", got)
	}
	other = pin
	other.Folder = "src/game"
	if got := m.Status(other); got.Stage != "missing" || got.Folder != other.Folder {
		t.Fatalf("folder index leaked: %+v", got)
	}
	other = pin
	other.Revision = "other"
	if got := m.Status(other); got.Stage != "missing" {
		t.Fatalf("revision index leaked: %+v", got)
	}
	if _, err := m.Start(pin, func(context.Context, func(string, []byte) error) (Coverage, error) {
		t.Error("duplicate build")
		return Coverage{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Search(t.Context(), pin, "xx"); err != ErrQuery {
		t.Fatalf("2-char search: %v", err)
	}
	if data, _, err := m.Search(t.Context(), pin, `nomatch OR "std::"`); err != nil || len(data) != 0 {
		t.Fatalf("FTS syntax escaped incorrectly: %+v %v", data, err)
	}
	if _, err := m.Start(other, func(_ context.Context, add func(string, []byte) error) (Coverage, error) {
		return Coverage{}, add("oversize", []byte(strings.Repeat("a", MaxFileBytes+1)))
	}); err != nil {
		t.Fatal(err)
	}
	for until := time.Now().Add(time.Second); m.Status(other).Stage == "building" && time.Now().Before(until); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := m.Status(other); got.Stage != "failed" {
		t.Fatalf("oversized index accepted: %+v", got)
	}
}
