package mirrorbridge

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"
)

var ErrPublicMirror = errors.New("mirror requires a public HTTPS address or an exact origin in Trusted private Git mirror origins")

// Go's GlobalUnicast also matches private and special-use ranges. Keep
// repository-managed connections away from these and IPv6 translation ranges.
var nonPublicMirrorRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), // Azure platform virtual IP
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}
var mirrorCGNAT = netip.MustParsePrefix("100.64.0.0/10")
var globalIPv6 = netip.MustParsePrefix("2000::/3")
var disabledPrivateAddresses = map[netip.Addr]bool{
	netip.MustParseAddr("100.100.100.200"): true, // Alibaba Cloud
	netip.MustParseAddr("fd00:ec2::254"):   true, // Amazon EC2
	netip.MustParseAddr("fd20:ce::254"):    true, // Google Compute/GKE
}

func isPublicMirrorIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback() ||
		ip.Is6() && !globalIPv6.Contains(ip) {
		return false
	}
	for _, blocked := range nonPublicMirrorRanges {
		if blocked.Contains(ip) {
			return false
		}
	}
	return true
}

// Only explicit private origins may dial private LAN, ULA or Tailscale
// addresses. Never grant access to loopback, link-local or platform metadata.
func isMirrorIPAllowed(ip netip.Addr, trustPrivate bool) bool {
	ip = ip.Unmap()
	if isPublicMirrorIP(ip) {
		return true
	}
	return trustPrivate && (ip.IsPrivate() || mirrorCGNAT.Contains(ip)) && !disabledPrivateAddresses[ip]
}

// ValidateMirrorHTTPSHost checks literal addresses during setup without making a
// network request. DNS addresses must be checked again at connection time.
func ValidateMirrorHTTPSHost(host string, trustPrivate bool) error {
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() == "" && isMirrorIPAllowed(ip, trustPrivate) {
			return nil
		}
		return ErrPublicMirror
	}
	host = strings.ToLower(host)
	_, suffix, dotted := strings.Cut(host, ".")
	suffix = suffix[strings.LastIndexByte(suffix, '.')+1:]
	if !dotted || suffix == "" || suffix == "localhost" || strings.HasPrefix(suffix, "0x") ||
		strings.Trim(suffix, "0123456789") == "" {
		return ErrPublicMirror
	}
	return nil
}

type mirrorResolver func(context.Context, string, string) ([]netip.Addr, error)

func mirrorAddresses(ctx context.Context, host string, trustPrivate bool, resolve mirrorResolver) ([]netip.Addr, error) {
	if err := ValidateMirrorHTTPSHost(host, trustPrivate); err != nil {
		return nil, err
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{ip.Unmap()}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	// A final dot makes this an absolute query (no DNS search suffixes).
	addresses, err := resolve(ctx, "ip", strings.ToLower(host)+".")
	if err != nil || len(addresses) == 0 {
		return nil, ErrGitDNS
	}
	if len(addresses) > 64 {
		return nil, ErrGitRemoteTransfer
	}
	for i, ip := range addresses {
		if ip.Zone() != "" || !isMirrorIPAllowed(ip, trustPrivate) {
			return nil, ErrPublicMirror
		}
		addresses[i] = ip.Unmap()
	}
	return addresses, nil
}

func dialManagedMirror(ctx context.Context, network, addr string, resolve mirrorResolver,
	trustPrivate func(address string) bool,
	dial func(context.Context, string, string) (net.Conn, error),
) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, ErrPublicMirror
	}
	allowPrivate := trustPrivate != nil && trustPrivate(addr)
	ips, err := mirrorAddresses(ctx, host, allowPrivate, resolve)
	if err != nil {
		return nil, err
	}
	// Pass only the validated numeric address to the transport, while the TLS
	// layer still verifies and sends SNI for the original HTTPS hostname.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for _, ip := range ips {
		// Read the live policy immediately before connecting as DNS lookup
		// may have taken time and an administrator could have revoked it.
		if !isMirrorIPAllowed(ip, trustPrivate != nil && trustPrivate(addr)) {
			return nil, ErrPublicMirror
		}
		conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, ErrGitRemoteTransfer
}

// PublicHTTPSDialContext resolves and pins a public destination per connection.
// It never enables the mirror-specific optional private destination policy.
func PublicHTTPSDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return dialManagedMirror(ctx, network, address, net.DefaultResolver.LookupNetIP, nil, (&net.Dialer{}).DialContext)
}
