package mirrorbridge

import (
	"errors"
	"strings"
)

var (
	ErrGitDNS          = errors.New("could not resolve Git HTTPS host")
	ErrGitTLS          = errors.New("could not verify Git HTTPS certificate")
	ErrGitHTTPRejected = errors.New("Git HTTPS request was rejected")
)

// gitHTTPSDiagnostic keeps a bounded amount of child stderr in memory only.
// The child runs with LC_ALL=C. No response text, URL, or credential ever
// leaves this classifier; unknown output maps to a constant generic error.
type gitHTTPSDiagnostic struct {
	output []byte
}

func (d *gitHTTPSDiagnostic) Write(p []byte) (int, error) {
	if room := 16<<10 - len(d.output); room > 0 {
		d.output = append(d.output, p[:min(room, len(p))]...)
	}
	return len(p), nil
}

func (d *gitHTTPSDiagnostic) failure() error {
	for line := range strings.SplitSeq(string(d.output), "\n") {
		if !strings.HasPrefix(line, "fatal: ") {
			continue
		}
		switch {
		case strings.Contains(line, "Could not resolve host:"):
			return ErrGitDNS
		case strings.Contains(line, "SSL certificate problem:"),
			strings.Contains(line, "server certificate verification failed"),
			strings.Contains(line, "SSL: no alternative certificate subject name"):
			return ErrGitTLS
		case strings.Contains(line, "The requested URL returned error: 401"),
			strings.Contains(line, "The requested URL returned error: 403"),
			strings.Contains(line, "Authentication failed for "),
			strings.Contains(line, "could not read Username for "),
			strings.Contains(line, "could not read Password for "):
			return ErrGitHTTPRejected
		}
	}
	return ErrGitRemoteTransfer
}
