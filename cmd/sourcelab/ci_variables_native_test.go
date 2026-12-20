package main

import (
	"bytes"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestOfficialSharedRunnerCIVariableCheckout(t *testing.T) {
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if lore == "" || daemon == "" {
		t.Skip("stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuthAndWeb(t, lore, daemon, true, os.Getenv("SOURCELAB_TEST_VARIABLE_WEB"))
	selected := d.create(t, "ci-variable-checkout")
	pin := d.seed(t, selected, "asset.txt", []byte("variable CI checkout fixture"))
	remote := d.loreURL + "/" + selected.Native
	home := filepath.Join(t.TempDir(), "owner")
	certPath := filepath.Join(t.TempDir(), "roots.pem")
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, certPath, append(roots, authRoot...))
	mirrorLogin(t, lore, t.TempDir(), home, certPath, d.authURL, remote, d.owner.createManagedToken(t, "variables-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), home, certPath, "repository", "info", remote), "repositoryData", "defaultBranch")
	workspace := filepath.Join(t.TempDir(), "clone")
	mirrorCLI(t, lore, t.TempDir(), home, certPath, "clone", remote, workspace)

	repoPath := "/api/v1/repos/" + selected.ID
	const secret = "sourcelab-disposable-variable-fixture"
	save := func(name, value, kind string, protected bool) {
		t.Helper()
		status, body := d.owner.request(t, http.MethodPut, repoPath+"/ci-variables/"+name, map[string]any{
			"kind": kind, "visibility": "masked_and_hidden", "protected": protected, "expand": false, "value": value,
		})
		if status != 200 || bytes.Contains(body, []byte(value)) {
			t.Fatalf("save hidden variable status=%d; unsafe or unexpected response", status)
		}
	}
	save("PRIVATE_KEY", secret, civariable.KindVariable, true)
	save("OPEN_VALUE", "disposable-open-value", civariable.KindVariable, false)
	save("DEPLOY_FILE", "private fixture line one\nprivate fixture line two\n", civariable.KindFile, true)
	queue := func() string {
		t.Helper()
		status, body := d.owner.request(t, http.MethodPost, repoPath+"/ci-pipelines", map[string]string{
			"branch_id": branch, "revision": pin,
		})
		var current struct{ ID string }
		if status != 201 || json.Unmarshal(body, &current) != nil || current.ID == "" {
			t.Fatalf("queue status=%d: %s", status, body)
		}
		return current.ID
	}
	register := func(name string) string {
		t.Helper()
		status, body := d.owner.request(t, http.MethodPost, repoPath+"/ci-shared-runners", map[string]any{
			"name": name, "expires_in_days": 1, "executor": "docker", "os": "linux", "arch": "amd64", "run_untagged": true,
		})
		var entry struct{ Token string }
		if status != 201 || json.Unmarshal(body, &entry) != nil || !strings.HasPrefix(entry.Token, "sl_shared_runner_") {
			t.Fatalf("register runner status=%d", status)
		}
		return entry.Token
	}
	holder, other := register("variable-lease"), register("other-lease")
	type jobReply struct {
		ID               string
		Lease            string
		VariablesVersion int                   `json:"variables_version"`
		Variables        *[]civariable.Payload `json:"variables"`
	}
	machine := func(token string, fields map[string]any, status int) jobReply {
		t.Helper()
		raw, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		request, err := http.NewRequest(http.MethodPost, d.webURL+repoapi.CIPoolWorkerPath, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 128<<10))
		if err != nil || response.StatusCode != status {
			// Do not print checkout response contents or runner credentials.
			t.Fatalf("runner %v got HTTP %d want %d", fields["action"], response.StatusCode, status)
		}
		var out jobReply
		if status == 200 && json.Unmarshal(body, &out) != nil {
			t.Fatal("invalid assignment or checkout response")
		}
		if fields["action"] != "checkout" && (bytes.Contains(body, []byte(secret)) || out.Variables != nil) {
			t.Fatal("variable material appeared outside checkout")
		}
		return out
	}
	claim := func() jobReply {
		return machine(holder, map[string]any{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "variables_version": 1}, 200)
	}
	fetch := func(token string, a jobReply, status int) jobReply {
		return machine(token, map[string]any{"action": "checkout", "id": a.ID, "lease": a.Lease, "variables_version": 1}, status)
	}
	finish := func(a jobReply) {
		machine(holder, map[string]any{"action": "finish", "id": a.ID, "lease": a.Lease, "result": "success"}, 204)
	}
	id := queue()
	machine(holder, map[string]any{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64"}, 204)
	plain := claim()
	if plain.ID != id || plain.VariablesVersion != 1 {
		t.Fatal("claim did not bind variable capability to the job")
	}
	fetch(other, plain, 409)
	machine(holder, map[string]any{"action": "checkout", "id": plain.ID, "lease": plain.Lease}, 409)
	unprotected := fetch(holder, plain, 200)
	if unprotected.Variables == nil || len(*unprotected.Variables) != 1 || (*unprotected.Variables)[0].Key != "OPEN_VALUE" {
		t.Fatal("unprotected revision obtained protected material or missed allowed variable")
	}
	finish(plain)
	fetch(holder, plain, 409)

	mirrorCLI(t, lore, workspace, home, certPath, "--remote", "branch", "protect", branch)
	id = queue()
	protected := claim()
	if protected.ID != id {
		t.Fatal("incorrect protected assignment")
	}
	checkProtectedValues := func(data jobReply, origin string) {
		t.Helper()
		if data.Variables == nil || len(*data.Variables) != 3 ||
			(*data.Variables)[0].Kind != civariable.KindFile ||
			(*data.Variables)[2].Key != "PRIVATE_KEY" || (*data.Variables)[2].Value != secret || !(*data.Variables)[2].Mask {
			t.Fatalf("%s protected head did not deliver the masked protected value and file", origin)
		}
	}
	data := fetch(holder, protected, 200)
	checkProtectedValues(data, "manual")
	if helper := os.Getenv("SOURCELAB_TEST_VARIABLE_RUNNER_CLIENT"); helper != "" {
		queue()
		base, err := url.Parse(d.webURL)
		if err != nil {
			t.Fatal(err)
		}
		proxy := httptest.NewTLSServer(httputil.NewSingleHostReverseProxy(base))
		defer proxy.Close()
		files := t.TempDir()
		combinedCA := filepath.Join(files, "all-ca.pem")
		certs := append(append(roots, authRoot...), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw})...)
		mirrorWrite(t, combinedCA, certs)
		tokenFile, expectedFile := filepath.Join(files, "worker-token"), filepath.Join(files, "expected-variables")
		expected, err := json.Marshal(data.Variables)
		if err != nil {
			t.Fatal("could not marshal disposable test variables")
		}
		if os.WriteFile(tokenFile, []byte(other), 0600) != nil || os.WriteFile(expectedFile, expected, 0600) != nil {
			t.Fatal("could not prepare private runner fixtures")
		}
		command := exec.CommandContext(t.Context(), helper, "-test.run=^TestLiveSourceLabVariableLeaseProtocol$", "-test.v")
		command.Env = append(os.Environ(),
			"SOURCELAB_VARIABLES_TEST_ORIGIN="+proxy.URL,
			"SOURCELAB_VARIABLES_TEST_TOKEN_FILE="+tokenFile,
			"SOURCELAB_VARIABLES_TEST_CA_FILE="+combinedCA,
			"SOURCELAB_VARIABLES_TEST_EXPECTED_FILE="+expectedFile,
			"SOURCELAB_VARIABLES_TEST_NATIVE_ORIGIN="+d.loreURL,
			"SOURCELAB_VARIABLES_TEST_AUTH_ORIGIN="+d.authURL,
			"SOURCELAB_VARIABLES_TEST_LORE="+lore,
			"SOURCELAB_VARIABLES_TEST_FINISH=1",
		)
		output, err := command.CombinedOutput()
		if err != nil {
			// Do not print the child output of a variable fixture.
			t.Fatalf("exact Runner protocol proof failed: %v", err)
		}
		if !bytes.Contains(output, []byte("--- PASS: TestLiveSourceLabVariableLeaseProtocol (")) {
			t.Fatal("exact Runner protocol proof did not run to completion")
		}
		t.Log("Exact Runner client read variables over TLS, checked out the pinned Lore revision, and finished its lease.")
	}

	scheduledID := forceVariableScheduleOccurrence(t, d, repoPath, selected.ID, branch)
	machine(other, map[string]any{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64"}, 204)
	scheduled := machine(other, map[string]any{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "variables_version": 1}, 200)
	if scheduled.ID != scheduledID || scheduled.VariablesVersion != 1 {
		t.Fatal("scheduled assignment did not bind the correct run and variable protocol")
	}
	fetch(holder, scheduled, 409)
	checkProtectedValues(fetch(other, scheduled, 200), "scheduled")

	mirrorCLI(t, lore, workspace, home, certPath, "--remote", "branch", "unprotect", branch)
	fetch(holder, protected, 409)
	fetch(other, scheduled, 409)
	if script := os.Getenv("SOURCELAB_TEST_VARIABLE_BROWSER"); script != "" {
		browser := exec.CommandContext(t.Context(), "node", script, d.webURL, selected.ID)
		output, err := browser.CombinedOutput()
		if err != nil {
			t.Fatalf("CI/CD variables browser proof: %v: %s", err, strings.ReplaceAll(string(output), secret, "[redacted]"))
		}
		t.Log(string(output))
	}

}

func forceVariableScheduleOccurrence(t *testing.T, d mirrorInstance, repoPath, repository, branch string) string {
	t.Helper()
	schedulePath := repoPath + "/ci-pipeline-schedule"
	if code, _ := d.owner.request(t, http.MethodPut, schedulePath, map[string]any{"branch_id": branch, "interval_minutes": 15}); code != http.StatusOK {
		t.Fatalf("failed to create protected schedule: HTTP %d", code)
	}
	orm, err := store.OpenGORM(t.Context(), "sqlite://"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	db, err := orm.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := orm.Model(&cijob.PipelineSchedule{}).Where("repository_id=?", repository).Update("next_at", time.Now().Unix()-1).Error; err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		code, body := d.owner.request(t, http.MethodGet, schedulePath, nil)
		var schedule cijob.PipelineSchedule
		if code != http.StatusOK || json.Unmarshal(body, &schedule) != nil {
			t.Fatalf("failed to read scheduled occurrence: HTTP %d", code)
		}
		if schedule.LastResult == "queued" && schedule.LastRun != "" {
			return schedule.LastRun
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("scheduler did not queue a protected pipeline")
	return ""
}
