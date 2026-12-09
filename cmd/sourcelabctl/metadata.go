package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repometadata"
	"golang.org/x/term"
)

func metadataOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") ||
		(u.Path != "" && u.Path != "/") {
		return "", fmt.Errorf("%w: provide the SourceLab HTTPS origin without a path or credentials", errUsage)
	}
	return u.Scheme + "://" + u.Host, nil
}

func cmdMetadata(ctx context.Context, args []string, stdin *os.File, stdout, stderr io.Writer) error {
	if len(args) != 2 || !repometadata.IsID(args[1]) {
		return fmt.Errorf("%w: metadata requires the HTTPS origin and exact repository UUID", errUsage)
	}
	origin, err := metadataOrigin(args[0])
	if err != nil {
		return err
	}
	var token string
	if term.IsTerminal(int(stdin.Fd())) {
		token, err = readPassword("Repository metadata token: ", stdin, stderr)
	} else {
		limited, readErr := io.ReadAll(io.LimitReader(stdin, 257))
		if readErr != nil || len(limited) > 256 {
			return errors.New("could not read a bounded metadata token from stdin")
		}
		token = strings.TrimSpace(string(limited))
	}
	if err != nil {
		return errors.New("could not read the metadata token from the terminal")
	}
	if _, ok := repometadata.Parse(token); !ok {
		return errors.New("expected a repository metadata token")
	}
	m, err := fetchMetadata(ctx, metadataHTTPClient(), origin, args[1], token)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(m)
}

func metadataHTTPClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 16 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func fetchMetadata(ctx context.Context, client *http.Client, origin, repo, token string) (repometadata.Metadata, error) {
	var m repometadata.Metadata
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+repometadata.Path(repo), nil)
	if err != nil {
		return m, errors.New("invalid SourceLab metadata URL")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return m, errors.New("could not reach the SourceLab metadata endpoint over TLS")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return m, fmt.Errorf("SourceLab metadata request returned HTTP %d", res.StatusCode)
	}
	const bound = 64 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, bound+1))
	if err != nil || len(data) > bound || json.Unmarshal(data, &m) != nil || m.ID != repo || m.Owner == "" || m.Slug == "" {
		return repometadata.Metadata{}, errors.New("invalid or mismatched SourceLab metadata response")
	}
	return m, nil
}
