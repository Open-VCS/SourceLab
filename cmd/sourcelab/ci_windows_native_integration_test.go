//go:build windows

package main

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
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
		var observed struct {
			Protocol string `json:"pipeline_protocol"`
			Output   string `json:"output_capability"`
			Digest   string `json:"pipeline_digest"`
			Revision string `json:"revision"`
		}
		if err := json.Unmarshal(raw, &observed); err != nil {
			return err
		}
		if observed.Protocol != "" && (resp.Request.Header.Get("X-SourceLab-Windows-Pipeline") != "1" || observed.Protocol != "windows-dedicated-v1") {
			return errors.New("unexpected Windows negotiation")
		}
		if observed.Protocol != "" && resp.Request.Header.Get("X-SourceLab-Windows-Output") != observed.Output {
			return errors.New("mismatched Windows attachment negotiation")
		}
		witnessed.Store(id, observed.Protocol+":"+observed.Digest+":"+observed.Revision+":"+observed.Output)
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
	var pipelineDigest string
	var failedPrerequisite, hosted bool
	check := func(expected, revision, branch, pullID, forbidden string) {
		t.Helper()
		// The repository selects only names; the executable and exact arguments are operator controlled.
		op := fmt.Sprintf("[%q, \"-test.run=^TestDedicatedWindowsRunnerWorkload$\", \"--\", \"windows-proof\", %q, %q, %q, %q, %q", tool, worker.String(), runnerToken, loreToken, password, expected)
		opConf := "command = " + op + "]"
		actionTable := ""
		if pipelineDigest != "" {
			opConf = "repository_pipeline = true"
			if hosted {
				opConf += "\npublish_logs = true\npublish_artifacts = true\nartifact_mib = 1\nartifact_retained_mib = 16"
			}
			build := "build"
			if failedPrerequisite {
				build = "fail-build"
			}
			verify := "verify"
			if hosted {
				verify = "verify-and-export"
			}
			actionTable = fmt.Sprintf("[windows_native.actions]\nbuild = %s, %q]\nverify = %s, %q]\n", op, build, op, verify)
		}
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
%s
work_mib = 0
[windows_native]
worker_account = %q
worker_password_file = %q
work_directory = %q
checkout_mib = 16
%s
`, state, proxy.URL, remote, d.authURL, runnerLore, ca, repo.ID, registration.Native, runnerToken, loreToken,
			opConf, account, password, work, actionTable)))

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
				wantState := "success"
				if failedPrerequisite {
					wantState = "failure"
				}
				if job.State == "failure" || job.State == "cancelled" || job.State == "success" {
					if job.State != wantState {
						t.Fatalf("Windows job for %s: got %s, want %s\n%s", revision, job.State, wantState, diagnostic())
					}
				}
				switch job.State {
				case "cancelled":
					t.Fatalf("Windows job for %s reached %s\n%s", revision, job.State, diagnostic())
				case "success", "failure":
					if pipelineDigest != "" {
						actual, _ := witnessed.Load(job.ID)
						cap := ""
						if hosted {
							cap = "windows-attachments-v1"
						}
						if actual != "windows-dedicated-v1:"+pipelineDigest+":"+revision+":"+cap {
							t.Fatalf("wrong installed Runner protocol, digest or revision: %v", actual)
						}
						trace := diagnostic()
						if failedPrerequisite {
							if !strings.Contains(trace, "starting fail-build action") || strings.Contains(trace, "starting verify action") || strings.Contains(trace, "Windows action 2/2") {
								t.Fatalf("dependent started or failure not caused by prerequisite\n%s", trace)
							}
						} else if !strings.Contains(trace, "starting build action") || !strings.Contains(trace, "verified previous action output") {
							t.Fatalf("missing ordered actions\n%s", trace)
						}
					}
					if job.PullID != pullID || job.Branch != branch {
						t.Fatal("successful job was associated with the wrong branch or PR")
					}
					if _, seen := witnessed.Load(job.ID); !seen || job.Log == nil || *job.Log != hosted || job.Artifact == nil || *job.Artifact != (hosted && !failedPrerequisite) {
						t.Fatal("missing dedicated assignment or unexpected published job output")
					}
					// The same authenticated owner just read this exact completed
					// job. Require the output handler's JSON, not a routing 404.
					for _, kind := range []string{"log", "artifact"} {
						if hosted && (kind == "log" || !failedPrerequisite) {
							addr := d.owner.base + jobPath + "/" + job.ID + "/output/" + kind
							req, e := http.NewRequestWithContext(t.Context(), http.MethodGet, addr, nil)
							if e != nil {
								t.Fatal(e)
							}
							resp, e := d.owner.http.Do(req)
							if e != nil {
								t.Fatal(e)
							}
							raw, e := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
							resp.Body.Close()
							if e != nil || resp.StatusCode != 200 || len(raw) == 0 || len(raw) > 4<<20 || resp.Header.Get("X-SourceLab-CI-Revision") != revision || resp.Header.Get("X-SourceLab-CI-Pipeline-Digest") != pipelineDigest || resp.Header.Get("X-SourceLab-CI-Content-SHA256") != fmt.Sprintf("%x", sha256.Sum256(raw)) {
								t.Fatal("download missing pinned content or checksum", kind, resp.StatusCode)
							}
							if kind == "artifact" {
								tr := tar.NewReader(bytes.NewReader(raw))
								h, e := tr.Next()
								if e != nil || h.Name != "build.txt" || h.Typeflag != tar.TypeReg {
									t.Fatal("wrong artifact member")
								}
								data, e := io.ReadAll(tr)
								if e != nil || string(data) != "verified staged bytes" {
									t.Fatal("wrong packaged stage output")
								}
								if _, e = tr.Next(); e != io.EOF {
									t.Fatal("unexpected file in canonical artifact")
								}
							} else {
								if len(raw) > 64<<10 || !bytes.Contains(raw, []byte(revision)) || (failedPrerequisite && (!bytes.Contains(raw, []byte("starting fail-build action")) || bytes.Contains(raw, []byte("starting verify")))) || (!failedPrerequisite && !bytes.Contains(raw, []byte("verified previous action output"))) {
									t.Fatal("wrong hosted bounded log")
								}
								if bytes.Contains(raw, []byte(registration.Token)) || bytes.Contains(raw, []byte(nativeToken)) {
									t.Fatal("disposable supervisor secret entered hosted log")
								}
							}
							// An authenticated Client.Do adds jar cookies to its Request.
							// A guest needs a different Request as well as a client without a jar.
							guestReq, e := http.NewRequestWithContext(t.Context(), http.MethodGet, addr, nil)
							if e != nil {
								t.Fatal(e)
							}
							if guestReq.Header.Get("Cookie") != "" || guestReq.Header.Get("Authorization") != "" {
								t.Fatal("guest request unexpectedly has credentials")
							}
							public := &http.Client{Transport: d.owner.http.Transport, Timeout: 10 * time.Second}
							guest, e := public.Do(guestReq)
							if e != nil {
								t.Fatal(e)
							}
							denied, e := io.ReadAll(io.LimitReader(guest.Body, 8192))
							guest.Body.Close()
							if e != nil {
								t.Fatal(e)
							}
							if guest.StatusCode != 401 && guest.StatusCode != 403 && guest.StatusCode != 404 {
								t.Fatalf("unauthenticated output returned %d", guest.StatusCode)
							}
							if bytes.Equal(denied, raw) {
								t.Fatalf("guest received private %s bytes in denial", kind)
							}
							continue
						}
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
	// Add a protected manual pipeline to the same instance. Existing assertions
	// above still qualify the default fixed-command branch and PR contract.
	for _, input := range windowsManagedInputs {
		code, _ := d.owner.request(t, http.MethodDelete, api+"/ci-variables/"+input.Key, nil)
		if code != http.StatusNoContent {
			t.Fatalf("remove disposable variable: HTTP %d", code)
		}
	}
	const plan = "version: 1\nsteps: [[build], [verify]]\n"
	mirrorWrite(t, filepath.Join(dir, ".sourcelab-ci.yml"), []byte(plan))
	mirrorCLI(t, lore, dir, home, trust, "stage", ".sourcelab-ci.yml")
	verified := mirrorField(t, push("protected Windows staged workflow"), "branchInfo", "latestRemote")
	pipelineDigest = fmt.Sprintf("%x", sha256.Sum256([]byte(plan)))
	var policy struct{ Protected bool }
	drillJSON(t, d.owner, http.MethodPut, api+"/branches/"+source+"/protection", map[string]any{"expected_protected": false, "protected": true, "revision": verified}, &policy, http.StatusOK)
	if !policy.Protected {
		t.Fatal("branch was not protected")
	}
	for _, scenario := range []string{"green", "failed", "exports", "export-failure"} {
		failedPrerequisite = scenario == "failed" || scenario == "export-failure"
		hosted = scenario == "exports" || scenario == "export-failure"
		// New registration/token/queue per scenario, no active worker while manually admitting it.
		fields := map[string]any{"context": "ci/windows-" + scenario, "branch_id": source, "expires_in_days": 1, "pull_requests": false, "pipeline_protocol": "windows-dedicated-v1"}
		if hosted {
			fields["pipeline_output"] = "windows-attachments-v1"
		}
		code, raw := d.owner.request(t, http.MethodPost, api+"/ci-runners", fields)
		oldToken := registration.Token
		if code != http.StatusCreated || json.Unmarshal(raw, &registration) != nil || registration.Token == "" || registration.Token == oldToken {
			t.Fatalf("new pipeline registration unavailable (HTTP %d)", code)
		}
		jobPath = api + "/ci-runners/" + registration.ID + "/jobs"
		var before []cijob.Job
		drillJSON(t, d.owner, http.MethodGet, jobPath, nil, &before, http.StatusOK)
		if len(before) != 0 {
			t.Fatal("registration auto-queued a protected pipeline")
		}
		var queued struct{ ID, Revision, State string }
		drillJSON(t, d.owner, http.MethodPost, jobPath, map[string]string{"branch_id": source, "revision": verified}, &queued, http.StatusCreated)
		if queued.ID == "" || queued.State != "queued" || queued.Revision != verified {
			t.Fatal("wrong manual assignment")
		}
		mirrorWrite(t, runnerToken, []byte(registration.Token))
		state = filepath.Join(root, "state-"+scenario)
		if err := os.Mkdir(state, 0700); err != nil {
			t.Fatal(err)
		}
		setWindowsProofACL(t, state, dirPrivate)
		check("protected Windows staged workflow", verified, source, "", "")
	}
	t.Log("installed Runner verified local-only plus hosted protected jobs: success downloads checksummed pinned output, failure downloads only its log, anonymous requests denied")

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
	if len(args) != 6 && len(args) != 7 {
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
	if len(args) == 7 {
		fmt.Println("starting " + args[6] + " action")
		switch args[6] {
		case "build":
			if err := os.WriteFile("built.txt", []byte("verified staged bytes"), 0600); err != nil {
				t.Fatal(err)
			}
		case "verify", "verify-and-export":
			raw, err := os.ReadFile("built.txt")
			if err != nil || string(raw) != "verified staged bytes" {
				t.Fatal("did not receive previous action output")
			}
			if args[6] == "verify-and-export" {
				f, e := os.OpenFile(".sourcelab-output.tar", os.O_WRONLY|os.O_TRUNC, 0)
				if e != nil {
					t.Fatal(e)
				}
				tw := tar.NewWriter(f)
				if e = tw.WriteHeader(&tar.Header{Name: "build.txt", Mode: 0644, Size: int64(len(raw))}); e != nil {
					t.Fatal(e)
				}
				if _, e = tw.Write(raw); e != nil {
					t.Fatal(e)
				}
				if e = errors.Join(tw.Close(), f.Close()); e != nil {
					t.Fatal(e)
				}
			}
			fmt.Println("verified previous action output")
		case "fail-build":
			t.Fatal("deliberate prerequisite failure")
		default:
			t.Fatal("unexpected fixture action")
		}
	}
}
