package loreserver

import (
	"bytes"
	"strings"
	"sync"
	"testing"
)

// These lines mirror the JSON emitted by Lore 0.15.0's tracing subscriber.
const (
	observableGaugeDiagnostic = `{"timestamp":"2026-12-06T11:44:00.000000Z","level":"ERROR","fields":{"message":"Callbacks for this ObservableGauge will not be invoked. Check View Configuration.","log.logger":"opentelemetry_sdk","name":"InstrumentCreationFailed","instrument.name":"lore.server.open_file_descriptors"},"target":"opentelemetry_sdk::metrics::instrument"}`
	ordinaryStartupLine       = `{"timestamp":"2026-12-06T11:44:00.000001Z","level":"INFO","fields":{"message":"lore server starting"},"target":"lore_server"}`
	ordinaryErrorLine         = `{"timestamp":"2026-12-06T11:44:00.000002Z","level":"ERROR","fields":{"message":"failed to bind listener"},"target":"lore_server"}`
	quotedMessageLine         = `{"timestamp":"2026-12-06T11:44:00.000003Z","level":"INFO","fields":{"message":"documented: Callbacks for this ObservableGauge will not be invoked","log.logger":"lore_server","name":"InstrumentCreationFailed"},"target":"lore_server"}`
)

func TestLoreTelemetryDiagnosticMatcher(t *testing.T) {
	tests := []struct {
		name string
		line string
		want bool
	}{
		{"upstream gauge diagnostic", observableGaugeDiagnostic, true},
		{"ordinary startup line", ordinaryStartupLine, false},
		{"ordinary error", ordinaryErrorLine, false},
		{"message quoted by another logger", quotedMessageLine, false},
		{"logger without event name", `{"level":"ERROR","fields":{"message":"Callbacks for this ObservableGauge will not be invoked","log.logger":"opentelemetry_sdk"},"target":"x"}`, false},
		{"event name without logger", `{"level":"ERROR","fields":{"message":"Callbacks for this ObservableGauge will not be invoked","name":"InstrumentCreationFailed"},"target":"x"}`, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := isLoreTelemetryDiagnostic(test.line); got != test.want {
				t.Fatalf("isLoreTelemetryDiagnostic = %v, want %v for %s", got, test.want, test.line)
			}
		})
	}
}

// TestConsumeFiltersOnlyTelemetryDiagnostics feeds a fake child log stream
// through the same consumer the real pipes use. Without an exporter the exact
// upstream diagnostic is dropped; every other line and its order survives.
func TestConsumeFiltersOnlyTelemetryDiagnostics(t *testing.T) {
	var forwarded bytes.Buffer
	s, err := New(Config{DataRoot: t.TempDir(), LogWriter: &forwarded})
	if err != nil {
		t.Fatal(err)
	}
	input := strings.Join([]string{
		ordinaryStartupLine,
		observableGaugeDiagnostic,
		ordinaryErrorLine,
		observableGaugeDiagnostic,
		`{"level":"INFO","fields":{"message":"lore server ready"},"target":"lore_server"}`,
	}, "\n") + "\n"
	consumeStream(s, input)

	wantLines := []string{
		ordinaryStartupLine,
		ordinaryErrorLine,
		`{"level":"INFO","fields":{"message":"lore server ready"},"target":"lore_server"}`,
	}
	want := "lore: " + strings.Join(wantLines, "\nlore: ") + "\n"
	if got := forwarded.String(); got != want {
		t.Fatalf("forwarded stream = %q, want %q", got, want)
	}
	logs := s.Logs(0)
	if len(logs) != 3 {
		t.Fatalf("retained logs = %d, want 3: %v", len(logs), logs)
	}
	if got := strings.Join(logs, "\n") + "\n"; got != strings.Join(wantLines, "\n")+"\n" {
		t.Fatalf("retained logs changed order: %v", logs)
	}
}

// TestConsumeKeepsDiagnosticsWithExporter proves the filter is scoped to the
// no-exporter default: once a collector is configured the diagnostic is again
// visible because it would indicate a real metric-pipeline problem.
func TestConsumeKeepsDiagnosticsWithExporter(t *testing.T) {
	var forwarded bytes.Buffer
	s, err := New(Config{
		DataRoot:  t.TempDir(),
		LogWriter: &forwarded,
		OTLP:      OTLPConfig{Endpoint: "http://collector:4317"},
	})
	if err != nil {
		t.Fatal(err)
	}
	consumeStream(s, observableGaugeDiagnostic+"\n")
	if got := forwarded.String(); got != "lore: "+observableGaugeDiagnostic+"\n" {
		t.Fatalf("diagnostic was filtered with an exporter configured: %q", got)
	}
	if logs := s.Logs(0); len(logs) != 1 {
		t.Fatalf("retained logs = %v, want the diagnostic", logs)
	}
}

func TestManagedEnvironmentKeepsRUSTLOGIntact(t *testing.T) {
	got := managedEnvironment([]string{
		"PATH=/usr/bin",
		"RUST_LOG=lore=debug,lore_server=info",
	})
	count := 0
	for _, entry := range got {
		if strings.HasPrefix(entry, "RUST_LOG=") {
			count++
			if entry != "RUST_LOG=lore=debug,lore_server=info" {
				t.Fatalf("RUST_LOG changed: %q", entry)
			}
		}
	}
	if count != 1 {
		t.Fatalf("RUST_LOG entries = %d, want exactly 1: %v", count, got)
	}
}

func consumeStream(s *Supervisor, input string) {
	var readers sync.WaitGroup
	readers.Add(1)
	s.consume(&readers, strings.NewReader(input))
	readers.Wait()
}
