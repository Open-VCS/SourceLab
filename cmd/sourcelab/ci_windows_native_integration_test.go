//go:build windows

package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"golang.org/x/sys/windows"
)

// Disposable inputs deliberately apply to unprotected branches, so a denial
// cannot be attributed to branch protection instead of the executor boundary.
var windowsManagedInputs = []civariable.Definition{
	{Key: "WINDOWS_TEST_VALUE", Kind: civariable.KindVariable, Value: "dummy-windows-variable-canary"},
	{Key: "WINDOWS_TEST_FILE", Kind: civariable.KindFile, Value: "dummy-windows-file-canary"},
}

// TestOfficialLoreDedicatedWindowsRunner uses a real local batch account, stock
// Lore and the standalone Runner, not a replacement executor or fake lease.
func TestOfficialLoreDedicatedWindowsRunner(t *testing.T) {
	if os.Getenv("SOURCELAB_TEST_WINDOWS_RUNNER") != "1" {
		t.Skip("opt-in test for a disposable dedicated Windows host")
	}
	required := func(key string) string {
		t.Helper()
		value := os.Getenv(key)
		if value == "" {
			t.Fatalf("%s is required for the opt-in Windows proof", key)
		}
		return value
	}
	executable := func(key string) string {
		t.Helper()
		value := required(key)
		if !filepath.IsAbs(value) || !strings.EqualFold(filepath.Ext(value), ".exe") {
			t.Fatalf("%s must point to an absolute executable", key)
		}
		return filepath.Clean(value)
	}
	// The installed fixture wrapper provides the Runner package's own CLI.
	// The host uses a separate official client next to the verified server;
	// the Runner still enforces its own independent version pin.
	runnerLore := executable("SOURCELAB_TEST_LORE")
	server := executable("SOURCELAB_TEST_LORESERVER")
	lore := filepath.Join(filepath.Dir(server), "lore.exe")
	requirePinnedLoreTools(t, lore, server)
	runner := executable("SOURCELAB_TEST_WINDOWS_RUNNER_EXE")
	account := required("SOURCELAB_TEST_WINDOWS_WORKER_ACCOUNT")
	password := required("SOURCELAB_TEST_WINDOWS_WORKER_PASSWORD_FILE")
	if !filepath.IsAbs(password) {
		t.Fatal("worker password file path must be absolute")
	}
	password = filepath.Clean(password)
	computer := required("COMPUTERNAME")
	worker, _, kind, err := windows.LookupSID("", computer+`\`+account)
	if err != nil || kind != windows.SidTypeUser {
		t.Fatal("a pre-provisioned local non-admin batch worker is required")
	}
	current, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	owner, err := current.GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	if worker.Equals(owner.User.Sid) {
		t.Fatal("batch worker and fixture operator must be distinct")
	}

	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	for _, key := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE"} {
		t.Setenv(key, "")
	}
	clientHome := t.TempDir()
	for _, field := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(field, clientHome)
	}
	// The Linux container default /backups has no Windows drive. Keep the
	// real config validation and provision a drive-qualified fixture path.
	d := startMirrorInstanceWithAuthAndWeb(t, lore, server, true, "", func(root, localURL string) (string, string, http.RoundTripper) {
		return localURL, fmt.Sprintf("\n[backups]\nstorage_root = %q\n", filepath.Join(root, "backups")), nil
	})
	var roots []byte
	for _, cert := range []string{d.ca, d.authCA} {
		certPEM, err := os.ReadFile(cert)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(append(roots, certPEM...), '\n')
	}
	trust := filepath.Join(clientHome, "lore-trust.pem")
	mirrorWrite(t, trust, roots)
	repo := d.create(t, "windows-runner-proof")
	base := d.seed(t, repo, "input.txt", []byte("target branch"))
	remote := d.loreURL + "/" + repo.Native
	dir, home := filepath.Join(t.TempDir(), "clone"), filepath.Join(t.TempDir(), "home")
	mirrorLogin(t, lore, t.TempDir(), home, trust, d.authURL, remote, d.owner.createManagedToken(t, "test-windows-writer"))
	mirrorCLI(t, lore, t.TempDir(), home, trust, "clone", remote, dir)
	target := mirrorField(t, mirrorCLI(t, lore, dir, home, trust, "repository", "info", remote), "repositoryData", "defaultBranch")
	mirrorCLI(t, lore, dir, home, trust, "branch", "create", "windows-proof", "--scope", "default")
	mirrorCLI(t, lore, dir, home, trust, "branch", "switch", "windows-proof")
	push := func(content string) string {
		t.Helper()
		mirrorWrite(t, filepath.Join(dir, "input.txt"), []byte(content))
		mirrorCLI(t, lore, dir, home, trust, "stage", "input.txt")
		mirrorCLI(t, lore, dir, home, trust, "commit", content)
		mirrorCLI(t, lore, dir, home, trust, "push")
		return mirrorCLI(t, lore, dir, home, trust, "--remote", "branch", "info", "windows-proof")
	}
	api := "/api/v1/repos/" + repo.ID
	for _, input := range windowsManagedInputs {
		var view civariable.View
		drillJSON(t, d.owner, http.MethodPut, api+"/ci-variables/"+input.Key, map[string]any{
			"kind": input.Kind, "value": input.Value, "visibility": civariable.Hidden, "protected": false, "expand": false,
		}, &view, http.StatusOK)
		if view.Key != input.Key || view.Kind != input.Kind || view.Visibility != civariable.Hidden || view.Value != nil || view.Protected {
			t.Fatal("Windows managed-variable fixture was not configured as requested")
		}
	}
	code, body := d.owner.request(t, http.MethodPost, api+"/ci-runners", map[string]any{
		"context": "ci/windows", "branch_id": target, "expires_in_days": 1, "pull_requests": true,
	})
	var registration struct {
		ID, Token string
		Native    string `json:"native_repository_id"`
	}
	if code != http.StatusCreated {
		t.Fatalf("create dedicated Windows Runner: HTTP %d (response redacted)", code)
	}
	if json.Unmarshal(body, &registration) != nil || registration.ID == "" || registration.Token == "" {
		t.Fatal("Runner registration did not include an identity and credential")
	}
	// The repository response supplies a remote name the registration
	// supplies the native ID. Verify the ID against the stock Lore clone.
	nativeID, err := os.ReadFile(filepath.Join(dir, ".lore", "id"))
	if err != nil || len(nativeID) != 16 || !strings.EqualFold(registration.Native, hex.EncodeToString(nativeID)) {
		t.Fatal("Runner registration does not match the native Lore checkout")
	}
	t.Log("created a native repository, pushed a branch, and verified Runner registration")

	site, err := url.Parse(d.webURL)
	if err != nil {
		t.Fatal(err)
	}
	upstream := httputil.NewSingleHostReverseProxy(site)
	var witnessed sync.Map // exact IDs of real assignments delivered to the installed Runner
	upstream.ModifyResponse = func(resp *http.Response) error {
		if resp.Request.URL.Path != repoapi.CIWorkerPath || resp.StatusCode != http.StatusOK {
			return nil
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 4097)) // Runner caps ordinary assignments at 4 KiB
		if err != nil || len(raw) > 4096 {
			return errors.New("could not inspect bounded dedicated assignment")
		}
		var fields map[string]json.RawMessage
		var id string
		if json.Unmarshal(raw, &fields) != nil || json.Unmarshal(fields["id"], &id) != nil || id == "" {
			return errors.New("expected dedicated job assignment")
		}
		if _, ok := fields["variables"]; ok {
			return errors.New("managed inputs included in dedicated assignment")
		}
		for _, input := range windowsManagedInputs {
			if bytes.Contains(raw, []byte(input.Key)) || bytes.Contains(raw, []byte(input.Value)) {
				return errors.New("managed input material sent to dedicated worker")
			}
		}
		witnessed.Store(id, true)
		resp.Body.Close()
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		return nil
	}
	proxy := httptest.NewTLSServer(upstream)
	defer proxy.Close()
	root := t.TempDir()
	dirPrivate := "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + owner.User.Sid.String() + ")"
	filePrivate := "D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FA;;;" + owner.User.Sid.String() + ")"
	state, work, tools := filepath.Join(root, "state"), filepath.Join(root, "work"), filepath.Join(root, "tools")
	for _, p := range []string{state, work, tools} {
		if err := os.Mkdir(p, 0700); err != nil {
			t.Fatal(err)
		}
		acl := dirPrivate
		if p == tools {
			acl += "(A;;0x1200a9;;;" + worker.String() + ")"
		}
		setWindowsProofACL(t, p, acl)
	}
	tool := filepath.Join(tools, "pinned-source-check.exe")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, tool, data)
	setWindowsProofACL(t, tool, filePrivate+"(A;;0x1200a9;;;"+worker.String()+")")

	ca, runnerToken, loreToken, config := filepath.Join(state, "ca.pem"), filepath.Join(state, "runner-token"),
		filepath.Join(state, "lore-token"), filepath.Join(state, "runner.toml")
	roots = append(roots, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw})...)
	nativeToken := d.scoped(t, repo, "")
	if nativeToken == "" {
		t.Fatal("could not issue fixture read-only Lore token")
	}
	mirrorWrite(t, ca, roots)
	mirrorWrite(t, runnerToken, []byte(registration.Token))
	mirrorWrite(t, loreToken, []byte(nativeToken))
	// Exercise the same official API-key exchange independently before
	// dispatch. A passing repository-owner login does not test this scoped
	// worker credential or this login mode.
	probeHome := t.TempDir()
	probe := e2eLoreCommand(runnerLore, probeHome, probeHome, ca, "auth", "login", remote,
		"--token-type", "api-key", "--auth-url", d.authURL, "--no-browser")
	probe.Env = append(probe.Env, "LORE_TOKEN="+nativeToken)
	if raw, err := probe.CombinedOutput(); err != nil {
		redact := strings.NewReplacer(nativeToken, "[redacted]", registration.Token, "[redacted]")
		diagnostic := redact.Replace(string(raw))
		if len(diagnostic) > 4096 {
			diagnostic = diagnostic[:4096]
		}
		t.Fatalf("official Lore API-key login for the scoped fixture failed: %v (%s)", err, diagnostic)
	}
	t.Log("verified direct API-key login with the same scoped Runner credential")
	jobPath := api + "/ci-runners/" + registration.ID + "/jobs"
	check := func(expected, revision, branch, pullID, forbidden string) {
		t.Helper()
		mirrorWrite(t, config, []byte(fmt.Sprintf(`
executor = "windows-native"
trigger = "server_jobs"
state_directory = %q
sourcelab_url = %q
lore_url = %q
lore_auth_url = %q
lore_binary = %q
ca_file = %q
repository_id = %q
lore_repository_id = %q
runner_token_file = %q
lore_token_file = %q
command = [%q, "-test.run=^TestDedicatedWindowsRunnerWorkload$", "--", "windows-proof", %q, %q, %q, %q, %q]
work_mib = 0
[windows_native]
worker_account = %q
worker_password_file = %q
work_directory = %q
checkout_mib = 16
`, state, proxy.URL, remote, d.authURL, runnerLore, ca, repo.ID, registration.Native, runnerToken, loreToken,
			tool, worker.String(), runnerToken, loreToken, password, expected, account, password, work)))

		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		cmd := exec.CommandContext(ctx, runner, "-config", config)
		var output lockedBuffer
		cmd.Stdout, cmd.Stderr = &output, &output
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		exited := make(chan struct{})
		var exitErr error
		go func() { exitErr = cmd.Wait(); close(exited) }()
		defer func() { cancel(); <-exited }()
		diagnostic := func() string {
			redact := strings.NewReplacer(registration.Token, "[redacted]", nativeToken, "[redacted]")
			summary := output.String()
			// The exact job log is local to the disposable fixture. Bound
			// the read and omit files for any other job or revision.
			entries, _ := os.ReadDir(state)
			for _, entry := range entries {
				name := entry.Name()
				if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".log") || !strings.Contains(name, "-"+revision+"-") {
					continue
				}
				logFile, err := os.Open(filepath.Join(state, name))
				if err == nil {
					b, _ := io.ReadAll(io.LimitReader(logFile, 4096))
					_ = logFile.Close()
					summary += "\nExact Windows fixture job log:\n" + string(b)
				}
				break
			}
			return redact.Replace(summary)
		}
		deadline := time.Now().Add(2 * time.Minute)
		for time.Now().Before(deadline) {
			select {
			case <-exited:
				t.Fatalf("Windows Runner exited: %v\n%s", exitErr, diagnostic())
			default:
			}
			code, body := d.owner.request(t, http.MethodGet, jobPath, nil)
			var jobs []struct {
				cijob.Job
				Log      *bool `json:"log_available"`
				Artifact *bool `json:"artifact_available"`
			}
			if code != 200 || json.Unmarshal(body, &jobs) != nil {
				t.Fatalf("list fixture jobs: HTTP %d", code)
			}
			ok := false
			for _, job := range jobs {
				if forbidden != "" && job.Revision == forbidden {
					t.Fatal("later branch revision was queued as the reviewed pin")
				}
				if job.Revision != revision {
					continue
				}
				switch job.State {
				case "failure", "cancelled":
					t.Fatalf("Windows job for %s reached %s\n%s", revision, job.State, diagnostic())
				case "success":
					if job.PullID != pullID || job.Branch != branch {
						t.Fatal("successful job was associated with the wrong branch or PR")
					}
					if _, seen := witnessed.Load(job.ID); !seen || job.Log == nil || *job.Log || job.Artifact == nil || *job.Artifact {
						t.Fatal("missing dedicated assignment or unexpected published job output")
					}
					// The same authenticated owner just read this exact completed
					// job. Require the output handler's JSON, not a routing 404.
					for _, kind := range []string{"log", "artifact"} {
						var reply struct {
							Error string `json:"error"`
						}
						drillJSON(t, d.owner, http.MethodGet, jobPath+"/"+job.ID+"/output/"+kind, nil, &reply, http.StatusNotFound)
						if reply.Error != "job output not found" {
							t.Fatalf("unexpected missing %s response for completed Windows job", kind)
						}
					}
					ok = true
				}
			}
			if ok {
				children, err := os.ReadDir(work)
				if err != nil || len(children) != 0 {
					t.Fatalf("Windows work directories were not cleaned up: %v", err)
				}
				return
			}
			time.Sleep(300 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for exact dedicated Windows Runner job\n%s", diagnostic())
	}
	check("target branch", base, target, "", "")
	t.Log("verified the installed Runner completed the branch job")

	info := push("exact reviewed source")
	source, pin := mirrorField(t, info, "branchInfo", "id"), mirrorField(t, info, "branchInfo", "latestRemote")
	code, body = d.owner.request(t, http.MethodPost, api+"/pulls", map[string]any{"title": "Pinned Windows proof", "source": source, "target": target})
	var pull struct{ ID string }
	if code != 201 || json.Unmarshal(body, &pull) != nil || pull.ID == "" {
		t.Fatalf("create pinned PR: HTTP %d", code)
	}
	newTip := mirrorField(t, push("later unreviewed revision"), "branchInfo", "latestRemote")
	if newTip == pin {
		t.Fatal("fixture source branch did not move")
	}
	check("exact reviewed source", pin, source, pull.ID, newTip)
	t.Log("verified the installed Runner completed the pinned PR job without running the later revision")
}

func setWindowsProofACL(t *testing.T, path, descriptor string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func TestDedicatedWindowsRunnerWorkload(t *testing.T) {
	args := flag.Args()
	if len(args) == 0 || args[0] != "windows-proof" {
		t.Skip("subprocess invoked only by the dedicated Runner proof")
	}
	if len(args) != 6 {
		t.Fatal("invalid workload fixture arguments")
	}
	current, err := windows.OpenCurrentProcessToken()
	if err != nil {
		t.Fatal(err)
	}
	defer current.Close()
	actual, err := current.GetTokenUser()
	if err != nil || actual.User.Sid.String() != args[1] {
		t.Fatal("job did not run as the fixture worker account")
	}
	for _, secret := range args[2:5] {
		if file, err := os.Open(secret); file != nil || !errors.Is(err, os.ErrPermission) {
			if file != nil {
				file.Close()
			}
			t.Fatal("workload was not denied access to a Runner credential file")
		}
	}
	for _, name := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "SOURCELAB_RUNNER_TOKEN", "SOURCELAB_TEST_WINDOWS_WORKER_PASSWORD_FILE"} {
		if _, present := os.LookupEnv(name); present {
			t.Fatal("workload inherited a Runner credential environment variable")
		}
	}
	for _, input := range windowsManagedInputs {
		if _, present := os.LookupEnv(input.Key); present {
			t.Fatal("dedicated workload received a managed variable or file path")
		}
	}
	if _, err := os.Lstat(".lore"); !os.IsNotExist(err) {
		t.Fatal("workload received native checkout metadata")
	}
	input, err := os.ReadFile("input.txt")
	if err != nil || string(input) != args[5] {
		t.Fatal("workload did not receive an expected immutable revision")
	}
}
