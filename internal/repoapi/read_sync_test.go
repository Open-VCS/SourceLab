package repoapi

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func waitForBrowseSyncWaiters(t *testing.T, group *browseSyncs, key browseSyncKey, want int) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	check := time.NewTicker(time.Millisecond)
	defer check.Stop()
	for {
		group.mu.Lock()
		got := 0
		if flight := group.active[key]; flight != nil {
			got = flight.waiters
		}
		group.mu.Unlock()
		if got == want {
			return
		}
		select {
		case <-check.C:
		case <-deadline:
			t.Fatalf("waiting for %d browse callers, last count %d", want, got)
		}
	}
}

func waitForBrowseSignal(t *testing.T, done <-chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for browse refresh")
	}
}

func startBrowseWait(ctx context.Context, group *browseSyncs, key browseSyncKey, refresh func(context.Context)) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		group.wait(ctx, key, refresh)
	}()
	return done
}

func TestBrowseSyncCoalescesOnlyConcurrentReads(t *testing.T) {
	var group browseSyncs
	key := browseSyncKey{workspace: "/first", callerID: "alice"}
	var calls atomic.Int32
	finish := make(chan struct{})
	refresh := func(ctx context.Context) {
		calls.Add(1)
		select {
		case <-finish:
		case <-ctx.Done():
		}
	}
	a := startBrowseWait(t.Context(), &group, key, refresh)
	b := startBrowseWait(t.Context(), &group, key, refresh)
	c := startBrowseWait(t.Context(), &group, key, refresh)
	waitForBrowseSyncWaiters(t, &group, key, 3)
	close(finish)
	for _, done := range []<-chan struct{}{a, b, c} {
		waitForBrowseSignal(t, done)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("parallel reads invoked %d native refreshes, want 1", got)
	}
	group.wait(t.Context(), key, refresh)
	if got := calls.Load(); got != 2 {
		t.Fatalf("subsequent read invoked %d total refreshes, want 2", got)
	}
}

func TestBrowseSyncSeparatesWorkspaceAndCallerIdentity(t *testing.T) {
	var group browseSyncs
	initial := browseSyncKey{workspace: "/first", callerID: "alice"}
	finish := make(chan struct{})
	initialDone := startBrowseWait(t.Context(), &group, initial, func(ctx context.Context) {
		select {
		case <-finish:
		case <-ctx.Done():
		}
	})
	waitForBrowseSyncWaiters(t, &group, initial, 1)
	for _, key := range []browseSyncKey{
		{workspace: initial.workspace, callerID: "bob"},
		{workspace: initial.workspace, callerID: ""},
		{workspace: "/second", callerID: initial.callerID},
	} {
		started := make(chan struct{})
		waitForBrowseSignal(t, startBrowseWait(t.Context(), &group, key, func(context.Context) {
			close(started)
		}))
		waitForBrowseSignal(t, started)
	}
	close(finish)
	waitForBrowseSignal(t, initialDone)
}

func TestBrowseSyncCancelsNativeWorkOnlyAfterLastWaiterLeaves(t *testing.T) {
	var group browseSyncs
	key := browseSyncKey{workspace: "/first", callerID: "alice"}
	aCtx, cancelA := context.WithCancel(t.Context())
	defer cancelA()
	bCtx, cancelB := context.WithCancel(t.Context())
	defer cancelB()

	started := make(chan struct{})
	stopped := make(chan struct{})
	refresh := func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(stopped)
	}
	a := startBrowseWait(aCtx, &group, key, refresh)
	waitForBrowseSignal(t, started)
	b := startBrowseWait(bCtx, &group, key, func(context.Context) {
		t.Error("active peer started a separate refresh")
	})
	waitForBrowseSyncWaiters(t, &group, key, 2)
	cancelA()
	waitForBrowseSignal(t, a)
	waitForBrowseSyncWaiters(t, &group, key, 1)
	select {
	case <-stopped:
		t.Fatal("canceling one reader canceled the refresh its peer still needed")
	default:
	}
	cancelB()
	waitForBrowseSignal(t, b)
	waitForBrowseSignal(t, stopped)
	waitForBrowseSyncWaiters(t, &group, key, 0)

	resumed := make(chan struct{})
	waitForBrowseSignal(t, startBrowseWait(t.Context(), &group, key, func(context.Context) {
		close(resumed)
	}))
	waitForBrowseSignal(t, resumed)
}
