package loreserver

import "sync"

const (
	defaultLogLines = 500
	defaultLogBytes = 256 * 1024
)

// logRing retains recent child output for diagnostics without unbounded growth.
type logRing struct {
	mu    sync.Mutex
	lines []string
	bytes int
}

func (r *logRing) add(line string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lines = append(r.lines, line)
	r.bytes += len(line) + 1
	for len(r.lines) > defaultLogLines || r.bytes > defaultLogBytes {
		r.bytes -= len(r.lines[0]) + 1
		r.lines = r.lines[1:]
	}
}

// Logs returns a copy of up to limit recent child log lines, oldest first.
func (s *Supervisor) Logs(limit int) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logs.snapshot(limit)
}

func (r *logRing) snapshot(limit int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	start := 0
	if limit > 0 && len(r.lines) > limit {
		start = len(r.lines) - limit
	}
	out := make([]string, len(r.lines)-start)
	copy(out, r.lines[start:])
	return out
}
