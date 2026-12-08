// Package clientip interprets the peer on the login request boundary.
package clientip

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

const maxTrust = 16

// TrustedProxies accepts only exact, explicitly configured IPs; a subnet
// mistakenly includes unrelated clients that could forge a chain.
func TrustedProxies(values []string) (map[netip.Addr]struct{}, error) {
	if len(values) > maxTrust {
		return nil, errors.New("at most 16 trusted proxy addresses are supported")
	}
	proxies := make(map[netip.Addr]struct{}, len(values))
	for _, value := range values {
		ip, err := netip.ParseAddr(value)
		if err != nil || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			return nil, errors.New("trusted proxies require literal unicast IP addresses, without ports or CIDR ranges")
		}
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() {
			return nil, errors.New("trusted proxies require literal unicast IP addresses, without ports or CIDR ranges")
		}
		if _, exists := proxies[ip]; exists {
			return nil, errors.New("duplicate trusted proxy address")
		}
		proxies[ip] = struct{}{}
	}
	return proxies, nil
}

func LoginKey(r *http.Request, proxies map[netip.Addr]struct{}) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return "unknown"
	}
	peer = peer.WithZone("").Unmap()
	ip := forwardedClient(r, peer, proxies)
	if ip.Is6() {
		return netip.PrefixFrom(ip, 64).Masked().String()
	}
	return ip.String()
}

func forwardedClient(r *http.Request, peer netip.Addr, proxies map[netip.Addr]struct{}) netip.Addr {
	if _, trusted := proxies[peer]; !trusted {
		return peer
	}
	forwarded := r.Header.Values("X-Forwarded-For")
	if len(forwarded) != 1 || len(forwarded[0]) > 1024 || strings.Count(forwarded[0], ",") >= maxTrust {
		return peer
	}
	// Stop at the first non-trusted hop from the right. Anything to its
	// left was sourced by that hop, not by a proxy we have configured.
	hops := strings.Split(forwarded[0], ",")
	for i := len(hops) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil || ip.Zone() != "" {
			return peer
		}
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() {
			return peer
		}
		if _, trusted := proxies[ip]; !trusted {
			return ip
		}
	}
	return peer
}
