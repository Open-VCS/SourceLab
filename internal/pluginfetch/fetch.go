// Package pluginfetch handles explicit, bounded ingestion of a signed catalog
// envelope. It never loads plugin code, follows feeds or runs in browse paths.
package pluginfetch

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
)

var (
	ErrURL      = errors.New("use a direct public HTTPS package URL on port 443, without credentials, query or fragment")
	ErrFetch    = errors.New("could not retrieve the signed package from that URL")
	ErrBusy     = errors.New("remote package import is busy; try again")
	publicSlots = make(chan struct{}, 4)
)

type Fetcher func(context.Context, string) (plugincatalog.Envelope, error)

var fetchPublic = withTransport(&http.Transport{
	DialContext:            mirrorbridge.PublicHTTPSDialContext,
	DisableCompression:     true,
	DisableKeepAlives:      true,
	TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
	TLSHandshakeTimeout:    4 * time.Second,
	ResponseHeaderTimeout:  5 * time.Second,
	MaxResponseHeaderBytes: 16 << 10,
	// Proxy remains nil: never use proxy credentials or environment proxy
	// settings. Only the previously validated public IP may be dialed.
})

func FetchPublic(ctx context.Context, raw string) (plugincatalog.Envelope, error) {
	select {
	case publicSlots <- struct{}{}:
		defer func() { <-publicSlots }()
	default:
		return plugincatalog.Envelope{}, ErrBusy
	}
	return fetchPublic(ctx, raw)
}

func ValidateURL(raw string) (string, error) {
	verified, err := repositoryhook.ValidateURL(raw)
	if err != nil {
		return "", ErrURL
	}
	return verified, nil
}

// withTransport exists as a test seam for disposable receivers; the
// production fetcher follows only the public DNS/IP and TLS rules above.
func withTransport(transport http.RoundTripper) Fetcher {
	client := &http.Client{
		Timeout: 10 * time.Second, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return func(ctx context.Context, raw string) (plugincatalog.Envelope, error) {
		u, err := ValidateURL(raw)
		if err != nil {
			return plugincatalog.Envelope{}, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return plugincatalog.Envelope{}, ErrURL
		}
		req.Header.Set("Accept", "application/json, text/plain;q=0.9")
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("User-Agent", "VersionLab-Preview-Catalog/1")
		resp, err := client.Do(req)
		if err != nil {
			if errors.Is(err, mirrorbridge.ErrPublicMirror) {
				return plugincatalog.Envelope{}, ErrURL
			}
			return plugincatalog.Envelope{}, ErrFetch
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK ||
			(resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
			return plugincatalog.Envelope{}, ErrFetch
		}
		if resp.ContentLength > plugincatalog.MaxEnvelope {
			return plugincatalog.Envelope{}, plugincatalog.ErrInvalid
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, plugincatalog.MaxEnvelope+1))
		if err != nil {
			return plugincatalog.Envelope{}, ErrFetch
		}
		if len(data) > plugincatalog.MaxEnvelope {
			return plugincatalog.Envelope{}, plugincatalog.ErrInvalid
		}
		var envelope plugincatalog.Envelope
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if dec.Decode(&envelope) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
			return plugincatalog.Envelope{}, plugincatalog.ErrInvalid
		}
		return envelope, nil
	}
}
