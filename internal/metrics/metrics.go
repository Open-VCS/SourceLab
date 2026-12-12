// Package metrics owns VersionLab's isolated, opt-in Prometheus registry.
package metrics

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/felixge/httpsnoop"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const Path = "/metrics"

func ValidateBind(address string) error {
	if address == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return errors.New("must be a literal loopback IP and TCP port, or empty")
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() || ip.Zone() != "" || ip.Is4In6() {
		return errors.New("must use a literal loopback IP address")
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return errors.New("must use a TCP port from 1 through 65535")
	}
	return nil
}

func ValidateToken(token string) error {
	if token == "" {
		return nil
	} // Valid only while disabled.
	if len(token) < 32 || len(token) > 128 {
		return errors.New("must contain 32–128 URL-safe token characters")
	}
	for _, c := range token {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return errors.New("must contain only ASCII letters, digits, hyphen, and underscore")
		}
	}
	return nil
}

type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration prometheus.Histogram
	inFlight prometheus.Gauge
	probes   *prometheus.CounterVec
}

func newMetrics() *Metrics {
	const namespace = "versionlab"
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "http_requests_total",
			Help: "Completed requests on the main VersionLab HTTP listener by HTTP status class.",
		}, []string{"status_class"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace, Name: "http_request_duration_seconds",
			Help:    "Time spent serving completed requests on the main VersionLab HTTP listener.",
			Buckets: []float64{.005, .025, .05, .1, .25, .5, 1, 2.5, 5, 15, 60},
		}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Namespace: namespace, Name: "http_requests_in_flight",
			Help: "Requests currently being served on the main VersionLab HTTP listener.",
		}),
		probes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace, Name: "readiness_checks_total",
			Help: "Database and Lore readiness outcomes observed by /ready requests.",
		}, []string{"dependency", "result"}),
	}
	m.registry.MustRegister(m.requests, m.duration, m.inFlight, m.probes)
	for _, status := range []string{"1xx", "2xx", "3xx", "4xx", "5xx", "other"} {
		m.requests.WithLabelValues(status)
	}
	for _, dep := range []string{"database", "lore"} {
		for _, result := range []string{"ready", "not_ready"} {
			m.probes.WithLabelValues(dep, result)
		}
	}
	return m
}

// WrapHTTP preserves streaming and optional ResponseWriter interfaces.
func (m *Metrics) WrapHTTP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.inFlight.Inc()
		defer m.inFlight.Dec()
		sample := httpsnoop.CaptureMetrics(next, w, r)
		status := "other"
		if sample.Code >= 100 && sample.Code <= 599 {
			status = strconv.Itoa(sample.Code/100) + "xx"
		}
		m.requests.WithLabelValues(status).Inc()
		m.duration.Observe(sample.Duration.Seconds())
	})
}

func (m *Metrics) ObserveDatabase(ready bool) { m.observe("database", ready) }
func (m *Metrics) ObserveLore(ready bool)     { m.observe("lore", ready) }
func (m *Metrics) observe(dependency string, ready bool) {
	result := "not_ready"
	if ready {
		result = "ready"
	}
	m.probes.WithLabelValues(dependency, result).Inc()
}

func (m *Metrics) handler(currentToken func() string) http.Handler {
	gather := promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{DisableCompression: true, MaxRequestsInFlight: 2})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path != Path || r.URL.RawPath != "" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if !authorized(r, currentToken()) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		gather.ServeHTTP(w, r)
	})
}

func authorized(r *http.Request, want string) bool {
	if want == "" {
		return false
	}
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return false
	}
	scheme, token, ok := strings.Cut(values[0], " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || len(token) > 128 {
		return false
	}
	gotHash, wantHash := sha256.Sum256([]byte(token)), sha256.Sum256([]byte(want))
	return subtle.ConstantTimeCompare(gotHash[:], wantHash[:]) == 1
}

// Start binds the private listener only when explicitly enabled. Disabled
// metrics do not allocate collectors or start a goroutine.
func Start(address string, currentToken func() string) (*Metrics, func(), error) {
	if address == "" {
		return nil, func() {}, nil
	}
	if err := ValidateBind(address); err != nil {
		return nil, nil, err
	}
	token := currentToken()
	if token == "" {
		return nil, nil, errors.New("a dedicated bearer token is required when metrics are enabled")
	}
	if err := ValidateToken(token); err != nil {
		return nil, nil, err
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return nil, nil, err
	}
	m := newMetrics()
	server := &http.Server{Handler: m.handler(currentToken), ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			log.Print("versionlab: Prometheus metrics listener stopped unexpectedly")
		}
	}()
	return m, func() {
		_ = server.Close()
		_ = listener.Close() // Also closes the listener if Serve has not registered it.
		<-done
	}, nil
}
