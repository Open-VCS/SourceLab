package repoapi

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestPublicCodeCoalescingExpiryAndPushFence(t *testing.T) {
	c := newPublicCodeCache(t.Context())
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	key := publicCodeCacheKey{Scope: publicCodeScope{Native: "repo"}, Branch: "main", Kind: "tip"}
	var reads atomic.Int32
	block, started := make(chan struct{}), make(chan struct{})
	get := func(reply string) ([]byte, error) {
		return c.get(t.Context(), key, publicCodeFresh, func(context.Context) ([]byte, error) {
			if reads.Add(1) == 1 {
				close(started)
				<-block
			}
			return []byte(reply), nil
		})
	}
	done := make(chan error, 100)
	for range 100 {
		go func() {
			v, e := get("old")
			if e == nil && string(v) != "old" {
				e = fmt.Errorf("got %q", v)
			}
			done <- e
		}()
	}
	<-started
	close(block)
	for range 100 {
		if e := <-done; e != nil {
			t.Fatal(e)
		}
	}
	if reads.Load() != 1 {
		t.Fatalf("100 readers launched %d reads", reads.Load())
	}
	now = now.Add(publicCodeFresh)
	v, err := get("new")
	if err != nil || string(v) != "new" || reads.Load() != 2 {
		t.Fatalf("missed event did not expire: %s %v %d", v, err, reads.Load())
	}
	key.Revision = "oldpin"
	key.Kind = "readme"
	block, started = make(chan struct{}), make(chan struct{})
	go func() {
		_, e := c.get(t.Context(), key, time.Minute, func(context.Context) ([]byte, error) { close(started); <-block; return []byte("stale"), nil })
		done <- e
	}()
	<-started
	c.invalidate(branchUpdateKey{"repo", "main"})
	close(block)
	if !errors.Is(<-done, errPublicCodeChanged) {
		t.Fatal("racing old read escaped invalidation")
	}
	v, err = get("after")
	if err != nil || string(v) != "after" {
		t.Fatal("invalidated response reused", v, err)
	}
}
func TestPublicCodeCacheBoundedAndBranchScoped(t *testing.T) {
	c := newPublicCodeCache(t.Context())
	scope := publicCodeScope{Native: "repo"}
	for i := range publicCodeMaxItems + 1 {
		k := publicCodeCacheKey{Scope: scope, Branch: "other", Path: fmt.Sprint(i)}
		_, _ = c.get(t.Context(), k, time.Minute, func(context.Context) ([]byte, error) { return []byte("a"), nil })
	}
	if len(c.entries) != publicCodeMaxItems {
		t.Fatal("cache count", len(c.entries))
	}
	c.invalidate(branchUpdateKey{"repo", "main"})
	if len(c.entries) != publicCodeMaxItems {
		t.Fatal("unrelated branch evicted")
	}
	for i := range 12 {
		k := publicCodeCacheKey{Scope: scope, Branch: "main", Path: fmt.Sprint(i)}
		_, _ = c.get(t.Context(), k, time.Minute, func(context.Context) ([]byte, error) { return make([]byte, publicCodeMaxItemBytes), nil })
	}
	if c.bytes > publicCodeMaxBytes {
		t.Fatal("cache over budget", c.bytes)
	}
}
