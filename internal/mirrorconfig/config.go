// Package mirrorconfig loads the operator-provided catalogue of permitted mirror
// targets. It does not contact any peer or read credentials while loading.
package mirrorconfig

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/pelletier/go-toml/v2"
)

const (
	maxManifest = 256 << 10
	maxPeers    = 128
	maxSecret   = 8192
)

var (
	ErrManifest = errors.New("invalid mirror peer manifest")
	ErrSecret   = errors.New("mirror peer credential unavailable or invalid")
	peerID      = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	nativeID    = regexp.MustCompile(`^[a-f0-9]{32}$`)
	pathSegment = regexp.MustCompile(`^[A-Za-z0-9_.~-]+$`)
	hostLabel   = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)
)

// Config represents an immutable, startup-loaded allowlist. Runtime callers
// must restrict peer selection to RepositoryID before using any fields.
type Config struct {
	WorkspaceRoot string `toml:"workspace_root" json:"-"`
	Peers         []Peer `toml:"peers" json:"-"`
}

// Peer is operator-controlled. Never send the complete object to a browser or
// log it. Only ID, Label, and Kind are intended for presentation.
type Peer struct {
	ID                string   `toml:"id" json:"id"`
	Label             string   `toml:"label" json:"label"`
	Kind              string   `toml:"kind" json:"kind"`
	RepositoryID      string   `toml:"repository_id" json:"-"`
	URL               string   `toml:"url" json:"-"`
	AllowedOrigin     string   `toml:"allowed_origin" json:"-"`
	Branch            string   `toml:"branch" json:"-"`
	NativeID          string   `toml:"native_id" json:"-"`
	Username          string   `toml:"username" json:"-"`
	SecretFile        string   `toml:"secret_file" json:"-"`
	CAFile            string   `toml:"ca_file" json:"-"`
	LFSURL            string   `toml:"lfs_url" json:"-"`
	LFSAllowedOrigins []string `toml:"lfs_allowed_origins" json:"-"`
}

// Load reads a bounded strict TOML file and validates configuration locally.
// A blank path is invalid; the caller handles the disabled (unconfigured) case.
func Load(path string) (*Config, error) {
	if !absolutePath(path) {
		return nil, fmt.Errorf("%w: manifest path must be absolute", ErrManifest)
	}
	data, err := readRegular(path, maxManifest)
	if err != nil {
		return nil, fmt.Errorf("%w: manifest is unreadable or exceeds 256 KiB", ErrManifest)
	}
	return decode(data, path)
}

func decode(data []byte, path string) (*Config, error) {
	var out Config
	if err := toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&out); err != nil {
		// Decoder errors may contain the rejected line or a value.
		return nil, fmt.Errorf("%w: malformed TOML or unsupported field", ErrManifest)
	}
	if !absolutePath(out.WorkspaceRoot) {
		return nil, fmt.Errorf("%w: workspace_root must be an absolute, dedicated directory", ErrManifest)
	}
	info, err := os.Lstat(out.WorkspaceRoot)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, fmt.Errorf("%w: workspace_root must exist and be a private mode 0700 directory", ErrManifest)
	}
	root, err := filepath.EvalSymlinks(out.WorkspaceRoot)
	if err != nil || root != out.WorkspaceRoot {
		return nil, fmt.Errorf("%w: workspace_root cannot be a symlink or have symlink components", ErrManifest)
	}
	if len(out.Peers) == 0 || len(out.Peers) > maxPeers {
		return nil, fmt.Errorf("%w: specify 1 to %d peers", ErrManifest, maxPeers)
	}
	seen := make(map[string]bool, len(out.Peers))
	for i, peer := range out.Peers {
		if field := peer.invalidField(); field != "" {
			return nil, fmt.Errorf("%w: peer #%d has an invalid %s", ErrManifest, i+1, field)
		}
		if pathInside(out.WorkspaceRoot, peer.SecretFile) || pathInside(out.WorkspaceRoot, peer.CAFile) {
			return nil, fmt.Errorf("%w: peer #%d must keep secret and CA files outside workspace_root", ErrManifest, i+1)
		}
		if strings.HasPrefix(peer.ID, "web-") {
			return nil, fmt.Errorf("%w: peer #%d uses a reserved ID prefix", ErrManifest, i+1)
		}
		if seen[peer.ID] {
			return nil, fmt.Errorf("%w: peer #%d repeats an ID", ErrManifest, i+1)
		}
		seen[peer.ID] = true
	}
	if pathInside(out.WorkspaceRoot, path) {
		return nil, fmt.Errorf("%w: manifest must be outside workspace_root", ErrManifest)
	}
	return &out, nil
}

func pathInside(root, path string) bool {
	if path == "" {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func absolutePath(path string) bool {
	return len(path) <= 4096 && filepath.IsAbs(path) && filepath.Clean(path) == path && path != string(filepath.Separator) && !strings.ContainsFunc(path, unicode.IsControl)
}

func (p Peer) invalidField() string {
	if !peerID.MatchString(p.ID) {
		return "id"
	}
	if strings.TrimSpace(p.Label) != p.Label || len(p.Label) == 0 || len(p.Label) > 120 ||
		strings.ContainsFunc(p.Label, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) {
		return "label"
	}
	if id, err := uuid.Parse(p.RepositoryID); err != nil || id == uuid.Nil || id.String() != p.RepositoryID {
		return "repository_id"
	}
	if p.SecretFile != "" && !absolutePath(p.SecretFile) {
		return "secret_file"
	}
	if p.CAFile != "" && !absolutePath(p.CAFile) {
		return "ca_file"
	}
	switch p.Kind {
	case "git":
		if !approvedEndpoint(p.URL, p.AllowedOrigin, "https") {
			return "url or allowed_origin"
		}
		originURL := parseEndpoint(p.AllowedOrigin, "https")
		approved := map[string]bool{endpointOrigin(originURL): true}
		for _, raw := range p.LFSAllowedOrigins {
			u := parseEndpoint(raw, "https")
			if u == nil || (u.Path != "" && u.Path != "/") {
				return "lfs_allowed_origins"
			}
			approved[endpointOrigin(u)] = true
		}
		if p.LFSURL != "" {
			u := parseEndpoint(p.LFSURL, "https")
			if u == nil || !validSegments(u.Path, false) || !approved[endpointOrigin(u)] {
				return "lfs_url"
			}
		}
		if !ValidGitBranch(p.Branch) {
			return "branch"
		}
		if p.NativeID != "" {
			return "Git-only field combination"
		}
		if (p.Username == "") != (p.SecretFile == "") || len(p.Username) > 1024 || strings.Contains(p.Username, ":") || strings.ContainsFunc(p.Username, unicode.IsControl) {
			return "username or secret_file"
		}
	case "lore":
		if p.LFSURL != "" || len(p.LFSAllowedOrigins) > 0 {
			return "Git LFS options are valid only for Git peers"
		}
		if !approvedEndpoint(p.URL, p.AllowedOrigin, "lores") {
			return "url or allowed_origin"
		}
		if !validNativeID(p.Branch) {
			return "branch (immutable Lore branch ID)"
		}
		if !validNativeID(p.NativeID) {
			return "native_id (immutable Lore repository ID)"
		}
		if u := parseEndpoint(p.URL, "lores"); u == nil || (u.Path != "" && u.Path != "/" && u.Path != "/"+p.NativeID) {
			return "url (must name the secure Lore origin or exact native ID)"
		}
		if p.Username != "" || p.SecretFile == "" {
			return "username or secret_file"
		}
	default:
		return "kind"
	}
	return ""
}

func validNativeID(s string) bool {
	return nativeID.MatchString(s) && strings.Trim(s, "0") != ""
}

// Mirror endpoints only support literal standard URL paths. Exact origin
// matching includes the effective port; lores requires an explicit port.
func parseEndpoint(raw, scheme string) *url.URL {
	if len(raw) > 2048 || strings.ContainsAny(raw, "%?#\\") || strings.ContainsFunc(raw, unicode.IsControl) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != scheme || u.Host == "" || u.User != nil || u.Opaque != "" || u.RawPath != "" {
		return nil
	}
	host := u.Hostname()
	if net.ParseIP(host) == nil {
		if len(host) > 253 {
			return nil
		}
		for _, label := range strings.Split(host, ".") {
			if !hostLabel.MatchString(label) {
				return nil
			}
		}
	}
	if port := u.Port(); port == "" {
		if scheme == "lores" || !strings.EqualFold(u.Host, host) && !strings.EqualFold(u.Host, "["+host+"]") {
			return nil
		}
	} else if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != port {
		return nil
	}
	return u
}

func endpointOrigin(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	if ip := net.ParseIP(host); ip != nil {
		host = ip.String()
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(host, port)
}

func approvedEndpoint(raw, allowed, scheme string) bool {
	target := parseEndpoint(raw, scheme)
	origin := parseEndpoint(allowed, scheme)
	return target != nil && origin != nil && (origin.Path == "" || origin.Path == "/") &&
		endpointOrigin(target) == endpointOrigin(origin) && validSegments(target.Path, scheme == "lores")
}

func validSegments(path string, allowRoot bool) bool {
	if path == "" || path == "/" {
		return allowRoot
	}
	if !strings.HasPrefix(path, "/") {
		return false
	}
	for _, part := range strings.Split(path[1:], "/") {
		if part == "." || part == ".." || !pathSegment.MatchString(part) {
			return false
		}
	}
	return true
}

// ValidGitBranch accepts a literal branch name, not a ref or revision expression.
func ValidGitBranch(branch string) bool {
	if branch == "" || branch == "@" || len(branch) > 200 || strings.HasPrefix(branch, "-") ||
		strings.HasPrefix(branch, "refs/") || strings.HasSuffix(branch, ".") ||
		strings.Contains(branch, "..") || strings.Contains(branch, "@{") || strings.ContainsAny(branch, " ~^:?*[\\") ||
		strings.ContainsFunc(branch, unicode.IsControl) {
		return false
	}
	for _, part := range strings.Split(branch, "/") {
		if part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// ReadSecret reads a runtime-rotatable credential from a regular mounted
// file, stripping a single optional line ending. A blank SecretFile means no
// credentials for public Git. No filename, file contents or OS error is returned.
func (p Peer) ReadSecret() (string, error) {
	if p.SecretFile == "" && p.Kind == "git" && p.Username == "" {
		return "", nil
	}
	if !absolutePath(p.SecretFile) {
		return "", ErrSecret
	}
	data, err := readRegular(p.SecretFile, maxSecret+2)
	if err != nil {
		return "", ErrSecret
	}
	data = bytes.TrimSuffix(data, []byte("\n"))
	data = bytes.TrimSuffix(data, []byte("\r"))
	if len(data) == 0 || len(data) > maxSecret || !utf8.Valid(data) || strings.ContainsFunc(string(data), unicode.IsControl) {
		return "", ErrSecret
	}
	return string(data), nil
}

func readRegular(path string, limit int) ([]byte, error) {
	return readRegularWith(path, limit, os.Stat, os.Open)
}

func readRegularWith(path string, limit int, stat func(string) (os.FileInfo, error), open func(string) (*os.File, error)) ([]byte, error) {
	before, err := stat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > int64(limit) {
		return nil, ErrManifest
	}
	f, err := open(path)
	if err != nil {
		return nil, ErrManifest
	}
	defer f.Close()
	current, err := f.Stat()
	if err != nil || !current.Mode().IsRegular() || !os.SameFile(before, current) {
		return nil, ErrManifest
	}
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || len(raw) > limit {
		return nil, ErrManifest
	}
	return raw, nil
}
