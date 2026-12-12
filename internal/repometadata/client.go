package repometadata

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func ParseOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") ||
		(u.Path != "" && u.Path != "/") {
		return "", errors.New("provide the VersionLab HTTPS origin without a path or credentials")
	}
	return u.Scheme + "://" + u.Host, nil
}

func NewHTTPClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
			TLSHandshakeTimeout: 5 * time.Second, MaxResponseHeaderBytes: 16 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func Fetch(ctx context.Context, client *http.Client, origin, repo, token string) (Metadata, error) {
	var m Metadata
	origin, err := ParseOrigin(origin)
	if err != nil {
		return m, err
	}
	if _, ok := Parse(token); !ok || !IsID(repo) {
		return m, errors.New("expected an exact repository UUID and a repository metadata token")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+Path(repo), nil)
	if err != nil {
		return m, errors.New("invalid VersionLab metadata URL")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return m, errors.New("could not reach the VersionLab metadata endpoint over TLS")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return m, fmt.Errorf("VersionLab metadata request returned HTTP %d", res.StatusCode)
	}
	const bound = 64 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, bound+1))
	if err != nil || len(data) > bound || json.Unmarshal(data, &m) != nil || m.ID != repo || m.Owner == "" || m.Slug == "" {
		return Metadata{}, errors.New("invalid or mismatched VersionLab metadata response")
	}
	// Never serialize a credential echoed accidentally in a successful
	// response, including if it was JSON-escaped.
	for _, field := range []string{m.Owner, m.Slug, m.Description, m.Visibility, m.LoreRepositoryID, m.LoreRemoteURL, m.CreatedAt} {
		if strings.Contains(field, token) {
			return Metadata{}, errors.New("unexpected credential material in VersionLab metadata response")
		}
	}
	return m, nil
}
