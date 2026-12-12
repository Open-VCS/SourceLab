package pluginfetch

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicPreviewFetchNeedsDirectBoundedHTTPS(t *testing.T) {
	const public = "https://publisher.example.test"
	var calls atomic.Int32
	receiver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.Header.Get("Cookie") != "" ||
			r.Header.Get("Authorization") != "" || r.Header.Get("Proxy-Authorization") != "" ||
			r.Header.Get("Referer") != "" || r.Header.Get("Accept-Encoding") != "identity" {
			t.Error("expected a credential-free direct GET")
		}
		switch r.URL.Path {
		case "/package.json":
			_, _ = fmt.Fprint(w, `{"public_key":"fixture","manifest":"exact-bytes","signature":"fixture-sig"}`)
		case "/redirect":
			http.Redirect(w, r, "https://elsewhere.example.test/other", http.StatusFound)
		case "/long":
			// No Content-Length: the streaming read must enforce the bound.
			w.(http.Flusher).Flush()
			_, _ = fmt.Fprint(w, strings.Repeat(" ", plugincatalog.MaxEnvelope+1))
		case "/declared-long":
			w.Header().Set("Content-Length", fmt.Sprint(plugincatalog.MaxEnvelope+1))
			w.WriteHeader(200)
		case "/compressed":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = fmt.Fprint(w, `{}`)
		case "/extra":
			_, _ = fmt.Fprint(w, `{} {}`)
		case "/unknown":
			_, _ = fmt.Fprint(w, `{"script":"not data-only"}`)
		default:
			t.Errorf("unexpected destination: %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer receiver.Close()
	local, err := url.Parse(receiver.URL)
	if err != nil {
		t.Fatal(err)
	}
	fetch := withTransport(fixtureTransport(func(in *http.Request) (*http.Response, error) {
		if in.URL.Scheme != "https" || in.URL.Host != "publisher.example.test" {
			t.Error("unexpected destination after validation")
		}
		// Test-only injection: public example URL is never dialed.
		r := in.Clone(in.Context())
		r.URL.Scheme, r.URL.Host = local.Scheme, local.Host
		return receiver.Client().Transport.RoundTrip(r)
	}))

	fetched, err := fetch(t.Context(), public+"/package.json")
	if err != nil || fetched.Manifest != "exact-bytes" || fetched.Signature != "fixture-sig" {
		t.Fatalf("bounded TLS fetch failed: %+v %v", fetched, err)
	}
	for _, tc := range []struct {
		path string
		want error
	}{
		{"/redirect", ErrFetch},
		{"/long", plugincatalog.ErrInvalid},
		{"/declared-long", plugincatalog.ErrInvalid},
		{"/compressed", ErrFetch},
		{"/extra", plugincatalog.ErrInvalid},
		{"/unknown", plugincatalog.ErrInvalid},
	} {
		before := calls.Load()
		if _, err := fetch(t.Context(), public+tc.path); !errors.Is(err, tc.want) || calls.Load() != before+1 {
			t.Fatalf("%s error=%v, calls=%d", tc.path, err, calls.Load()-before)
		}
	}
	before := calls.Load()
	for _, invalid := range []string{
		"http://publisher.example.test/pkg.json",
		"https://localhost/pkg.json",
		"https://127.0.0.1/pkg.json",
		"https://192.168.1.1/pkg.json",
		"https://publisher.example.test:8443/pkg.json",
		"https://publisher.example.test/pkg.json?token=test",
		"https://user:secret@publisher.example.test/pkg.json",
		"https://publisher.example.test/pkg.json#other",
	} {
		if _, err := fetch(t.Context(), invalid); !errors.Is(err, ErrURL) {
			t.Fatalf("non-public destination unexpectedly accepted: %v", err)
		}
	}
	if calls.Load() != before {
		t.Fatal("invalid destinations reached the transport")
	}
}
