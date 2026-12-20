package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testActivityEvent(t *testing.T, name string, data any) loreEvent {
	t.Helper()
	payload, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	return loreEvent{TagName: name, Data: payload}
}

func TestReportedActivityWalksBothParentsWithoutDateShortcut(t *testing.T) {
	digest := func(c string) string { return strings.Repeat(c, 64) }
	zero, head, side, predecessor, ancestor := digest("0"), digest("a"), digest("b"), digest("c"), digest("d")
	repo := strings.Repeat("e", 32)
	now := time.Date(2026, 12, 18, 1, 0, 0, 0, time.FixedZone("UTC+2", 7200))
	type sample struct {
		self, other string
		time        int64
	}
	// An old child can have a recently dated ancestor. Neither that edge
	// nor the second merge parent can be pruned using authored timestamps.
	graph := map[string]sample{
		head:        {predecessor, side, now.UnixMilli()},
		predecessor: {ancestor, zero, now.AddDate(0, 0, -60).UnixMilli()},
		side:        {ancestor, zero, now.AddDate(0, 0, -10).UnixMilli()},
		ancestor:    {zero, zero, now.AddDate(0, 0, -12).UnixMilli()},
	}
	var calls []string
	read := func(_ context.Context, args ...string) ([]loreEvent, error) {
		if len(args) != 5 || args[0] != "history" || args[1] != "--oneline" || args[2] != "--revision" {
			t.Fatalf("unexpected pinned history arguments: %v", args)
		}
		pin := args[3]
		calls = append(calls, pin)
		out := []loreEvent{testActivityEvent(t, "revisionHistory", map[string]string{"repository": repo})}
		for pin != zero {
			item, ok := graph[pin]
			if !ok {
				t.Fatalf("unexpected pin %q", pin)
			}
			out = append(out, testActivityEvent(t, "revisionHistoryEntry", map[string]any{"revision": pin, "parent": []string{item.self, item.other}}),
				testActivityEvent(t, "metadata", map[string]any{"key": "timestamp", "value": map[string]any{"tagName": "numeric", "data": item.time}}))
			pin = item.self
		}
		return append(out, testActivityEvent(t, "complete", map[string]int{"status": 0})), nil
	}
	memo := map[string]activityRevision{}
	tips := map[string]string{"first": head, "second": head}
	if got, err := walkReportedActivity(t.Context(), read, repo, tips, memo, nil, 1); got != nil || !errors.Is(err, errActivityMoreWork) {
		t.Fatalf("partial walk should give no totals: %v %v", got, err)
	}
	got, err := walkReportedActivity(t.Context(), read, repo, tips, memo, nil, 2)
	if err != nil || len(got) != 4 || len(calls) != 2 || !slices.Contains(calls, side) {
		t.Fatalf("graph or cache: %v %v; calls=%v", got, err, calls)
	}
	window := activityWindow(now, got)
	if len(window) != 3 || window[ancestor].millis == 0 || window[side].millis == 0 {
		t.Fatal("30 UTC date window omitted a reachable commit", window)
	}
	start := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	bounds := map[string]activityRevision{"before": {millis: start.Add(-time.Millisecond).UnixMilli()}, "first": {millis: start.UnixMilli()},
		"last": {millis: end.Add(-time.Millisecond).UnixMilli()}, "after": {millis: end.UnixMilli()}}
	if keys := slices.Sorted(maps.Keys(activityWindow(now, bounds))); !slices.Equal(keys, []string{"first", "last"}) {
		t.Fatalf("wrong 30 UTC date boundaries: %v", keys)
	}
}

func TestActivityHistoryRejectsUnknownAuthFailureAndMissingEvidence(t *testing.T) {
	repo := strings.Repeat("f", 32)
	pin := strings.Repeat("a", 64)
	begin := testActivityEvent(t, "revisionHistory", map[string]string{"repository": repo})
	row := testActivityEvent(t, "revisionHistoryEntry", map[string]any{"revision": pin, "parent": []string{strings.Repeat("0", 64), strings.Repeat("0", 64)}})
	finish := testActivityEvent(t, "complete", map[string]int{"status": 0})
	denied := testActivityEvent(t, "complete", map[string]int{"status": 9})
	for name, events := range map[string][]loreEvent{
		"missing terminal":            {begin, row},
		"auth failure before history": {denied, begin, row, finish},
		"auth failure after history":  {begin, row, finish, denied},
		"wrong next row":              {begin, row, row, finish},
		"wrong repository":            {testActivityEvent(t, "revisionHistory", map[string]string{"repository": strings.Repeat("1", 32)}), row, finish},
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := readActivityHistoryPage(events, repo, pin); got != nil || !errors.Is(err, errActivityIncomplete) {
				t.Fatalf("unverified history accepted: %v %v", got, err)
			}
		})
	}
	for _, unsafe := range []string{"real@example.test", "123e4567-e89b-12d3-a456-426614174000", "ghp_examplesecret", "https://example.test", "Unknown", "abcdef00001234567890"} {
		if got := safeActivityAuthor(unsafe); got != "" {
			t.Fatalf("opaque author displayed: %q", got)
		}
	}
	if got := safeActivityAuthor(" Alice  Native "); got != "Alice Native" {
		t.Fatalf("safe recorded label discarded: %q", got)
	}
}

func TestCommitActivityCacheIsolatesPrincipalsAndAdmission(t *testing.T) {
	cache := newCommitActivityCache(t.Context())
	start := time.Date(2026, 12, 17, 23, 59, 58, 0, time.UTC)
	var clock atomic.Int64
	clock.Store(start.UnixNano())
	cache.now = func() time.Time { return time.Unix(0, clock.Load()) }
	a := commitActivityKey{"repo1", "native", "first"}
	b := commitActivityKey{"repo1", "native", "second"}
	c := commitActivityKey{"repo2", "native2", "first"}
	d := commitActivityKey{"repo3", "native3", "first"}
	started := make(chan string, 8)
	release := make(chan struct{})
	var releaseOnce sync.Once
	finish := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(finish)
	done := make(chan string, 8)
	build := func(label string) func(context.Context, *commitActivityProgress, time.Time) commitActivityResult {
		return func(ctx context.Context, progress *commitActivityProgress, now time.Time) commitActivityResult {
			started <- label
			select {
			case <-release:
			case <-ctx.Done():
			}
			result := activityResult("observed")
			result.view.Contributors = append(result.view.Contributors, activityContributor{Kind: "verified", Label: label, Count: 1})
			done <- label
			return result
		}
	}
	ask := func(key commitActivityKey, label string) commitActivityResult {
		return cache.observe(key, cache.now(), build(label))
	}
	wait := func(ch <-chan string) {
		t.Helper()
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("bounded worker did not progress")
		}
	}
	ask(a, "one")
	wait(started)
	ask(c, "three")
	wait(started)
	for _, entry := range []struct {
		key   commitActivityKey
		label string
	}{{a, "one"}, {b, "two"}, {d, "four"}} {
		if result := ask(entry.key, entry.label); result.view.State != "collecting" || result.daily != nil || len(result.view.Contributors) != 0 {
			t.Fatalf("busy observer exposed stale counts: %+v", result)
		}
	}
	select {
	case value := <-started:
		t.Fatalf("duplicate or over-budget scan started: %s", value)
	default:
	}
	finish()
	wait(done)
	wait(done)
	published := func(key commitActivityKey, label string) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) {
			if result := ask(key, label); result.view.State == "observed" {
				if len(result.view.Contributors) != 1 || result.view.Contributors[0].Label != label {
					t.Fatalf("principal leakage: %+v", result)
				}
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("async result never settled")
	}
	published(a, "one")
	// UTC calendar rollover invalidates an otherwise fresh report, and a
	// new principal must still acquire its own observation after it.
	clock.Store(start.Add(3 * time.Second).UnixNano())
	if got := ask(a, "new day"); got.view.State != "collecting" {
		t.Fatalf("stale old-day result: %+v", got)
	}
	wait(started)
	wait(done)
	published(a, "new day")
	clock.Store(start.Add(6 * time.Second).UnixNano())
	if got := ask(b, "two"); got.view.State != "collecting" {
		t.Fatalf("prior principal's report was visible: %+v", got)
	}
	wait(started)
	wait(done)
	published(b, "two")
}

// A well-populated history and branch inventory must finish in one admitted
// observation, even if it needs several scoped credentials, not HTTP polls.
func TestCommitActivityCompletesAcrossBoundedNativeBatches(t *testing.T) {
	const count = activityHistoryCalls*activityPageSize + 115
	const branches = activityBranchCalls + 2
	repo := strings.Repeat("e", 32)
	historyPin := func(i int) string { return fmt.Sprintf("%064x", i) }
	branchID := func(i int) string { return fmt.Sprintf("%032x", i) }
	zero, tip := historyPin(0), historyPin(count)
	finish := testActivityEvent(t, "complete", map[string]int{"status": 0})

	for _, scenario := range []string{"complete", "changed inventory", "empty live branch", "missing reported branches", "auth revoked during renewal"} {
		t.Run(scenario, func(t *testing.T) {
			cache := newCommitActivityCache(t.Context())
			key := commitActivityKey{"repo", repo, "actor"}
			progressCalls, lists, queries, pages := 0, 0, 0, 0
			started := make(chan struct{})
			proceed := make(chan struct{})
			var once sync.Once
			resume := func() { once.Do(func() { close(proceed) }) }
			t.Cleanup(resume)
			stamp := time.Now().UTC()
			read := func(_ context.Context, args ...string) ([]loreEvent, error) {
				switch {
				case slices.Equal(args, []string{"branch", "list"}):
					lists++
					total := branches
					if scenario == "missing reported branches" {
						total = 0
					}
					out := []loreEvent{testActivityEvent(t, "branchListBegin", map[string]string{"location": "remote"})}
					for id := 1; id <= total; id++ {
						out = append(out, testActivityEvent(t, "branchListEntry", map[string]string{
							"location": "remote", "id": branchID(id), "latest": tip,
						}))
					}
					return append(out, testActivityEvent(t, "branchListEnd", map[string]any{"location": "remote", "count": total}), finish), nil
				case len(args) == 3 && slices.Equal(args[:2], []string{"branch", "info"}):
					queries++
					pin := tip
					if scenario == "empty live branch" {
						pin = zero
					}
					if scenario == "changed inventory" && lists == 2 && args[2] == branchID(1) {
						pin = historyPin(count - 1)
					}
					return []loreEvent{testActivityEvent(t, "branchInfo", map[string]any{
						"id": args[2], "latestRemote": pin, "archived": args[2] != branchID(1),
					}), finish}, nil
				case len(args) == 5 && args[0] == "history" && args[2] == "--revision":
					pages++
					last, err := strconv.ParseInt(strings.TrimLeft(args[3], "0"), 16, 64)
					if err != nil || last <= 0 || last > count || args[4] != strconv.Itoa(activityPageSize) {
						return nil, fmt.Errorf("unexpected exact history request %v", args)
					}
					out := []loreEvent{testActivityEvent(t, "revisionHistory", map[string]string{"repository": repo})}
					for i := int(last); i > max(0, int(last)-activityPageSize); i-- {
						out = append(out, testActivityEvent(t, "revisionHistoryEntry", map[string]any{"revision": historyPin(i), "parent": []string{historyPin(i - 1), zero}}),
							testActivityEvent(t, "metadata", map[string]any{"key": "timestamp", "value": map[string]any{"tagName": "numeric", "data": stamp.UnixMilli()}}))
					}
					return append(out, finish), nil
				default:
					return nil, fmt.Errorf("unexpected command: %v", args)
				}
			}
			build := func(ctx context.Context, p *commitActivityProgress, now time.Time) commitActivityResult {
				progressCalls++
				if progressCalls == 2 {
					close(started)
					select {
					case <-proceed:
					case <-ctx.Done():
						return failedCommitActivity(ctx.Err())
					}
					if scenario == "auth revoked during renewal" {
						return activityResult("unavailable")
					}
				}
				if err := p.advanceGraph(ctx, read, repo); err != nil {
					return failedCommitActivity(err)
				}
				result := activityResult("observed")
				result.daily = map[string]int64{now.UTC().Format(time.DateOnly): int64(len(p.revisions))}
				return result
			}

			ask := func() commitActivityResult { return cache.observe(key, stamp, build) }
			if initial := ask(); initial.view.State != "collecting" || initial.daily != nil {
				t.Fatalf("initial state exposed partial data: %+v", initial)
			}
			if scenario != "missing reported branches" {
				select {
				case <-started:
				case <-time.After(2 * time.Second):
					t.Fatal("background did not progress without polling")
				}
				if intermediate := ask(); intermediate.view.State != "collecting" || intermediate.daily != nil || len(intermediate.view.Contributors) != 0 {
					t.Fatalf("slice gap leaked a report: %+v", intermediate)
				}
			}
			resume()

			until := time.Now().Add(2 * time.Second)
			for time.Now().Before(until) {
				result := ask()
				if result.view.State == "collecting" {
					time.Sleep(time.Millisecond)
					continue
				}
				state, expected := "observed", int64(count)
				switch scenario {
				case "changed inventory", "missing reported branches":
					state = "incomplete"
				case "auth revoked during renewal":
					state = "unavailable"
				case "empty live branch":
					expected = 0
				}
				if result.view.State != state {
					t.Fatalf("want %s, got %+v (batches=%d lists=%d info=%d pages=%d)", state, result, progressCalls, lists, queries, pages)
				}
				if state == "observed" {
					if result.daily[stamp.UTC().Format(time.DateOnly)] != expected || lists != 2 || queries != 2*branches ||
						(expected > 0 && (pages <= activityHistoryCalls || progressCalls < 4)) || (expected == 0 && pages != 0) {
						t.Fatalf("wrong complete result %+v (batches=%d lists=%d info=%d pages=%d)", result, progressCalls, lists, queries, pages)
					}
				} else if result.daily != nil || len(result.view.Contributors) != 0 {
					t.Fatalf("terminal failure leaked partial results %+v", result)
				}
				return
			}
			t.Fatal("background scan did not settle within fixed test budget")
		})
	}
}

func TestCommitActivityBatchesStopOnShutdownOrNoProgress(t *testing.T) {
	attempts := 0
	result := runCommitActivityBatches(t.Context(), &commitActivityProgress{}, func(context.Context, *commitActivityProgress) commitActivityResult {
		attempts++
		return activityResult("collecting")
	})
	if attempts != 1 || result.view.State != "incomplete" || result.daily != nil {
		t.Fatalf("stalled batch spun or yielded data: attempts %d result %+v", attempts, result)
	}

	lifecycle, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	cache := newCommitActivityCache(lifecycle)
	running, stopped := make(chan struct{}), make(chan struct{})
	var renewals atomic.Int64
	build := func(ctx context.Context, p *commitActivityProgress, _ time.Time) commitActivityResult {
		renewals.Add(1)
		close(running)
		<-ctx.Done()
		p.initial.ids = []string{"completed-progress"}
		close(stopped)
		return activityResult("collecting")
	}
	key := commitActivityKey{"repo", "native", "actor"}
	if first := cache.observe(key, time.Now(), build); first.view.State != "collecting" {
		t.Fatalf("first read %+v", first)
	}
	select {
	case <-running:
	case <-time.After(2 * time.Second):
		t.Fatal("background did not start")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdown did not cancel token batch")
	}
	if stopped := cache.observe(key, time.Now(), build); stopped.view.State != "unavailable" || stopped.daily != nil || renewals.Load() != 1 {
		t.Fatalf("shutdown exposed stale result or restarted work: %+v; %d", stopped, renewals.Load())
	}
}

// Exercise the registered teardown callback with an uncanceled caller
// context, as when an HTTP listener or the Lore process exits unexpectedly.
func TestCommitActivityServiceTeardownClosesAdmissionAndDrains(t *testing.T) {
	var shutdown func(context.Context) error
	server := RegisterWithOptions(http.NewServeMux(), newUsageTestDB(t), testUserID, nil, Options{
		ServiceContext:            t.Context(),
		SetCommitActivityShutdown: func(stop func(context.Context) error) { shutdown = stop },
	})
	if shutdown == nil {
		t.Fatal("repository registration did not expose the native read drain")
	}
	started, stopped, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	t.Cleanup(finish)
	key := commitActivityKey{"repo", "native", "actor"}
	var attempts atomic.Int64
	build := func(ctx context.Context, _ *commitActivityProgress, _ time.Time) commitActivityResult {
		attempts.Add(1)
		close(started)
		<-ctx.Done()
		close(stopped)
		<-release // A scoped token is still owned until this cleanup exits.
		return activityResult("unavailable")
	}
	if first := server.commitActivity.observe(key, time.Now(), build); first.view.State != "collecting" {
		t.Fatalf("unexpected admission: %+v", first)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("activity did not start")
	}

	drain, cancel := context.WithCancel(t.Context())
	cancel()
	if err := shutdown(drain); !errors.Is(err, context.Canceled) {
		t.Fatalf("drain ignored its caller's shutdown budget: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("teardown did not cancel the native read")
	}
	if t.Context().Err() != nil {
		t.Fatal("fixture only canceled its drain budget, not its service caller")
	}
	another := commitActivityKey{"repo2", "native2", "actor2"}
	if denied := server.commitActivity.observe(another, time.Now(), build); denied.view.State != "unavailable" || attempts.Load() != 1 {
		t.Fatalf("shutdown admitted another native read: %+v; attempts=%d", denied, attempts.Load())
	}
	drain, cancel = context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	entered, returned := make(chan struct{}), make(chan error, 1)
	go func() {
		close(entered)
		returned <- shutdown(drain)
	}()
	<-entered
	select {
	case err := <-returned:
		t.Fatalf("drain returned before credential cleanup: %v", err)
	default:
	}
	finish()
	if err := <-returned; err != nil {
		t.Fatalf("drain did not wait successfully for cleanup: %v", err)
	}
}
