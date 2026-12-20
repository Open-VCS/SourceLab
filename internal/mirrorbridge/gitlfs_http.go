package mirrorbridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const lfsMedia = "application/vnd.git-lfs+json"

var (
	ErrLFSRemote = errors.New("Git LFS transfer failed")
	ErrLFSDNS    = errors.New("could not resolve a Git LFS host")
)
var ErrLFSOrigin = errors.New("Git LFS action used an unapproved HTTPS origin")
var ErrLFSIntegrity = errors.New("Git LFS object length or SHA-256 does not match its pointer")

// LFSOriginPhase identifies which request an HTTPS origin policy rejected.
// It never contains a hostname, URL, signed query, or request header.
type LFSOriginPhase string

const (
	LFSEndpointOrigin LFSOriginPhase = "endpoint"
	LFSDownloadOrigin LFSOriginPhase = "download"
	LFSUploadOrigin   LFSOriginPhase = "upload"
	LFSVerifyOrigin   LFSOriginPhase = "verify"
)

func (p LFSOriginPhase) Error() string { return ErrLFSOrigin.Error() }

func (p LFSOriginPhase) Unwrap() error { return ErrLFSOrigin }

func lfsOriginPhase(err error, phase LFSOriginPhase) error {
	if errors.Is(err, ErrLFSOrigin) {
		return phase
	}
	return err
}

type lfsHTTP struct {
	client                                *http.Client
	base                                  *url.URL
	gitOrigin, username, password, branch string
	origins                               map[string]bool
	githubVerifyRepo                      string
}

type idleConn struct{ net.Conn }

func (c idleConn) Read(p []byte) (int, error) {
	if err := c.SetReadDeadline(time.Now().Add(90 * time.Second)); err != nil {
		return 0, err
	}
	return c.Conn.Read(p)
}
func (c idleConn) Write(p []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(90 * time.Second)); err != nil {
		return 0, err
	}
	return c.Conn.Write(p)
}

func newLFSHTTP(r GitHTTPSRemote, ep gitEndpoint) (*lfsHTTP, error) {
	gitURL, err := httpsURL(ep.url)
	if err != nil {
		return nil, LFSEndpointOrigin
	}
	gitOrigin := origin(gitURL)
	approved := map[string]bool{gitOrigin: true}
	var githubVerifyRepo string
	if r.LFSURL == "" {
		// Provider defaults apply only to the exact hosted Git origin and its
		// standard Batch endpoint. These are object action origins, not
		// additional origins for the Git credential or arbitrary redirects.
		switch gitOrigin {
		case "github.com:443":
			approved["github-cloud.githubusercontent.com:443"] = true
			approved["github-cloud.s3.amazonaws.com:443"] = true
			// GitHub also sends signed verification to a separate service.
			// Keep that host out of the general object storage allowlist.
			repo := strings.TrimSuffix(strings.TrimSuffix(gitURL.Path, "/"), ".git")
			parts := strings.Split(strings.TrimPrefix(repo, "/"), "/")
			if len(parts) == 2 && parts[0] != "" && parts[0] != "." && parts[0] != ".." && parts[1] != "" && parts[1] != "." && parts[1] != ".." {
				githubVerifyRepo = repo
			}

		case "bitbucket.org:443":
			approved["media-api.atlassian.io:443"] = true
		}
	}
	for _, raw := range r.LFSAllowedOrigins {
		u, err := httpsURL(raw)
		if err != nil || u.Path != "" && u.Path != "/" {
			return nil, LFSEndpointOrigin
		}
		approved[origin(u)] = true
	}
	baseURL := r.LFSURL
	if baseURL == "" {
		baseURL = strings.TrimSuffix(ep.url, "/") + "/info/lfs"
	}
	base, err := httpsURL(baseURL)
	if err != nil || !approved[origin(base)] || base.Path == "" || base.Path == "/" {
		return nil, LFSEndpointOrigin
	}
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			var conn net.Conn
			var err error
			if r.GuardOutbound {
				conn, err = dialManagedMirror(ctx, network, address, net.DefaultResolver.LookupNetIP, r.TrustPrivate, dialer.DialContext)
			} else {
				conn, err = dialer.DialContext(ctx, network, address)
			}
			if err != nil {
				return nil, err
			}
			return idleConn{conn}, nil
		},
		// No environment proxy or implicit redirect; presigned cross-origin
		// destinations must be separately operator-approved.
		DisableCompression: true, TLSHandshakeTimeout: 15 * time.Second,
		ResponseHeaderTimeout: 45 * time.Second, ExpectContinueTimeout: time.Second,
		IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 2,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	if r.CAFile != "" {
		pem, err := os.ReadFile(r.CAFile)
		if err != nil {
			return nil, ErrLFSRemote
		}
		roots, err := x509.SystemCertPool()
		if err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(pem) {
			return nil, ErrLFSRemote
		}
		transport.TLSClientConfig.RootCAs = roots
	}
	return &lfsHTTP{
		client: &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		base:   base, gitOrigin: gitOrigin, username: r.Username, password: r.Password, branch: ep.ref, origins: approved, githubVerifyRepo: githubVerifyRepo,
	}, nil
}

func (h *lfsHTTP) close() { h.client.CloseIdleConnections() }

type lfsAction struct {
	Href   string            `json:"href"`
	Header map[string]string `json:"header"`
}
type lfsObject struct {
	OID           string               `json:"oid"`
	Size          *int64               `json:"size"`
	Authenticated bool                 `json:"authenticated"`
	Actions       map[string]lfsAction `json:"actions"`
	Error         *struct{ Code int }  `json:"error"`
}

func (h *lfsHTTP) do(req *http.Request) (*http.Response, error) {
	resp, err := h.client.Do(req)
	if err != nil {
		if req.Context().Err() != nil {
			return nil, req.Context().Err()
		}
		if errors.Is(err, ErrPublicMirror) {
			return nil, ErrPublicMirror
		}
		var dns *net.DNSError
		if errors.Is(err, ErrGitDNS) || errors.As(err, &dns) {
			return nil, ErrLFSDNS
		}
		return nil, ErrLFSRemote
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, ErrLFSRemote
	}
	return resp, nil
}

func (h *lfsHTTP) batch(ctx context.Context, mode string, p LFSPointer) (lfsObject, error) {
	if !validRevision(p.OID, 64) || p.Size < 0 {
		return lfsObject{}, ErrLFSIntegrity
	}
	u := *h.base
	u.Path = strings.TrimSuffix(u.Path, "/") + "/objects/batch"
	input := map[string]any{"operation": mode, "transfers": []string{"basic"}, "hash_algo": "sha256",
		"ref": map[string]string{"name": h.branch}, "objects": []map[string]any{{"oid": p.OID, "size": p.Size}}}
	body, _ := json.Marshal(input)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return lfsObject{}, ErrLFSRemote
	}
	req.Header.Set("Accept", lfsMedia)
	req.Header.Set("Content-Type", lfsMedia)
	// A separate approved LFS control endpoint is treated as anonymous.
	// Never copy the Git credential to another logical origin.
	if h.username != "" && origin(&u) == h.gitOrigin {
		req.SetBasicAuth(h.username, h.password)
	}
	resp, err := h.do(req)
	if err != nil {
		return lfsObject{}, err
	}
	defer resp.Body.Close()
	var decoded struct {
		Transfer string      `json:"transfer"`
		HashAlgo string      `json:"hash_algo"`
		Objects  []lfsObject `json:"objects"`
	}
	const maxBatchReply = 1 << 20 // metadata for one object, not object bytes
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBatchReply+1))
	if err != nil || len(data) > maxBatchReply || json.Unmarshal(data, &decoded) != nil {
		return lfsObject{}, ErrLFSRemote
	}

	if len(decoded.Objects) != 1 || decoded.Transfer != "" && decoded.Transfer != "basic" || decoded.HashAlgo != "" && decoded.HashAlgo != "sha256" {
		return lfsObject{}, ErrLFSRemote
	}
	obj := decoded.Objects[0]
	if obj.Error != nil || obj.OID != p.OID || obj.Size == nil || *obj.Size != p.Size {
		return lfsObject{}, ErrLFSRemote
	}
	return obj, nil
}

func (h *lfsHTTP) action(ctx context.Context, method string, action lfsAction, authenticated bool, body io.Reader, n int64, verifyObject string) (*http.Response, error) {
	u, err := url.Parse(action.Href)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Opaque != "" || u.Fragment != "" || len(action.Href) > 16384 ||
		strings.ContainsAny(u.Path, "\\\r\n\x00") {
		return nil, ErrLFSOrigin
	}
	host, err := httpsURL("https://" + u.Host)
	if err != nil {
		return nil, ErrLFSOrigin
	}
	githubVerifyOnly := !h.origins[origin(host)]
	if githubVerifyOnly && !h.githubVerifyAction(u, host, method, verifyObject) {
		return nil, ErrLFSOrigin
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, ErrLFSRemote
	}
	for name, value := range action.Header {
		switch strings.ToLower(name) {
		case "host", "connection", "proxy-authorization", "transfer-encoding", "content-length", "trailer", "upgrade", "accept-encoding", "te", "proxy-connection", "keep-alive":
			return nil, ErrLFSRemote
		}
		if strings.ContainsAny(name+value, "\r\n\x00") {
			return nil, ErrLFSRemote
		}
		req.Header.Set(name, value)
	}
	if githubVerifyOnly && strings.TrimSpace(req.Header.Get("Authorization")) == "" {
		return nil, ErrLFSOrigin
	}
	if body != nil {
		req.ContentLength = n
		if n == 0 {
			req.Body = http.NoBody
		}
	}
	if method == http.MethodPut && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	if method == http.MethodPost {
		req.Header.Set("Content-Type", lfsMedia)
		req.Header.Set("Accept", lfsMedia)
	}
	// Origin pinning does not authorize sending credentials to arbitrary
	// same-origin URL paths. Fallback Basic is only for the Batch base path.
	if !authenticated && h.username != "" && origin(host) == h.gitOrigin && origin(host) == origin(h.base) &&
		strings.HasPrefix(u.EscapedPath(), strings.TrimSuffix(h.base.EscapedPath(), "/")+"/") && req.Header.Get("Authorization") == "" {
		req.SetBasicAuth(h.username, h.password)
	}
	return h.do(req)
}

func (h *lfsHTTP) githubVerifyAction(u, host *url.URL, method, oid string) bool {
	if h.githubVerifyRepo == "" || method != http.MethodPost || origin(host) != "lfs.github.com:443" || !validRevision(oid, 64) {
		return false
	}
	// Approve only verification of the uploaded object in this GitHub
	// repository. This is never a Batch, upload, or download origin.
	return strings.EqualFold(u.EscapedPath(), h.githubVerifyRepo+"/objects/"+oid+"/verify")
}

func (h *lfsHTTP) download(ctx context.Context, p LFSPointer, out io.Writer) error {
	obj, err := h.batch(ctx, "download", p)
	if err != nil {
		return err
	}
	action, ok := obj.Actions["download"]
	if !ok {
		return ErrLFSRemote
	}
	resp, err := h.action(ctx, http.MethodGet, action, obj.Authenticated, nil, 0, "")
	if err != nil {
		return lfsOriginPhase(err, LFSDownloadOrigin)
	}
	defer resp.Body.Close()
	if (resp.ContentLength >= 0 && resp.ContentLength != p.Size) || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		return ErrLFSIntegrity
	}
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(out, hash), resp.Body, p.Size); err != nil {
		return ErrLFSIntegrity
	}
	var extra [1]byte
	if n, err := io.ReadFull(resp.Body, extra[:]); n != 0 || err != io.EOF || hex.EncodeToString(hash.Sum(nil)) != p.OID {
		return ErrLFSIntegrity
	}
	return nil
}

func (h *lfsHTTP) upload(ctx context.Context, p LFSPointer, file File) error {
	if file.ByteSize() != p.Size {
		return ErrLFSIntegrity
	}
	obj, err := h.batch(ctx, "upload", p)
	if err != nil {
		return err
	}
	if upload, ok := obj.Actions["upload"]; ok {
		in, err := file.Open()
		if err != nil {
			return err
		}
		defer in.Close()
		hash := sha256.New()
		resp, err := h.action(ctx, http.MethodPut, upload, obj.Authenticated, io.TeeReader(in, hash), p.Size, "")
		if err != nil {
			return lfsOriginPhase(err, LFSUploadOrigin)
		}
		_ = resp.Body.Close()
		if hex.EncodeToString(hash.Sum(nil)) != p.OID {
			return ErrLFSIntegrity
		}
	} else if len(obj.Actions) > 0 {
		return ErrLFSRemote
	}
	if verify, ok := obj.Actions["verify"]; ok {
		payload, _ := json.Marshal(map[string]any{"oid": p.OID, "size": p.Size})
		resp, err := h.action(ctx, http.MethodPost, verify, obj.Authenticated, bytes.NewReader(payload), int64(len(payload)), p.OID)
		if err != nil {
			return lfsOriginPhase(err, LFSVerifyOrigin)
		}
		_ = resp.Body.Close()
	}
	return nil
}
