// Package instanceusage samples bounded process, cgroup, and filesystem
// counters without traversing repository contents.
package instanceusage

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/felixge/httpsnoop"
)

const interval = 5 * time.Second

// Snapshot is a recent observation. Nil values mean the counter is unavailable,
// not that the server consumed zero resources.
type Snapshot struct {
	SampledAt                  time.Time `json:"sampled_at"`
	Scope                      string    `json:"scope"`
	CPUPercent                 *float64  `json:"cpu_percent"`
	MemoryBytes                *uint64   `json:"memory_bytes"`
	MemoryLimit                *uint64   `json:"memory_limit_bytes"`
	Storage                    *Volume   `json:"storage"`
	HTTPResponseBytesPerSecond *float64  `json:"http_response_bytes_per_second"`
}

// Volume measures the filesystem holding the configured Lore data, not the
// physical size of the repositories or an estimate of their logical sizes.
type Volume struct {
	CapacityBytes  uint64 `json:"capacity_bytes"`
	UsedBytes      uint64 `json:"used_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
}

type counters struct {
	scope       string
	cpu         *time.Duration
	memory      *uint64
	memoryLimit *uint64
}

type Sampler struct {
	mu            sync.RWMutex
	current       Snapshot
	responseBytes atomic.Uint64
}

// Start samples immediately, then every five seconds until ctx is done.
// volumePath is used locally for statfs only and is never returned to clients.
func Start(ctx context.Context, volumePath string) *Sampler {
	s := &Sampler{current: Snapshot{SampledAt: time.Now().UTC(), Scope: "unavailable"}}
	go func() {
		read := resourceReader()
		previousAt := time.Now()
		previous := read()
		var previousBytes uint64
		s.mu.Lock()
		s.current = snapshot(previousAt, time.Time{}, previous, counters{}, nil)
		s.mu.Unlock()
		storage := readVolume(volumePath)
		s.mu.Lock()
		s.current.Storage = storage
		s.mu.Unlock()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				now := time.Now()
				next := read()
				result := snapshot(now, previousAt, next, previous, readVolume(volumePath))
				bytes := s.responseBytes.Load()
				result.HTTPResponseBytesPerSecond = byteRate(bytes, previousBytes, now.Sub(previousAt))
				previousBytes = bytes
				s.mu.Lock()
				s.current = result
				s.mu.Unlock()
				previousAt, previous = now, next
			}
		}
	}()
	return s
}

// WrapHTTP tracks only completed VersionLab HTTP response body writes. It
// deliberately does not present this count as native Lore or network traffic.
func (s *Sampler) WrapHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		written := httpsnoop.CaptureMetrics(next, w, r).Written
		if written > 0 {
			s.responseBytes.Add(uint64(written))
		}
	})
}

func byteRate(current, previous uint64, elapsed time.Duration) *float64 {
	if elapsed <= 0 || current < previous {
		return nil
	}
	rate := float64(current-previous) / elapsed.Seconds()
	return &rate
}

func (s *Sampler) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

func snapshot(now, previousAt time.Time, next, previous counters, storage *Volume) Snapshot {
	result := Snapshot{
		SampledAt:   now.UTC(),
		Scope:       next.scope,
		MemoryBytes: next.memory,
		MemoryLimit: next.memoryLimit,
		Storage:     storage,
	}
	elapsed := now.Sub(previousAt)
	if !previousAt.IsZero() && elapsed > 0 && next.scope == previous.scope &&
		next.cpu != nil && previous.cpu != nil && *next.cpu >= *previous.cpu {
		value := 100 * float64(*next.cpu-*previous.cpu) / float64(elapsed)
		result.CPUPercent = &value
	}
	return result
}
