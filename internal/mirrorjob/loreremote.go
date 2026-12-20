package mirrorjob

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/pelletier/go-toml/v2"
)

const loreZero = "0000000000000000000000000000000000000000000000000000000000000000"

var ErrLoreRemoteConflict = errors.New("Lore branch changed before mirror publication")
var ErrLoreRemoteNeedsSeed = errors.New("initialize the destination Lore branch with a native revision before mirroring")
var errLoreRemoteCommand = errors.New("native Lore mirror operation failed")

// LoreRemote is instance-operator configuration only. Never construct it from
// repository users' inputs. URL must be a trusted native TLS origin (lores://),
// optionally followed by the exact immutable RepositoryID. AllowedOrigin, if
// supplied, must match that origin. Token is a scoped, unexpired SourceLab Lore
// repository JWT, not an OAuth refresh token or a personal PAT. Stock Lore
// obtains service metadata from this origin: operators must also trust its
// advertised backend endpoints and enforce an outbound network allowlist.
type LoreRemote struct {
	URL, Branch, RepositoryID, Token, CAFile, AllowedOrigin string
}

type loreEndpoint struct {
	remote       LoreRemote
	url, origin  string
	binary, root string
	env          []string
	tokenEnv     []string
	probe        string
	cached       *mirrorbridge.Snapshot
}

func loreHash(s string, digits int) bool {
	if len(s) != digits || strings.ToLower(s) != s || strings.Trim(s, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func loreURL(raw, id string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "lores" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || u.RawPath != "" ||
		(u.Path != "" && u.Path != "/" && u.Path != "/"+id) || strings.ContainsAny(u.Host, "%\\") {
		return "", "", errors.New("Lore mirror requires an approved lores:// TLS origin and native repository ID")
	}
	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number <= 0 || number > 65535 {
			return "", "", errors.New("Lore mirror requires a valid native TLS port")
		}
	}
	origin := "lores://" + strings.ToLower(u.Host)
	return origin + "/" + id, origin, nil
}

// This is only a guard against accidentally configuring a personal credential;
// the remote remains responsible for verifying signature, expiry and grant.
func scopedLoreToken(raw, hostname string) bool {
	if len(raw) > 16<<10 {
		return false
	}
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		if _, err := base64.RawURLEncoding.DecodeString(part); err != nil {
			return false
		}
	}
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var fields struct {
		JTI     string   `json:"jti"`
		Domains []string `json:"root_domains"`
	}
	// Prefixes are SourceLab's existing native repository credential
	// classes. An unverified claim is not authorization; require the
	// remote server to validate the actual credential on every operation.
	return json.Unmarshal(claims, &fields) == nil &&
		(strings.HasPrefix(fields.JTI, "repo_") || strings.HasPrefix(fields.JTI, "repow_")) &&
		slices.ContainsFunc(fields.Domains, func(domain string) bool { return strings.EqualFold(domain, hostname) })
}

// OpenLoreEndpoint creates a job-private connection and verifies the immutable
// target identity. Parent must be an isolated application-managed directory
// with an external disk quota; native immutable storage may temporarily grow
// beyond the configured compaction threshold. Cleanup must be called once the
// job is done. Endpoint methods are intended for the sequential mirror runner.
func OpenLoreEndpoint(ctx context.Context, parent, binary string, remote LoreRemote) (Endpoint, func(), error) {
	if !filepath.IsAbs(parent) || !filepath.IsAbs(binary) || !loreHash(remote.Branch, 32) || !loreHash(remote.RepositoryID, 32) {
		return nil, nil, errors.New("Lore mirror requires isolated scratch, absolute stock CLI, immutable IDs, and a scoped repository JWT")
	}
	canonical, origin, err := loreURL(remote.URL, remote.RepositoryID)
	if err != nil {
		return nil, nil, err
	}
	approvedURL, _ := url.Parse(origin)
	if !scopedLoreToken(remote.Token, approvedURL.Hostname()) {
		return nil, nil, errors.New("Lore mirror requires a repository-scoped JWT issued for the approved peer host")
	}
	if remote.AllowedOrigin != "" {
		approved, approvedOrigin, err := loreURL(remote.AllowedOrigin, "")
		if err != nil || approved != approvedOrigin+"/" || origin != approvedOrigin {
			return nil, nil, errors.New("Lore mirror TLS origin is not approved")
		}
	}
	if remote.CAFile != "" {
		if !filepath.IsAbs(remote.CAFile) {
			return nil, nil, errors.New("Lore mirror CA path must be absolute")
		}
		info, err := os.Stat(remote.CAFile)
		if err != nil || !info.Mode().IsRegular() {
			return nil, nil, errors.New("Lore mirror CA file is unavailable")
		}
	}
	dir, err := os.MkdirTemp(parent, "lore-")
	if err != nil {
		return nil, nil, errors.New("could not create Lore mirror scratch")
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	env := []string{"HOME=" + dir, "TMPDIR=" + dir, "LORE_FRAGMENT_BUDGET_MIB=64", "XDG_CONFIG_HOME=" + filepath.Join(dir, "config"),
		"XDG_DATA_HOME=" + filepath.Join(dir, "data"), "XDG_CACHE_HOME=" + filepath.Join(dir, "cache")}
	if remote.CAFile != "" {
		env = append(env, "SSL_CERT_FILE="+remote.CAFile)
	}
	e := &loreEndpoint{remote: remote, url: canonical, origin: origin, binary: binary, root: dir, env: env,
		tokenEnv: append(append([]string(nil), env...), "LORE_ACCESS_TOKEN="+remote.Token),
		probe:    filepath.Join(dir, "probe")}
	e.remote.Token = ""
	if err := e.verifyRepo(ctx, dir); err != nil {
		cleanup()
		return nil, nil, err
	}
	if err := e.clone(ctx, e.probe, "", true); err != nil {
		cleanup()
		return nil, nil, err
	}
	if _, err := e.tip(ctx, e.probe); err != nil {
		cleanup()
		return nil, nil, err
	}
	return e, cleanup, nil
}

type loreEvent struct {
	Tag  string          `json:"tagName"`
	Data json.RawMessage `json:"data"`
}

func (e *loreEndpoint) run(ctx context.Context, dir string, auth bool, args ...string) ([]loreEvent, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	flags := []string{"--json", "--non-interactive", "--no-pager", "--no-gc"}
	cmd := exec.CommandContext(ctx, e.binary, append(flags, args...)...)
	cmd.Dir, cmd.Env = dir, e.env
	if auth {
		cmd.Env = e.tokenEnv
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, errLoreRemoteCommand
	}
	if err := cmd.Start(); err != nil {
		return nil, errLoreRemoteCommand
	}
	// Never include child output in errors. Keep only a fixed set of
	// protocol events, not cumulative native transfer logs or progress.
	decoder := json.NewDecoder(stdout)
	events := make([]loreEvent, 0, 5)
	tags := map[string]bool{}
	completed := false
	for {
		var ev loreEvent
		err := decoder.Decode(&ev)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil || ev.Tag == "" || completed {
			cancel()
			_ = cmd.Wait()
			return nil, errLoreRemoteCommand
		}
		if ev.Tag == "complete" {
			var outcome struct{ Status *int }
			completed = json.Unmarshal(ev.Data, &outcome) == nil && outcome.Status != nil && *outcome.Status == 0
			if !completed {
				cancel()
				_ = cmd.Wait()
				return nil, errLoreRemoteCommand
			}
		}
		switch ev.Tag {
		case "repositoryData", "branchInfo", "repositoryCloneBegin", "repositoryCloneEnd", "repositoryStatusRevision":
			if tags[ev.Tag] {
				cancel()
				_ = cmd.Wait()
				return nil, errLoreRemoteCommand
			}
			tags[ev.Tag] = true
			events = append(events, ev)
		}
	}
	if err := cmd.Wait(); err != nil || !completed {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errLoreRemoteCommand
	}
	return events, nil
}

func loreOne(events []loreEvent, tag string, dest any) bool {
	found := false
	for _, event := range events {
		if event.Tag == tag {
			if found || json.Unmarshal(event.Data, dest) != nil {
				return false
			}
			found = true
		}
	}
	return found
}

func (e *loreEndpoint) verifyRepo(ctx context.Context, dir string) error {
	events, err := e.run(ctx, dir, true, "repository", "info", e.url)
	if err != nil {
		return err
	}
	var repo struct{ ID, RemoteURL string }
	if !loreOne(events, "repositoryData", &repo) || repo.ID != e.remote.RepositoryID {
		return errors.New("Lore mirror repository identity does not match")
	}
	_, origin, err := loreURL(repo.RemoteURL, e.remote.RepositoryID)
	if err != nil || origin != e.origin {
		return errors.New("Lore mirror repository reported an unexpected native origin")
	}
	return nil
}

func (e *loreEndpoint) clone(ctx context.Context, dest, pin string, bare bool) error {
	args := []string{"clone", e.url, dest}
	if bare {
		args = append(args, "--bare")
	} else {
		args = append(args, "--offline")
	}
	if pin != "" {
		args = append(args, "--revision", e.remote.Branch+"@"+pin)
	}
	events, err := e.run(ctx, e.root, true, args...)
	if err != nil {
		return err
	}
	var begin struct{ Repository, Revision string }
	var end struct{ Revision string }
	if !loreOne(events, "repositoryCloneBegin", &begin) || !loreOne(events, "repositoryCloneEnd", &end) ||
		begin.Repository != e.remote.RepositoryID || begin.Revision != end.Revision ||
		(end.Revision != loreZero && !loreHash(end.Revision, 64)) || (pin != "" && end.Revision != pin) {
		return errors.New("Lore clone did not confirm the requested repository pin")
	}
	f, err := os.Open(filepath.Join(dest, ".lore", "config.toml"))
	if err != nil {
		return errors.New("Lore clone has no local remote configuration")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (32<<10)+1))
	var config struct {
		RemoteURL string `toml:"remote_url"`
	}
	if err != nil || len(raw) > 32<<10 || toml.Unmarshal(raw, &config) != nil {
		return errors.New("Lore clone has invalid local remote configuration")
	}
	_, origin, err := loreURL(config.RemoteURL, e.remote.RepositoryID)
	if err != nil || origin != e.origin {
		return errors.New("Lore clone is not pinned to the expected native origin")
	}
	return nil
}

func (e *loreEndpoint) tip(ctx context.Context, dir string) (string, error) {
	events, err := e.run(ctx, dir, true, "--remote", "branch", "info", e.remote.Branch)
	if err != nil {
		return "", err
	}
	var b struct {
		ID, LatestRemote string
		Archived         *bool
	}
	if !loreOne(events, "branchInfo", &b) || b.ID != e.remote.Branch || b.Archived == nil || *b.Archived {
		return "", errors.New("Lore mirror branch identity was not confirmed or is archived")
	}
	if b.LatestRemote == loreZero {
		return "", nil
	}
	if !loreHash(b.LatestRemote, 64) {
		return "", errors.New("Lore mirror branch did not report a pinned revision")
	}
	return b.LatestRemote, nil
}

func (e *loreEndpoint) Read(ctx context.Context) (*mirrorbridge.Snapshot, error) {
	revision, err := e.tip(ctx, e.probe)
	if err != nil || revision == "" {
		return nil, err
	}
	return e.snapshot(ctx, revision)
}

func (e *loreEndpoint) snapshot(ctx context.Context, revision string) (*mirrorbridge.Snapshot, error) {
	if e.cached != nil && e.cached.Revision == revision {
		return e.cached, nil
	}
	// Validate the complete immutable tree before allowing Lore to write
	// repository paths. Use one pinned checkout instead of a separate
	// native process and connection for every tracked file.
	plan, err := mirrorbridge.PlanRemoteLoreCheckout(ctx, e.binary, e.probe, revision, e.tokenEnv)
	if err != nil {
		return nil, err
	}
	parent, err := os.MkdirTemp(e.root, "snapshot-")
	if err != nil {
		return nil, errors.New("could not create Lore mirror snapshot scratch")
	}
	dest := filepath.Join(parent, "checkout")
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(parent)
		}
	}()
	if err := e.clone(ctx, dest, revision, false); err != nil {
		return nil, err
	}
	snapshot, err := plan.Read(ctx, e.binary, dest, e.remote.Branch, e.tokenEnv)
	if err != nil {
		return nil, err
	}
	// Earlier snapshots can still be in use by the same mirror run. Keep
	// all successful checkouts until the endpoint's job cleanup.
	ok = true
	e.cached = &snapshot
	return &snapshot, nil
}

func (e *loreEndpoint) Publish(ctx context.Context, expected string, source mirrorbridge.Snapshot) (string, error) {
	if expected != "" && !loreHash(expected, 64) {
		return "", ErrLoreRemoteConflict
	}
	if _, err := source.DigestContext(ctx); err != nil {
		return "", err
	}
	current, err := e.tip(ctx, e.probe)
	if err != nil {
		return "", err
	}
	if current != expected {
		return "", ErrLoreRemoteConflict
	}
	// Pin and validate all files before a regular checkout. An initialized
	// branch is required because the stock client cannot pin a zero hash.
	if expected == "" {
		return "", ErrLoreRemoteNeedsSeed
	}
	base, err := e.snapshot(ctx, expected)
	if err != nil {
		return "", err
	}
	scratch, err := os.MkdirTemp(e.root, "candidate-")
	if err != nil {
		return "", errors.New("could not create Lore mirror candidate")
	}
	defer os.RemoveAll(scratch)
	dest := filepath.Join(scratch, "checkout")
	if err := e.clone(ctx, dest, expected, false); err != nil {
		return "", err
	}
	events, err := e.run(ctx, dest, false, "--offline", "status")
	if err != nil {
		return "", err
	}
	var checked struct{ Revision, Branch string }
	if !loreOne(events, "repositoryStatusRevision", &checked) || checked.Revision != expected || checked.Branch != e.remote.Branch {
		return "", ErrLoreRemoteConflict
	}
	result, err := mirrorbridge.LoreCandidateFromSnapshot(ctx, e.binary, dest, expected, source, *base, mirrorbridge.LoreCandidateEnvironment{Local: e.env})
	if err != nil {
		return "", err
	}
	current, err = e.tip(ctx, dest)
	if err != nil {
		return "", err
	}
	if current != expected {
		return "", ErrLoreRemoteConflict
	}
	if !result.Changed {
		return expected, nil
	}
	// The native, unforced push provides the server-side compare-and-swap
	// against the candidate's exact parent. Do not sync or retry with force.
	if _, err := e.run(ctx, dest, true, "push", e.remote.Branch); err != nil {
		return "", err
	}
	published, err := e.tip(ctx, dest)
	if err != nil {
		return "", err
	}
	if published != result.Revision {
		return "", ErrLoreRemoteConflict
	}
	return published, nil
}
