package repoapi

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

func TestLocalMirrorRenewsCredentialsAcrossPinnedRead(t *testing.T) {
	clock := time.Unix(1_000, 0)
	issued := 0
	unavailable := false
	environment := localMirrorEnvironment(func() time.Time { return clock }, func(context.Context) (string, error) {
		issued++
		if unavailable {
			return "", errors.New("unsafe issuer detail")
		}
		return fmt.Sprintf("test-token-%d", issued), nil
	}, func(token string) []string { return []string{"LORE_ACCESS_TOKEN=" + token} })
	for _, step := range []struct {
		elapsed time.Duration
		want    int
	}{{0, 1}, {59 * time.Second, 1}, {time.Second, 2}, {10 * time.Minute, 3}} {
		clock = clock.Add(step.elapsed)
		got, err := environment(t.Context())
		want := []string{fmt.Sprintf("LORE_ACCESS_TOKEN=test-token-%d", step.want)}
		if err != nil || issued != step.want || !reflect.DeepEqual(got, want) {
			t.Fatalf("at %v issued %d want %d, err=%v", clock, issued, step.want, err)
		}
	}
	unavailable = true
	clock = clock.Add(time.Minute)
	if got, err := environment(t.Context()); got != nil || err == nil || err.Error() != "local mirror credential unavailable" {
		t.Fatal("failed renewal should not reuse the previous credential or report an internal error")
	}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := environment(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal("canceled read attempted to renew credentials")
	}
}
