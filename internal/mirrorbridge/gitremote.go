package mirrorbridge

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

var (
	ErrGitRemoteConfig      = errors.New("invalid or unapproved Git HTTPS remote")
	ErrGitBranchMissing     = errors.New("configured Git branch does not exist")
	ErrGitRemoteTransfer    = errors.New("Git HTTPS transfer failed")
	ErrGitRemoteConflict    = errors.New("Git branch changed or candidate is not a direct child of the expected tip")
	ErrGitPublishUnverified = errors.New("Git publication could not be confirmed")
)

// GitHTTPSRemote is created from trusted operator configuration, or guarded
// by GuardOutbound for repository-managed destinations. AllowedOrigin is the HTTPS
// origin (scheme, host, and optional port); path-scoped credentials apply only
// to URL. Administrators must also apply their deployment's egress policy.
// CAFile optionally selects an operator-managed trust store, never bypasses TLS.
type GitHTTPSRemote struct {
	URL, AllowedOrigin, Branch string
	Username, Password, CAFile string
	LFSURL                     string
	LFSAllowedOrigins          []string
	GuardOutbound              bool
	// TrustPrivate receives the exact host:port checked at connection time.
	TrustPrivate func(string) bool
}

type gitEndpoint struct{ url, ref string }

var gitPathPart = regexp.MustCompile(`^[A-Za-z0-9_.~-]+$`)
var dnsLabel = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)

func httpsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" ||
		u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.ContainsAny(raw, "#?%\\\r\n\x00") || len(raw) > 2048 {
		return nil, ErrGitRemoteConfig
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		if len(host) > 253 {
			return nil, ErrGitRemoteConfig
		}
		for _, label := range strings.Split(host, ".") {
			if !dnsLabel.MatchString(label) {
				return nil, ErrGitRemoteConfig
			}
		}
	}
	port := u.Port()
	if port == "" {
		if !strings.EqualFold(u.Host, host) && !strings.EqualFold(u.Host, "["+host+"]") {
			return nil, ErrGitRemoteConfig
		}
	} else if n, e := strconv.Atoi(port); e != nil || n < 1 || n > 65535 {
		return nil, ErrGitRemoteConfig
	}
	return u, nil
}
func origin(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	n, _ := strconv.Atoi(port)
	return net.JoinHostPort(host, strconv.Itoa(n))
}
func (r GitHTTPSRemote) endpoint(ctx context.Context, dir string) (gitEndpoint, error) {
	u, err := httpsURL(r.URL)
	if err != nil {
		return gitEndpoint{}, err
	}
	allowed, err := httpsURL(r.AllowedOrigin)
	if err != nil || allowed.Path != "" && allowed.Path != "/" || origin(u) != origin(allowed) {
		return gitEndpoint{}, ErrGitRemoteConfig
	}
	if u.Path == "" || u.Path == "/" || !strings.HasPrefix(u.Path, "/") {
		return gitEndpoint{}, ErrGitRemoteConfig
	}
	for _, segment := range strings.Split(u.Path[1:], "/") {
		if segment == "." || segment == ".." || !gitPathPart.MatchString(segment) {
			return gitEndpoint{}, ErrGitRemoteConfig
		}
	}
	if r.Branch == "" || len(r.Branch) > 200 || strings.HasPrefix(r.Branch, "-") || strings.ContainsFunc(r.Branch, unicode.IsControl) {
		return gitEndpoint{}, ErrGitRemoteConfig
	}
	if len(r.Username) > 1024 || len(r.Password) > 8192 || strings.Contains(r.Username, ":") ||
		strings.ContainsFunc(r.Username, unicode.IsControl) || strings.ContainsFunc(r.Password, unicode.IsControl) ||
		(r.Username == "") != (r.Password == "") || r.CAFile != "" && !filepath.IsAbs(r.CAFile) {
		return gitEndpoint{}, ErrGitRemoteConfig
	}
	ref := "refs/heads/" + r.Branch
	if _, err := git(ctx, dir, "", 128, nil, "check-ref-format", ref); err != nil {
		return gitEndpoint{}, ErrGitRemoteConfig
	}
	// Keep the spelling used by Git/cURL identical to the DNS pin.
	u.Host = strings.ToLower(u.Host)
	return gitEndpoint{u.String(), ref}, nil
}

// InitGitWorkspace initializes an empty private job directory as a bare
// SHA-1 repository. New jobs must allocate their own directory (0700).
func InitGitWorkspace(ctx context.Context, dir string) error {
	if !privateGitDirectory(dir) {
		return errors.New("Git job workspace must be a private directory")
	}
	content, err := os.ReadDir(dir)
	if err != nil || len(content) != 0 {
		return errors.New("Git job workspace must be empty")
	}
	_, err = command(ctx, "git", dir, 10*time.Second, 4096, nil, jobEnv(dir), "init", "--quiet", "--bare", "--template=", "--object-format=sha1", ".")
	return err
}

func privateGitDirectory(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir() && info.Mode().Perm()&0o077 == 0
}

func jobEnv(dir string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "XDG_CONFIG_HOME=" + dir,
		"LC_ALL=C", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "GIT_NO_REPLACE_OBJECTS=1"}
}

func (r GitHTTPSRemote) run(ctx context.Context, dir string, ep gitEndpoint, args ...string) ([]byte, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return r.runWithGuardedDial(ctx, dir, ep, func(ctx context.Context, network, address string) (net.Conn, error) {
		return dialManagedMirror(ctx, network, address, net.DefaultResolver.LookupNetIP, r.TrustPrivate, dialer.DialContext)
	}, args...)
}

func (r GitHTTPSRemote) runWithGuardedDial(ctx context.Context, dir string, ep gitEndpoint,
	dial func(context.Context, string, string) (net.Conn, error), args ...string,
) ([]byte, error) {
	if !privateGitDirectory(dir) {
		return nil, ErrGitRemoteConfig
	}
	config := [][2]string{
		{"protocol.allow", "never"}, {"protocol.https.allow", "always"}, {"http.followRedirects", "false"},
		{"http.sslVerify", "true"}, {"http.proxy", ""}, {"credential.helper", ""}, {"core.hooksPath", os.DevNull},
		{"fetch.recurseSubmodules", "false"}, {"push.recurseSubmodules", "no"}, {"gc.auto", "0"},
		{"transfer.fsckObjects", "true"}, {"http.lowSpeedLimit", "1024"}, {"http.lowSpeedTime", "15"},
	}
	var policyDenied, dnsFailed atomic.Bool
	if r.GuardOutbound {
		u, err := httpsURL(ep.url)
		if err != nil {
			return nil, err
		}
		proxyURL, stopProxy, err := startGitMirrorProxy(ctx, origin(u), func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dial(ctx, network, addr)
			if errors.Is(err, ErrPublicMirror) {
				policyDenied.Store(true)
			}
			if errors.Is(err, ErrGitDNS) {
				dnsFailed.Store(true)
			}
			return conn, err
		})
		if err != nil {
			return nil, err
		}
		defer stopProxy()
		config = append(config, [2]string{"http.proxy", proxyURL}, [2]string{"http.proxyAuthMethod", "basic"})
	}
	if r.CAFile != "" {
		config = append(config, [2]string{"http.sslCAInfo", r.CAFile})
	}
	if r.Username != "" {
		header := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(r.Username+":"+r.Password))
		config = append(config, [2]string{"http." + ep.url + ".extraHeader", header})
	}
	env := append(jobEnv(dir), "GIT_CONFIG_COUNT="+strconv.Itoa(len(config)))
	for i, pair := range config {
		n := strconv.Itoa(i)
		env = append(env, "GIT_CONFIG_KEY_"+n+"="+pair[0], "GIT_CONFIG_VALUE_"+n+"="+pair[1])
	}
	// No shell, external credentials helper, inherited Git/HTTP config, or
	// remote-controlled stderr. Do not include arguments or output in errors.
	var diagnostic gitHTTPSDiagnostic
	b, err := commandWithDiagnostic(ctx, "git", dir, 0, maxMetadata, nil, &diagnostic, env, append([]string{"--no-pager"}, args...)...)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if policyDenied.Load() {
			return nil, ErrPublicMirror
		}
		if dnsFailed.Load() {
			return nil, ErrGitDNS
		}
		return nil, diagnostic.failure()
	}
	return b, nil
}

// Tip observes exactly the configured remote branch. Empty means absent.
func (r GitHTTPSRemote) Tip(ctx context.Context, dir string) (string, error) {
	ep, err := r.endpoint(ctx, dir)
	if err != nil {
		return "", err
	}
	return r.tip(ctx, dir, ep)
}

func (r GitHTTPSRemote) tip(ctx context.Context, dir string, ep gitEndpoint) (string, error) {
	out, err := r.run(ctx, dir, ep, "ls-remote", "--refs", "--heads", "--", ep.url, ep.ref)
	if err != nil {
		return "", err
	}
	var result string
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		oid, ref, ok := strings.Cut(line, "\t")
		if !ok || !validRevision(oid, 40) {
			return "", ErrGitRemoteTransfer
		}
		// ls-remote supports suffix patterns as well as exact ref matches.
		if ref != ep.ref {
			continue
		}
		if result != "" {
			return "", ErrGitRemoteTransfer
		}
		result = oid
	}
	return result, nil
}

// ReadTo hydrates Git LFS objects to job scratch at a still-pinned revision.
func (r GitHTTPSRemote) ReadTo(ctx context.Context, dir, scratch string) (Snapshot, error) {
	tip, ep, err := r.fetchPin(ctx, dir)
	if err != nil {
		return Snapshot{}, err
	}
	lfs, err := newLFSHTTP(r, ep)
	if err != nil {
		return Snapshot{}, err
	}
	defer lfs.close()
	return GitSnapshotWithLFS(ctx, dir, tip, scratch, lfs.download)
}

// UploadLFS stages content on the approved LFS server before changing the
// advertised Git ref. A failed upload or failed CAS leaves no dangling pointer
// reachable from the destination branch.
func (r GitHTTPSRemote) UploadLFS(ctx context.Context, dir string, uploads []LFSUpload) error {
	if len(uploads) == 0 {
		return nil
	}
	ep, err := r.endpoint(ctx, dir)
	if err != nil {
		return err
	}
	lfs, err := newLFSHTTP(r, ep)
	if err != nil {
		return err
	}
	defer lfs.close()
	seen := map[string]int64{}
	for _, object := range uploads {
		if sz, ok := seen[object.Pointer.OID]; ok {
			if sz != object.Pointer.Size {
				return ErrLFSIntegrity
			}
			continue
		}
		if err := lfs.upload(ctx, object.Pointer, object.File); err != nil {
			return err
		}
		seen[object.Pointer.OID] = object.Pointer.Size
	}
	return nil
}

func (r GitHTTPSRemote) fetchPin(ctx context.Context, dir string) (string, gitEndpoint, error) {
	return r.fetchPinDepth(ctx, dir, 1)
}

func (r GitHTTPSRemote) fetchPinDepth(ctx context.Context, dir string, depth int) (string, gitEndpoint, error) {
	ep, err := r.endpoint(ctx, dir)
	if err != nil {
		return "", ep, err
	}
	tip, err := r.tip(ctx, dir, ep)
	if err != nil {
		return "", ep, err
	}
	if tip == "" {
		return "", ep, ErrGitBranchMissing
	}
	const localRef = "refs/sourcelab/mirror-read"
	_, err = r.run(ctx, dir, ep, "fetch", "--quiet", "--depth="+strconv.Itoa(depth), "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance", "--", ep.url, "+"+ep.ref+":"+localRef)
	if err != nil {
		return "", ep, err
	}
	actual, err := git(ctx, dir, "", 128, nil, "rev-parse", "--verify", localRef)
	if err != nil {
		return "", ep, ErrGitRemoteTransfer
	}
	if strings.TrimSpace(string(actual)) != tip {
		return "", ep, ErrGitRemoteConflict
	}
	return tip, ep, nil
}

const MaxLinearReplayCommits = 64

func linearGitReplay(ctx context.Context, dir, expected, candidate string, count int) bool {
	if !validRevision(candidate, 40) || expected != "" && !validRevision(expected, 40) || expected == candidate || count < 1 || count > MaxLinearReplayCommits {
		return false
	}
	current := candidate
	for i := 0; i < count; i++ {
		if !validRevision(current, 40) || current == expected {
			return false
		}
		out, err := git(ctx, dir, "", maxMetadata, nil, "cat-file", "commit", current)
		if err != nil {
			return false
		}
		headers, _, found := strings.Cut(string(out), "\n\n")
		if !found {
			return false
		}
		current = ""
		for line := range strings.SplitSeq(headers, "\n") {
			if parent, ok := strings.CutPrefix(line, "parent "); ok {
				if current != "" || !validRevision(parent, 40) {
					return false
				}
				current = parent
			}
		}
	}
	if current != expected {
		return false
	}
	if expected == "" {
		return true
	}
	typ, err := git(ctx, dir, "", 128, nil, "cat-file", "-t", expected)
	return err == nil && strings.TrimSpace(string(typ)) == "commit"
}

// Publish advances (or originally creates) the exact configured ref. The
// explicit lease supplies the expected ref to the server's CAS. Although Git
// calls its option force-with-lease, this adapter cannot rewrite history: it
// separately refuses anything except a direct single-parent child, or a root
// commit for a branch that is still absent.
func (r GitHTTPSRemote) Publish(ctx context.Context, dir, expected, candidate string) error {
	return r.PublishLinearReplay(ctx, dir, expected, candidate, 1)
}

// PublishLinearReplay verifies the entire bounded, single-parent chain
// before the same exact guarded compare-and-swap as a snapshot push.
func (r GitHTTPSRemote) PublishLinearReplay(ctx context.Context, dir, expected, candidate string, count int) error {
	ep, err := r.endpoint(ctx, dir)
	if err != nil {
		return err
	}
	if !privateGitDirectory(dir) {
		return ErrGitRemoteConfig
	}
	if !linearGitReplay(ctx, dir, expected, candidate, count) {
		return ErrGitRemoteConflict
	}
	actual, err := r.tip(ctx, dir, ep)
	if err != nil {
		return err
	}
	if actual != expected {
		return ErrGitRemoteConflict
	}
	_, pushErr := r.run(ctx, dir, ep, "push", "--no-verify", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", "--force-with-lease="+ep.ref+":"+expected, "--", ep.url, candidate+":"+ep.ref)
	verified, err := r.tip(ctx, dir, ep)
	if err != nil {
		return ErrGitPublishUnverified
	}
	if verified == candidate {
		return nil
	}
	if pushErr != nil {
		if verified != expected {
			return ErrGitRemoteConflict
		}
		return pushErr
	}
	return fmt.Errorf("%w: branch does not name the candidate", ErrGitPublishUnverified)
}
