// Copyright is governed by the repository LICENSE.
package repoapi

import (
	"context"
	"sync"
	"time"
)

// Mutable branch pointers have a short validation window even when a hook is
// unavailable. Content may be reused longer only under a still-readable,
// currently verified exact pin. No viewer identity or credentials are cached.
const (
	publicCodeReadLimit    = 14 * time.Second
	publicCodeFresh        = 2 * time.Second
	publicCodeBytesTTL     = 2 * time.Minute
	publicCodeMaxItems     = 512
	publicCodeMaxItemBytes = 2 << 20
	publicCodeMaxBytes     = 16 << 20
	publicCodeMaxFlights   = 24
)

type publicCodeScope struct {
	Repo, Native, Owner, Storage, Remote string
	Archived                             bool
}
type publicCodeCacheKey struct {
	Scope                        publicCodeScope
	Branch, Revision, Kind, Path string
}
type publicCodeRecord struct {
	data          []byte
	expires, used time.Time
}
type publicCodeFlight struct {
	done    chan struct{}
	data    []byte
	err     error
	invalid bool
}
type publicCodeWarm struct {
	key            branchUpdateKey
	run            func(context.Context)
	running, again bool
}
type publicCodeCache struct {
	ctx         context.Context
	mu          sync.Mutex
	entries     map[publicCodeCacheKey]publicCodeRecord
	flights     map[publicCodeCacheKey]*publicCodeFlight
	warms       map[branchUpdateKey]*publicCodeWarm
	warmQueue   []*publicCodeWarm
	warmWorkers int
	bytes       int
	readers     chan struct{}
	readQueue   chan struct{}
	now         func() time.Time
}

var errPublicCodeBusy = &apiError{503, "public repository content is refreshing; try again shortly"}
var errPublicCodeChanged = &apiError{409, "the public branch changed while loading; refresh the repository"}
var errPublicCodeUnavailable = &apiError{503, "could not verify the current public repository content"}
var errPublicCodeGone = &apiError{404, "public branch or repository is no longer available"}

func newPublicCodeCache(ctx context.Context) *publicCodeCache {
	if ctx == nil {
		ctx = context.Background()
	}
	return &publicCodeCache{ctx: ctx, entries: make(map[publicCodeCacheKey]publicCodeRecord), flights: make(map[publicCodeCacheKey]*publicCodeFlight),
		warms: make(map[branchUpdateKey]*publicCodeWarm), readers: make(chan struct{}, 4), readQueue: make(chan struct{}, publicCodeMaxFlights), now: time.Now}
}

// Small text/tree/history values normally use 2 MiB. A verified image
// preview may reuse the existing raster limit; it still consumes the same
// instance-wide 16 MiB cache budget, never an unbounded per-file allowance.
func publicCodeItemLimit(kind string) int {
	if kind == "preview-bytes" {
		return maxRasterPreviewBytes
	}
	return publicCodeMaxItemBytes
}
func (c *publicCodeCache) drop(k publicCodeCacheKey) {
	c.bytes -= len(c.entries[k].data)
	delete(c.entries, k)
}
func (c *publicCodeCache) retain(k publicCodeCacheKey, data []byte, ttl time.Duration) {
	now := c.now()
	if len(data) > publicCodeItemLimit(k.Kind) {
		return
	}
	if _, ok := c.entries[k]; ok {
		c.drop(k)
	}
	for len(c.entries) >= publicCodeMaxItems || c.bytes+len(data) > publicCodeMaxBytes {
		var victim publicCodeCacheKey
		var oldest time.Time
		for key, item := range c.entries {
			if !now.Before(item.expires) {
				victim = key
				break
			}
			if oldest.IsZero() || item.used.Before(oldest) {
				oldest = item.used
				victim = key
			}
		}
		c.drop(victim)
	}
	c.entries[k] = publicCodeRecord{data: data, expires: now.Add(ttl), used: now}
	c.bytes += len(data)
}
func (c *publicCodeCache) get(ctx context.Context, k publicCodeCacheKey, ttl time.Duration, load func(context.Context) ([]byte, error)) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.mu.Lock()
	now := c.now()
	if item, ok := c.entries[k]; ok {
		if now.Before(item.expires) {
			item.used = now
			c.entries[k] = item
			c.mu.Unlock()
			return item.data, nil
		}
		c.drop(k)
	}
	f := c.flights[k]
	if f == nil {
		if len(c.flights) >= publicCodeMaxFlights {
			c.mu.Unlock()
			return nil, errPublicCodeBusy
		}
		f = &publicCodeFlight{done: make(chan struct{})}
		c.flights[k] = f
		go func() {
			ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
			defer cancel()
			data, err := load(ctx)
			c.mu.Lock()
			if f.invalid {
				data, err = nil, errPublicCodeChanged
			}
			if err == nil && ctx.Err() != nil {
				data, err = nil, ctx.Err()
			}
			if err == nil {
				c.retain(k, data, ttl)
			}
			f.data, f.err = data, err
			delete(c.flights, k)
			close(f.done)
			c.mu.Unlock()
		}()
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-f.done:
		return f.data, f.err
	}
}

// Drop matching *published and in-flight* reads. In particular a read of the
// old tip that finishes after a push cannot reinsert it or return it as live.
func (c *publicCodeCache) invalidate(key branchUpdateKey) {
	c.mu.Lock()
	defer c.mu.Unlock()
	matches := func(k publicCodeCacheKey) bool {
		return k.Scope.Native == key.native && (k.Branch == "" || k.Branch == key.branch)
	}
	for k := range c.entries {
		if matches(k) {
			c.drop(k)
		}
	}
	for k, f := range c.flights {
		if matches(k) {
			f.invalid = true
		}
	}
}

// Queue brief push bursts by branch, not by event or viewer. Four workers
// drain in FIFO order; a hot branch is requeued at the tail. Even at the
// bounded admission ceiling the invalidation has already happened, so the
// next request does a coalesced authoritative refresh rather than serve old data.
func (c *publicCodeCache) warm(key branchUpdateKey, refresh func(context.Context)) {
	c.invalidate(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	if active := c.warms[key]; active != nil {
		if active.running {
			active.again = true
		}
		return
	}
	if len(c.warms) >= 64 || c.ctx.Err() != nil {
		return
	}
	w := &publicCodeWarm{key: key, run: refresh}
	c.warms[key] = w
	c.warmQueue = append(c.warmQueue, w)
	if c.warmWorkers < 4 {
		c.warmWorkers++
		go c.warmWorker()
	}
}
func (c *publicCodeCache) warmWorker() {
	for {
		c.mu.Lock()
		if len(c.warmQueue) == 0 || c.ctx.Err() != nil {
			c.warmWorkers--
			if c.ctx.Err() != nil {
				clear(c.warms)
				clear(c.warmQueue)
				c.warmQueue = nil
			}
			c.mu.Unlock()
			return
		}
		w := c.warmQueue[0]
		c.warmQueue[0] = nil
		c.warmQueue = c.warmQueue[1:]
		w.running = true
		c.mu.Unlock()
		ctx, cancel := context.WithTimeout(c.ctx, 15*time.Second)
		w.run(ctx)
		cancel()
		c.mu.Lock()
		if w.again && c.ctx.Err() == nil {
			w.again = false
			w.running = false
			c.warmQueue = append(c.warmQueue, w)
		} else {
			delete(c.warms, w.key)
		}
		c.mu.Unlock()
	}
}
