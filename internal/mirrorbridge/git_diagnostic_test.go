package mirrorbridge

import (
	"errors"
	"strings"
	"testing"
)

func TestGitHTTPSDiagnosticsExposeOnlyFixedMessages(t *testing.T) {
	for _, tc := range []struct {
		msg  string
		want error
	}{
		{"fatal: unable to access 'https://secret.invalid/': Could not resolve host: secret.invalid", ErrGitDNS},
		{"fatal: unable to access 'https://secret.invalid/': server certificate verification failed. CAfile: none", ErrGitTLS},
		{"fatal: unable to access 'https://secret.invalid/': The requested URL returned error: 403", ErrGitHTTPRejected},
		{"fatal: could not read Username for 'https://secret.invalid/'", ErrGitHTTPRejected},
		{"remote: fatal: Could not resolve host: secret.invalid", ErrGitRemoteTransfer},
		{"fatal: unexpected private detail: secret.invalid", ErrGitRemoteTransfer},
	} {
		var d gitHTTPSDiagnostic
		_, _ = d.Write([]byte(tc.msg + "\n"))
		_, _ = d.Write([]byte(strings.Repeat("secret.invalid ", 8192)))
		if got := d.failure(); !errors.Is(got, tc.want) || strings.Contains(got.Error(), "secret.invalid") || len(d.output) > 16<<10 {
			t.Fatalf("incorrect or unsafe diagnostic: %v", got)
		}
	}
}
