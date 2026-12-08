package mirrorbridge

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"testing"
)

func TestPublicMirrorPinsApprovedLookups(t *testing.T) {
	ctx := t.Context()
	var queried []string
	resolver := func(_ context.Context, network, host string) ([]netip.Addr, error) {
		if network != "ip" {
			t.Fatal(network)
		}
		queried = append(queried, host)
		return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("2606:4700:4700::1111")}, nil
	}
	dial := func(_ context.Context, _ string, address string) (net.Conn, error) {
		if address != "1.1.1.1:443" {
			t.Fatalf("LFS transport tried an unpinned address: %s", address)
		}
		local, peer := net.Pipe()
		t.Cleanup(func() { _ = peer.Close() })
		return local, nil
	}
	conn, err := dialManagedMirror(ctx, "tcp", "forge.example.test:443", resolver, nil, dial)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if strings.Join(queried, ",") != "forge.example.test." {
		t.Fatal(queried)
	}
}

func TestPublicMirrorRejectsLocalOrSpecialUseAddresses(t *testing.T) {
	for _, ip := range []string{
		"127.0.0.1", "10.1.2.3", "172.30.1.2", "192.168.2.3", "168.63.129.16", "169.254.169.254",
		"100.64.0.1", "192.0.2.1", "255.255.255.255", "::1", "::ffff:127.0.0.1", "2001:db8::1",
		"fd00::1", "64:ff9b::a00:1", "fe80::1", "2002:a00:1::1",
	} {
		if !errors.Is(ValidateMirrorHTTPSHost(ip, false), ErrPublicMirror) {
			t.Errorf("special-use address accepted: %s", ip)
		}
	}
	resolver := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("192.168.1.1")}, nil
	}
	if _, err := dialManagedMirror(t.Context(), "tcp", "forge.example.test:443", resolver, nil, func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("attempted to dial an unapproved LFS target")
		return nil, errors.New("unexpected dial")
	}); !errors.Is(err, ErrPublicMirror) {
		t.Fatal(err)
	}
}

func TestPrivateMirrorTrustUsesExactTargetAndRevokesLive(t *testing.T) {
	ctx := t.Context()
	var dnsAddress = netip.MustParseAddr("100.101.102.103")
	resolver := func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{dnsAddress}, nil
	}
	const trustedAddress = "git.example.test:443"
	var trust = true
	trusted := func(addr string) bool {
		return trust && addr == trustedAddress
	}
	var attempts int
	dial := func(_ context.Context, _, address string) (net.Conn, error) {
		attempts++
		if address != "100.101.102.103:443" {
			t.Fatalf("connection did not use the resolved private address: %q", address)
		}
		p, q := net.Pipe()
		t.Cleanup(func() { _ = q.Close() })
		return p, nil
	}
	conn, err := dialManagedMirror(ctx, "tcp", trustedAddress, resolver, trusted, dial)
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	for _, addr := range []string{"git.example.test:444", "storage.example.test:443"} {
		if _, err := dialManagedMirror(ctx, "tcp", addr, resolver, trusted, dial); !errors.Is(err, ErrPublicMirror) {
			t.Fatalf("exact-origin trust was reused for %q: %v", addr, err)
		}
	}
	trust = false
	if _, err := dialManagedMirror(ctx, "tcp", trustedAddress, resolver, trusted, dial); !errors.Is(err, ErrPublicMirror) {
		t.Fatalf("private connection used revoked trust: %v", err)
	}
	trust = true
	for _, ip := range []string{"127.0.0.1", "169.254.169.254", "168.63.129.16", "100.100.100.200", "fd00:ec2::254", "fd20:ce::254"} {
		dnsAddress = netip.MustParseAddr(ip)
		if _, err := dialManagedMirror(ctx, "tcp", trustedAddress, resolver, trusted, dial); !errors.Is(err, ErrPublicMirror) {
			t.Fatalf("private trust permitted platform address %s: %v", ip, err)
		}
	}
	if attempts != 1 {
		t.Fatalf("dial attempts after trust checks: %d, expected one", attempts)
	}
}
