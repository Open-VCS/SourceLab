package repoapi

import (
	"context"
	"sync"
	"time"
)

const browseSyncTimeout = 30 * time.Second

type browseSyncKey struct {
	workspace string
	callerID  string
}

type browseSyncFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
}

// browseSyncs collapses only overlapping refreshes. It never caches a result
// or shares a caller's Lore credential with another caller or repository.
type browseSyncs struct {
	mu     sync.Mutex
	active map[browseSyncKey]*browseSyncFlight
}

func (g *browseSyncs) wait(ctx context.Context, key browseSyncKey, refresh func(context.Context)) {
	if ctx.Err() != nil {
		return
	}
	g.mu.Lock()
	flight := g.active[key]
	if flight == nil {
		// Individual HTTP requests can go away without taking a live peer's
		// refresh with them. The last waiter still cancels the real command.
		shared, cancel := context.WithTimeout(context.WithoutCancel(ctx), browseSyncTimeout)
		flight = &browseSyncFlight{done: make(chan struct{}), cancel: cancel}
		if g.active == nil {
			g.active = make(map[browseSyncKey]*browseSyncFlight)
		}
		g.active[key] = flight
		go g.run(shared, key, flight, refresh)
	}
	flight.waiters++
	g.mu.Unlock()

	select {
	case <-flight.done:
	case <-ctx.Done():
		g.mu.Lock()
		if g.active[key] == flight {
			flight.waiters--
			if flight.waiters == 0 {
				delete(g.active, key)
				flight.cancel()
			}
		}
		g.mu.Unlock()
	}
}

func (g *browseSyncs) run(ctx context.Context, key browseSyncKey, flight *browseSyncFlight, refresh func(context.Context)) {
	defer flight.cancel()
	refresh(ctx)
	g.mu.Lock()
	if g.active[key] == flight {
		delete(g.active, key)
	}
	close(flight.done)
	g.mu.Unlock()
}
