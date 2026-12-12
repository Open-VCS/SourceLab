package metrics

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const tokenOne = "test_scrape_credential_one_123456789"
const tokenTwo = "test_scrape_credential_two_123456789"

func TestPrivateMetricsScrape(t *testing.T) {
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := port.Addr().String()
	_ = port.Close()
	var token atomic.Value
	token.Store(tokenOne)
	m, stop, err := Start(addr, func() string { return token.Load().(string) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	client := &http.Client{Timeout: 5 * time.Second}
	request := func(method, path, credential string, want int) string {
		t.Helper()
		r, err := http.NewRequest(method, "http://"+addr+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if credential != "" {
			r.Header.Set("Authorization", "Bearer "+credential)
		}
		reply, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer reply.Body.Close()
		body, err := io.ReadAll(reply.Body)
		if err != nil || reply.StatusCode != want || reply.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: status=%d want %d, error=%v", method, path, reply.StatusCode, want, err)
		}
		if want != http.StatusOK && strings.Contains(string(body), "versionlab_http_requests_total") {
			t.Fatal("failed request exposed metrics")
		}
		return string(body)
	}
	request("GET", Path, "", 401)
	request("GET", Path, "incorrect", 401)
	request("GET", "/metrics?token="+tokenOne, "", 401)
	request("POST", Path, tokenOne, 405)
	request("GET", "/api/v1/auth/me", tokenOne, 404)
	request("GET", "/%6detrics", tokenOne, 404)
	release := make(chan struct{}, 1)
	main := httptest.NewServer(m.WrapHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("streaming flush: %v", err)
		}
		<-release
	})))
	t.Cleanup(main.Close)
	defer close(release)
	resp, err := client.Get(main.URL + "/alice/private/repo-0987?search=private-data")
	if err != nil {
		t.Fatal(err)
	}
	if sample := request("GET", Path, tokenOne, 200); !strings.Contains(sample, "versionlab_http_requests_in_flight 1\n") {
		t.Error("in-flight request not tracked")
	}
	release <- struct{}{}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	m.ObserveDatabase(true)
	m.ObserveLore(false)
	sample := request("GET", Path, tokenOne, 200)
	for _, line := range []string{
		`versionlab_http_requests_total{status_class="2xx"} 1`,
		"versionlab_http_request_duration_seconds_count 1",
		"versionlab_http_requests_in_flight 0",
		`versionlab_readiness_checks_total{dependency="database",result="ready"} 1`,
		`versionlab_readiness_checks_total{dependency="lore",result="not_ready"} 1`,
	} {
		if !strings.Contains(sample, line+"\n") {
			t.Errorf("scrape missing %q:\n%s", line, sample)
		}
	}
	for _, private := range []string{"alice", "repo-0987", "private-data", tokenOne, tokenTwo, "process_start_time", "go_info"} {
		if strings.Contains(sample, private) {
			t.Errorf("scrape contained %q", private)
		}
	}
	token.Store(tokenTwo)
	request("GET", Path, tokenOne, 401)
	request("GET", Path, tokenTwo, 200)
	token.Store("")
	request("GET", Path, tokenTwo, 401)
	stop()
	if _, err := client.Get("http://" + addr + Path); err == nil {
		t.Fatal("listener leaked after stop")
	}
}

func TestMetricsDisabledAndInvalidBinds(t *testing.T) {
	m, stop, err := Start("", func() string { t.Error("disabled metrics read credential"); return "" })
	defer stop()
	if err != nil || m != nil {
		t.Fatalf("disabled metrics allocated collectors: %v", err)
	}
	for _, addr := range []string{":9091", "0.0.0.0:9091", "[::]:9091", "192.0.2.1:9091", "localhost:9091", "127.0.0.1:0", "[::ffff:127.0.0.1]:9091"} {
		if _, _, err := Start(addr, func() string { return tokenOne }); err == nil {
			t.Errorf("unsafe bind %s", addr)
		}
	}
	for _, addr := range []string{"127.0.0.1:9091", "[::1]:9091"} {
		if err := ValidateBind(addr); err != nil {
			t.Errorf("safe bind %s rejected: %v", addr, err)
		}
		if _, _, err := Start(addr, func() string { return "" }); err == nil {
			t.Error("missing token allowed")
		}
	}
	for _, invalid := range []string{"short", strings.Repeat("a", 129), tokenOne + "\n"} {
		if err := ValidateToken(invalid); err == nil {
			t.Error("invalid token allowed")
		}
	}
}
