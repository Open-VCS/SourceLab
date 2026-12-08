package clientip

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginKeyUsesOnlyTrustedProxyHops(t *testing.T) {
	trusted, err := TrustedProxies([]string{"192.0.2.10", "192.0.2.11"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		peer      string
		forwarded []string
		want      string
	}{
		{"192.0.2.12:123", []string{"198.51.100.1"}, "192.0.2.12"},
		{"192.0.2.10:123", []string{"198.51.100.2, 198.51.100.1, 192.0.2.11"}, "198.51.100.1"},
		{"192.0.2.10:123", []string{"198.51.100.2, 0.0.0.0, 192.0.2.11"}, "192.0.2.10"},
		{"192.0.2.10:123", []string{"198.51.100.2, broken"}, "192.0.2.10"},
		{"192.0.2.10:123", []string{"198.51.100.2", "198.51.100.3"}, "192.0.2.10"},
		{"192.0.2.10:123", []string{strings.Repeat("198.51.100.3,", 16) + "192.0.2.11"}, "192.0.2.10"},
		{"192.0.2.10:123", []string{"192.0.2.11"}, "192.0.2.10"},
		{"[2001:db8:2:3::a]:123", nil, "2001:db8:2:3::/64"},
		{"[2001:db8:2:3::b]:456", nil, "2001:db8:2:3::/64"},
		{"[::ffff:192.0.2.12]:999", nil, "192.0.2.12"},
		{"not-a-peer", []string{"198.51.100.1"}, "unknown"},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = tc.peer
		for _, line := range tc.forwarded {
			r.Header.Add("X-Forwarded-For", line)
		}
		r.Header.Set("Forwarded", "for=203.0.113.1")
		r.Header.Set("X-Real-IP", "203.0.113.2")
		if got := LoginKey(r, trusted); got != tc.want {
			t.Errorf("%s %v: got %s; want %s", tc.peer, tc.forwarded, got, tc.want)
		}
	}
}

func TestRejectBroadOrAmbiguousTrustedProxySettings(t *testing.T) {
	for _, values := range [][]string{
		{"192.0.2.1/24"}, {"0.0.0.0"}, {"::ffff:0.0.0.0"}, {"::"}, {"224.0.0.1"}, {"internal-proxy.test"},
		{"127.0.0.1:8080"}, {"fe80::1%lo"}, {"192.0.2.1", "::ffff:192.0.2.1"}, make([]string, 17),
	} {
		if _, err := TrustedProxies(values); err == nil {
			t.Errorf("accepted %v", values)
		}
	}
}
