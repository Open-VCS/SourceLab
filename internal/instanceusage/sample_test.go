package instanceusage

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSnapshotCPURate(t *testing.T) {
	when := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	initial := 10 * time.Second
	current := 17 * time.Second
	memory := uint64(8192)
	old := counters{scope: "linux_cgroup_v2", cpu: &initial}
	new := counters{scope: "linux_cgroup_v2", cpu: &current, memory: &memory}
	got := snapshot(when.Add(4*time.Second), when, new, old, nil)
	if got.CPUPercent == nil || *got.CPUPercent != 175 || got.MemoryBytes == nil || *got.MemoryBytes != memory {
		t.Fatalf("expected 175%% of a core and 8192 bytes, got %+v", got)
	}

	for _, pair := range [][2]counters{
		{new, counters{scope: "versionlab_process", cpu: &initial}},
		{old, new},
		{counters{scope: old.scope}, old},
	} {
		if got := snapshot(when.Add(4*time.Second), when, pair[0], pair[1], nil); got.CPUPercent != nil {
			t.Fatalf("invalid rate must be unavailable, got %v", *got.CPUPercent)
		}
	}
	if got := snapshot(when, time.Time{}, new, old, nil); got.CPUPercent != nil {
		t.Fatal("initial sample has no rate")
	}
}

func TestHTTPResponseRates(t *testing.T) {
	var sampler Sampler
	writer := httptest.NewRecorder()
	handler := sampler.WrapHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "body")
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, " trailing")
	}))
	handler.ServeHTTP(writer, httptest.NewRequest(http.MethodGet, "/", nil))
	if !writer.Flushed || writer.Body.String() != "body trailing" {
		t.Fatalf("instrumentation altered a flushed HTTP response: %q", writer.Body)
	}
	if got := byteRate(sampler.responseBytes.Load(), 3, 2*time.Second); got == nil || *got != 5 {
		t.Fatalf("wrong response body rate: %v", got)
	}
	if byteRate(5, 6, time.Second) != nil || byteRate(10, 2, 0) != nil {
		t.Fatal("reported an invalid body rate")
	}
}
