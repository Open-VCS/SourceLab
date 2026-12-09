package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	appconfig "github.com/Open-VCS/SourceLab/config"
)

type sourceLoadServer struct {
	mirrorInstance
	logs *lockedBuffer
	pid  int
}

func startSourceLoadServer(t *testing.T, cli, daemon string) sourceLoadServer {
	t.Helper()
	ports := make(map[int]bool)
	port := func() int {
		for n := freePort(t); ; n = freePort(t) {
			if !ports[n] {
				ports[n] = true
				return n
			}
		}
	}
	web, lore, health := port(), port(), port()
	root := t.TempDir()
	d := sourceLoadServer{mirrorInstance: mirrorInstance{
		root: root, webURL: fmt.Sprintf("http://localhost:%d", web), loreURL: fmt.Sprintf("lores://localhost:%d", lore),
		dbPath: filepath.Join(root, "test.db"), workspaces: filepath.Join(root, "workspaces"),
		ca: filepath.Join(root, "lore", "tls", "ca.crt"),
	}, logs: &lockedBuffer{}}
	seedOrgProject(t, d.dbPath, mirrorOrgID, mirrorProjectID)
	config := filepath.Join(root, "sourcelab.toml")
	mirrorWrite(t, config, []byte(fmt.Sprintf(`[server]
bind_address = "127.0.0.1:%d"
public_url = %q
[database]
url = %q
[repositories]
root = %q
[lore]
bind_host = "127.0.0.1"
cli_binary = %q
server_binary = %q
data_root = %q
public_url = %q
port = %d
health_port = %d
[security]
signing_key_directory = %q
[database_backups]
enabled = false
`, web, d.webURL, "sqlite://"+d.dbPath, d.workspaces, cli, daemon, filepath.Join(root, "lore"), d.loreURL, lore, health, root)))

	child := exec.Command(os.Args[0], "-test.run=^TestAuthenticatedMirrorServerHelper$")
	child.Dir = root
	child.Env = append(sourceLoadEnv(root, filepath.Join(root, "home")), "SOURCELAB_CONFIG_FILE="+config, "SOURCELAB_TEST_MIRROR_CHILD=1")
	child.Stdout, child.Stderr = d.logs, d.logs
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	d.pid = child.Process.Pid
	var stopped error
	done := make(chan struct{})
	go func() { stopped = child.Wait(); close(done) }()
	d.stop = sync.OnceFunc(func() {
		_ = child.Process.Signal(os.Interrupt)
		select {
		case <-done:
			if stopped != nil {
				t.Errorf("isolated service shutdown failed: %v", stopped)
			}
		case <-time.After(60 * time.Second):
			_ = child.Process.Kill()
			<-done
			t.Error("isolated SourceLab did not stop gracefully")
		}
	})
	t.Cleanup(d.stop)
	e2eWaitReady(t, d.webURL+"/ready", done, &stopped, d.logs)
	d.owner = newSessionClient(t, d.webURL)
	d.owner.http.Timeout = 30 * time.Second
	user := d.owner.register(t, "loadowner", "loadowner@example.test", "disposable-strong-password")
	insertMembership(t, d.dbPath, mirrorOrgID, user, "owner")
	return d
}

func sourceLoadEnv(temp, home string) []string {
	return []string{"PATH=" + os.Getenv("PATH"), "TMPDIR=" + temp, "HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, "config"), "XDG_DATA_HOME=" + filepath.Join(home, "data"),
		"XDG_CACHE_HOME=" + filepath.Join(home, "cache"), "NO_PROXY=localhost,127.0.0.1,::1"}
}

func sourceLoadLore(ctx context.Context, cli, dir, home, ca, token string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, cli, append([]string{"--json", "--non-interactive"}, args...)...)
	cmd.Dir, cmd.Env = dir, append(sourceLoadEnv(dir, home), "SSL_CERT_FILE="+ca)
	if token != "" {
		cmd.Env = append(cmd.Env, "LORE_TOKEN="+token)
	}
	out, err := cmd.CombinedOutput()
	result := string(out)
	if token != "" {
		result = strings.ReplaceAll(result, token, "[redacted]")
	}
	return result, err
}

func sourceLoadHTTP(ctx context.Context, client *sessionClient, method, path string, payload []byte, maxBytes int) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, client.base+path, bytes.NewReader(payload))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Origin", client.base)
	if method != http.MethodGet {
		req.Header.Set("X-CSRF-Token", client.csrf)
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes+1)))
	if len(data) > maxBytes {
		return 0, nil, fmt.Errorf("source response exceeded %d-byte drill budget", maxBytes)
	}
	return resp.StatusCode, data, err
}

type sourceLoadOperation struct {
	name, group string
	run         func(context.Context) error
}

type sourceLoadTimers struct {
	latency map[string][]time.Duration
	peak    int32
	elapsed time.Duration
}

func runSourceLoad(ctx context.Context, cap int, ops []sourceLoadOperation) (sourceLoadTimers, error) {
	type result struct {
		op  sourceLoadOperation
		err error
		d   time.Duration
	}
	jobs := make(chan sourceLoadOperation, len(ops))
	results := make(chan result, len(ops))
	for _, op := range ops {
		jobs <- op
	}
	close(jobs)
	var inFlight, peak atomic.Int32
	var wg sync.WaitGroup
	start := time.Now()
	for range cap {
		wg.Go(func() {
			for op := range jobs {
				count := inFlight.Add(1)
				for previous := peak.Load(); count > previous && !peak.CompareAndSwap(previous, count); previous = peak.Load() {
				}
				began := time.Now()
				call, cancel := context.WithTimeout(ctx, 25*time.Second)
				err := op.run(call)
				cancel()
				inFlight.Add(-1)
				results <- result{op, err, time.Since(began)}
			}
		})
	}
	wg.Wait()
	close(results)
	report := sourceLoadTimers{latency: make(map[string][]time.Duration), peak: peak.Load(), elapsed: time.Since(start)}
	for result := range results {
		if result.err != nil {
			return report, fmt.Errorf("%s: %w", result.op.name, result.err)
		}
		report.latency[result.op.group] = append(report.latency[result.op.group], result.d)
	}
	return report, nil
}

func fixtureLogicalBytes(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, file fs.DirEntry, err error) error {
		if err != nil || !file.Type().IsRegular() {
			return err
		}
		info, err := file.Info()
		if err == nil {
			total += info.Size()
		}
		return err
	})
	return total, err
}

// Only sample the known disposable SourceLab PID and its managed Lore child.
// Missing procfs or a missing process is reported as unavailable, not zero RSS.
func fixtureRSS(pid int, daemon, canonicalDaemon string) (source, lore uint64) {
	rss := func(base string) uint64 {
		content, err := os.ReadFile(filepath.Join(base, "status"))
		if err != nil {
			return 0
		}
		for line := range strings.SplitSeq(string(content), "\n") {
			if raw, ok := strings.CutPrefix(line, "VmRSS:"); ok {
				fields := strings.Fields(raw)
				if len(fields) == 2 && fields[1] == "kB" {
					value, _ := strconv.ParseUint(fields[0], 10, 64)
					return value * 1024
				}
			}
		}
		return 0
	}
	base := filepath.Join("/proc", strconv.Itoa(pid))
	source = rss(base)
	threads, err := filepath.Glob(filepath.Join(base, "task", "*", "children"))
	if err != nil {
		return
	}
	matched := make(map[int]struct{})
	for _, file := range threads {
		data, _ := os.ReadFile(file)
		for _, field := range strings.Fields(string(data)) {
			child, err := strconv.Atoi(field)
			if err != nil || child <= 0 {
				continue
			}
			if _, known := matched[child]; known {
				continue
			}
			matched[child] = struct{}{}
			childRoot := filepath.Join("/proc", strconv.Itoa(child))
			exe, _ := os.Readlink(filepath.Join(childRoot, "exe"))
			// Some restricted procfs mounts expose cmdline but not exe.
			rawArgs, _ := os.ReadFile(filepath.Join(childRoot, "cmdline"))
			argv0, _, _ := strings.Cut(string(rawArgs), "\x00")
			if exe == canonicalDaemon || argv0 == daemon || argv0 == canonicalDaemon {
				lore += rss(childRoot)
			}
		}
	}
	return
}

func sourceLoadHasExactRevision(output, pin string) bool {
	for line := range strings.SplitSeq(output, "\n") {
		var row struct {
			Tag  string `json:"tagName"`
			Data struct{ Revision string }
		}
		if json.Unmarshal([]byte(line), &row) == nil && row.Tag == "revisionHistoryEntry" {
			return row.Data.Revision == pin
		}
	}
	return false
}

func TestStockLoreMixedSourceLoadDrill(t *testing.T) {
	if os.Getenv("SOURCELAB_TEST_SOURCE_LOAD") != "1" {
		t.Skip("opt in with scripts/test-source-load.sh")
	}
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	for _, bin := range []string{cli, daemon} {
		if !filepath.IsAbs(bin) {
			t.Fatal("supply absolute stock Lore binary paths")
		}
		raw, err := exec.CommandContext(t.Context(), bin, "--version").CombinedOutput()
		if err != nil || !strings.Contains(string(raw), " "+appconfig.LoreVersion()) {
			t.Fatal("use the stock Lore version pinned by SourceLab")
		}
	}
	canonicalDaemon, err := filepath.EvalSymlinks(daemon)
	if err != nil {
		t.Fatal(err)
	}
	d := startSourceLoadServer(t, cli, daemon)
	shared, private := d.create(t, "load-collaboration"), d.create(t, "load-private")
	const fixtureBytes = 256 << 10
	payload := func(seed uint64) []byte {
		data := make([]byte, fixtureBytes)
		pcg := rand.NewPCG(seed, seed+1)
		for i := range data {
			data[i] = byte(pcg.Uint64())
		}
		return data
	}
	sharedData, privateData := payload(1), payload(3)
	sharedPin := d.seed(t, shared, "payload.dat", sharedData)
	privatePin := d.seed(t, private, "payload.dat", privateData)

	user := func(name, role string) *sessionClient {
		t.Helper()
		browser := newSessionClient(t, d.webURL)
		browser.http.Timeout = 30 * time.Second
		id := browser.register(t, name, name+"@example.test", "disposable-strong-password")
		if role != "" {
			status, body := d.owner.request(t, http.MethodPost, "/api/v1/repos/"+shared.ID+"/collaborators",
				map[string]string{"user_id": id, "role": role})
			if status != http.StatusCreated {
				t.Fatalf("grant %s: HTTP %d (%s)", role, status, body)
			}
		}
		return browser
	}
	reader, writer, outsider := user("loadreader", "read"), user("loadwriter", "write"), user("loadoutsider", "")
	local := t.TempDir()
	sharedURL, privateURL := d.loreURL+"/"+shared.Native, d.loreURL+"/"+private.Native
	ownerHome, readerHome, writerHome, outsiderHome := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	native := func(ctx context.Context, dir, home string, args ...string) (string, error) {
		return sourceLoadLore(ctx, cli, dir, home, d.ca, "", args...)
	}
	mustNative := func(dir, home string, args ...string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		out, err := native(ctx, dir, home, args...)
		if err != nil {
			t.Fatalf("fixture native %s: %v\n%s", args[0], err, out)
		}
		return out
	}
	login := func(browser *sessionClient, home, remote string) {
		t.Helper()
		token := browser.createManagedToken(t, "disposable-load-drill")
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
		defer cancel()
		out, err := sourceLoadLore(ctx, cli, local, home, d.ca, token,
			"auth", "login", remote, "--token-type", "lore", "--auth-url", d.webURL, "--no-browser")
		if err != nil {
			t.Fatalf("fixture native login: %v\n%s", err, out)
		}
	}
	login(d.owner, ownerHome, privateURL)
	login(reader, readerHome, sharedURL)
	login(writer, writerHome, sharedURL)
	// Authenticate the unrelated user via the same host, not an actual grant.
	login(outsider, outsiderHome, sharedURL)
	// Separate the denied writer's branch so a stale-parent conflict
	// cannot be mistaken for an access-control rejection.
	const probe = "read-only-probe"
	ownerShared := filepath.Join(local, "setup-owner-shared")
	mustNative(local, ownerHome, "clone", sharedURL, ownerShared)
	mustNative(ownerShared, ownerHome, "branch", "create", probe, "--scope", "default")
	mustNative(ownerShared, ownerHome, "push")
	probeTip := mirrorField(t, mustNative(ownerShared, ownerHome, "--remote", "branch", "info", probe), "branchInfo", "latestRemote")
	prepare := func(home, name, branch string) string {
		t.Helper()
		dir := filepath.Join(local, name)
		mustNative(local, home, "clone", sharedURL, dir, "--branch", branch)
		mirrorWrite(t, filepath.Join(dir, name+".txt"), []byte(name))
		mustNative(dir, home, "stage", name+".txt")
		mustNative(dir, home, "commit", name)
		return dir
	}
	readerWrite := prepare(readerHome, "reader-denied", probe)
	writerWrite := prepare(writerHome, "writer-permitted", "main")
	writerTip := mirrorField(t, mustNative(writerWrite, writerHome, "--offline", "history", "--oneline", "1"), "revisionHistoryEntry", "revision")
	if writerTip == sharedPin {
		t.Fatal("authorized native candidate failed to advance")
	}
	// Do not use the reader's writing checkout for measuring an immutable clone.
	readerCloneHome := t.TempDir()
	login(reader, readerCloneHome, sharedURL)
	rawPath := func(repo mirrorRepo, revision string) string {
		return "/api/v1/repos/" + repo.ID + "/raw?" + url.Values{"path": {"payload.dat"}, "revision": {revision}}.Encode()
	}
	rawShared, rawPrivate := rawPath(shared, sharedPin), rawPath(private, privatePin)
	checkHTTP := func(browser *sessionClient, path string, expected []byte, status int) func(context.Context) error {
		return func(ctx context.Context) error {
			code, data, err := sourceLoadHTTP(ctx, browser, http.MethodGet, path, nil, fixtureBytes)
			if err != nil || code != status || expected != nil && !bytes.Equal(data, expected) {
				return fmt.Errorf("HTTP status=%d want=%d, bytes=%d err=%v", code, status, len(data), err)
			}
			return nil
		}
	}
	checkNativeClone := func(home, label, remote, pin string, expected []byte) func(context.Context) error {
		return func(ctx context.Context) error {
			dir := filepath.Join(local, label)
			out, err := native(ctx, local, home, "clone", remote, dir, "--revision", pin)
			if err != nil {
				return fmt.Errorf("clone failed: %v %s", err, out)
			}
			out, err = native(ctx, dir, home, "--offline", "history", "--oneline", "1")
			if err != nil || !sourceLoadHasExactRevision(out, pin) {
				return fmt.Errorf("native clone did not report exact immutable revision")
			}
			data, err := os.ReadFile(filepath.Join(dir, "payload.dat"))
			if err != nil || !bytes.Equal(data, expected) {
				return fmt.Errorf("native clone did not contain exact fixture bytes")
			}
			return nil
		}
	}
	operations := []sourceLoadOperation{
		{"reader pinned web raw", "web read", checkHTTP(reader, rawShared, sharedData, http.StatusOK)},
		{"writer native push", "native write", func(ctx context.Context) error {
			out, err := native(ctx, writerWrite, writerHome, "push")
			if err != nil {
				return fmt.Errorf("authorized push failed: %v %s", err, out)
			}
			return nil
		}},
		{"reader exact native clone", "native read", checkNativeClone(readerCloneHome, "reader-pinned", sharedURL, sharedPin, sharedData)},
		{"owner exact private native clone", "native read", checkNativeClone(ownerHome, "owner-pinned", privateURL, privatePin, privateData)},
		{"unrelated user private native clone", "denials", func(ctx context.Context) error {
			out, err := native(ctx, local, outsiderHome, "clone", privateURL, filepath.Join(local, "forbidden-private"), "--revision", privatePin)
			if err == nil || !loreAuthorizationDenied(out) && !strings.Contains(strings.ToLower(out), "not found") {
				return fmt.Errorf("expected native private read denial: %v %s", err, out)
			}
			return nil
		}},
		{"reader native push", "denials", func(ctx context.Context) error {
			out, err := native(ctx, readerWrite, readerHome, "push")
			if err == nil || !loreAuthorizationDenied(out) {
				return fmt.Errorf("expected native read-only write denial: %v %s", err, out)
			}
			return nil
		}},
		{"reader web commit", "denials", func(ctx context.Context) error {
			code, _, err := sourceLoadHTTP(ctx, reader, http.MethodPost, "/api/v1/repos/"+shared.ID+"/commit",
				[]byte(`{"message":"forbidden write","files":["payload.dat"]}`), 4096)
			if err != nil || code != http.StatusForbidden {
				return fmt.Errorf("read-only web write got HTTP %d: %v", code, err)
			}
			return nil
		}},
	}
	for i := range 8 {
		operations = append(operations,
			sourceLoadOperation{fmt.Sprintf("writer raw read %d", i), "web read", checkHTTP(writer, rawShared, sharedData, http.StatusOK)},
			sourceLoadOperation{fmt.Sprintf("owner private raw read %d", i), "web read", checkHTTP(d.owner, rawPrivate, privateData, http.StatusOK)},
			sourceLoadOperation{fmt.Sprintf("outsider private raw %d", i), "denials", checkHTTP(outsider, rawPrivate, nil, http.StatusNotFound)})
	}
	before, err := fixtureLogicalBytes(d.root)
	if err != nil {
		t.Fatal(err)
	}
	baseApp, baseLore := fixtureRSS(d.pid, daemon, canonicalDaemon)
	peakApp, peakLore := baseApp, baseLore
	sampleCtx, stopSampling := context.WithCancel(t.Context())
	sampled := make(chan struct{})
	go func() {
		defer close(sampled)
		ticker := time.NewTicker(50 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-sampleCtx.Done():
				return
			case <-ticker.C:
				web, native := fixtureRSS(d.pid, daemon, canonicalDaemon)
				peakApp, peakLore = max(peakApp, web), max(peakLore, native)
			}
		}
	}()
	const concurrency = 4
	mixed, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	report, err := runSourceLoad(mixed, concurrency, operations)
	cancel()
	stopSampling()
	<-sampled
	if err != nil {
		t.Fatal(err)
	}
	if report.peak != concurrency {
		t.Fatalf("mixed workload did not hit its configured concurrency: %d/%d", report.peak, concurrency)
	}
	checkTip := func(dir, home, branch, want string) {
		t.Helper()
		got := mirrorField(t, mustNative(dir, home, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
		if got != want {
			t.Fatalf("branch was advanced by an unexpected writer: got %s want %s", got, want)
		}
	}
	checkTip(writerWrite, writerHome, "main", writerTip)
	checkTip(ownerShared, ownerHome, probe, probeTip)
	checkTip(filepath.Join(local, "owner-pinned"), ownerHome, "main", privatePin)

	drillHash := sha256.Sum256(sharedData)
	d.stop()
	if t.Failed() {
		t.Fatal("isolated process did not shut down cleanly")
	}
	after, err := fixtureLogicalBytes(d.root)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d mixed operations, max %d concurrent, elapsed %s; %d bytes per accepted pinned read, shared SHA-256 %x",
		len(operations), report.peak, report.elapsed.Round(time.Millisecond), fixtureBytes, drillHash)
	for _, group := range []string{"web read", "native read", "native write", "denials"} {
		elapsed := report.latency[group]
		slices.Sort(elapsed)
		percentile := func(p int) time.Duration {
			return elapsed[(p*len(elapsed)+99)/100-1].Round(time.Millisecond)
		}
		t.Logf("%s: n=%d p50=%s p95=%s", group, len(elapsed), percentile(50), percentile(95))
	}
	t.Logf("logical fixture server files before mixed load / after clean stop: %d / %d bytes", before, after)
	if peakApp > 0 {
		t.Logf("sampled SourceLab RSS before / peak: %.1f / %.1f MiB", float64(baseApp)/(1<<20), float64(peakApp)/(1<<20))
	} else {
		t.Log("sampled SourceLab RSS unavailable (procfs not readable)")
	}
	if peakLore > 0 {
		t.Logf("sampled managed loreserver RSS before / peak: %.1f / %.1f MiB", float64(baseLore)/(1<<20), float64(peakLore)/(1<<20))
	} else {
		t.Log("sampled managed loreserver RSS unavailable (procfs child not readable)")
	}
}
