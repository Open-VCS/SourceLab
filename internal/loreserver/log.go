package loreserver

import (
	"strings"
	"sync"
)

const (
	defaultLogLines = 500
	defaultLogBytes = 256 * 1024

	// Upstream Lore 0.15.0 registers ObservableGauge instruments for its server,
	// IO pool, and runtime counters, but a stock configuration has no OTLP
	// exporter and therefore no meter reader. The OpenTelemetry SDK then logs an
	// ERROR through its own logger on every instrument creation:
	//
	//   name=InstrumentCreationFailed
	//   log.logger=opentelemetry_sdk
	//   message="Callbacks for this ObservableGauge will not be invoked. Check
	//   View Configuration."
	//
	// This was reproduced against the pinned release in config/lore.version
	// (0.15.0). VersionLab contains no OTel code; the emitter is the supervised
	// child. The diagnostic is noise rather than a VersionLab startup failure:
	// the server still becomes ready and all non-metric behaviour is unaffected.
	// VersionLab therefore drops only this exact event while no exporter is
	// configured. With an exporter the callbacks run, and any remaining
	// diagnostic is a real configuration problem that must stay visible.
	telemetryLoggerName         = "opentelemetry_sdk"
	telemetryInstrumentFailure  = "InstrumentCreationFailed"
	telemetryObservableGaugeMsg = "Callbacks for this ObservableGauge will not be invoked"
)

// isLoreTelemetryDiagnostic matches the specific upstream ObservableGauge
// instrumentation warning. Matching requires all three independent signals so
// an ordinary error line that merely quotes part of the message is preserved.
func isLoreTelemetryDiagnostic(line string) bool {
	return strings.Contains(line, telemetryLoggerName) &&
		strings.Contains(line, telemetryInstrumentFailure) &&
		strings.Contains(line, telemetryObservableGaugeMsg)
}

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
