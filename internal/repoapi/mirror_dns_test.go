package repoapi

import (
	"context"
	"net"
	"net/netip"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
)

func TestLegacyMirrorReportsWhichDNSLookupFailed(t *testing.T) {
	p := mirrorconfig.Peer{Kind: "git", URL: "https://forge.example.test/repo.git", LFSAllowedOrigins: []string{"https://storage.example.test"}}
	for host, want := range map[string]error{"forge.example.test": mirrorbridge.ErrGitDNS, "storage.example.test": mirrorbridge.ErrLFSDNS} {
		t.Run(host, func(t *testing.T) {
			err := checkLegacyManagedDNSWithResolver(t.Context(), p, func(_ context.Context, _, query string) ([]netip.Addr, error) {
				if query == host {
					return nil, &net.DNSError{Name: "private-resolver-detail.test", Err: "resolver fixture"}
				}
				return []netip.Addr{netip.MustParseAddr("1.1.1.1")}, nil
			})
			if err != want {
				t.Fatalf("wrong or unsafe diagnostic: %v", err)
			}
		})
	}
}
