package mirrorbridge

import (
	"context"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestStockGitUsesOriginConfinedHTTPSProxy(t *testing.T) {
	ctx := t.Context()
	// Ambient process preferences must not bypass the per-job CONNECT guard.
	t.Setenv("NO_PROXY", "*")
	t.Setenv("no_proxy", "*")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "http.proxy")
	t.Setenv("GIT_CONFIG_VALUE_0", "")
	f := newGitHTTPFixture(t)
	source := mirrorGitWorkspace(t)
	first := remoteTestCandidate(t, source, "", "first")
	if err := f.remote.Publish(ctx, source, "", first.Revision); err != nil {
		t.Fatal(err)
	}
	fixtureURL, err := url.Parse(f.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.server.Certificate().VerifyHostname("example.com"); err != nil {
		t.Fatal(err)
	}
	r := f.remote
	const allowed = "example.com:443"
	r.URL, r.AllowedOrigin, r.GuardOutbound = "https://"+allowed+"/mirror.git", "https://"+allowed, true
	ep, err := r.endpoint(ctx, source)
	if err != nil {
		t.Fatal(err)
	}
	var connects atomic.Int32
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != allowed {
			t.Errorf("Git requested unexpected origin %q", addr)
		}
		connects.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, fixtureURL.Host)
	}
	staging := mirrorGitWorkspace(t)
	out, err := r.runWithGuardedDial(ctx, staging, ep, dial, "ls-remote", "--refs", "--heads", "--", ep.url, ep.ref)
	if err != nil || !strings.Contains(string(out), first.Revision+"\t"+ep.ref) || connects.Load() != 1 {
		t.Fatalf("stock Git did not read pinned TLS fixture: %q %v %d", out, err, connects.Load())
	}
	out, err = r.runWithGuardedDial(ctx, staging, ep, dial, "fetch", "--depth=1", "--no-tags", "--", ep.url, ep.ref+":refs/heads/fixture")
	if err != nil || localGit(t, staging, "rev-parse", "refs/heads/fixture") != first.Revision {
		t.Fatalf("stock Git could not fetch through exact-origin TLS tunnel: %q %v", out, err)
	}
	next := remoteTestCandidate(t, staging, first.Revision, "second")
	out, err = r.runWithGuardedDial(ctx, staging, ep, dial, "push", "--", ep.url, next.Revision+":"+ep.ref)
	if err != nil || localGit(t, f.bare, "rev-parse", ep.ref) != next.Revision {
		t.Fatalf("stock Git could not push through exact-origin TLS tunnel: %q %v", out, err)
	}
}
