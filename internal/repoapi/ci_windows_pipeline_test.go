package repoapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/google/uuid"
)

func TestWindowsPipelineStrictNegotiation(t *testing.T) {
	for _, tc := range []struct {
		protocol string
		headers  []string
		want     bool
	}{
		{"", nil, true}, {"", []string{"1"}, false}, {ciWindowsPipeline, nil, false}, {ciWindowsPipeline, []string{"1"}, true},
		{ciWindowsPipeline, []string{"1", "1"}, false}, {ciWindowsPipeline, []string{"1, 1"}, false}, {ciWindowsPipeline, []string{"2"}, false}, {"windows-unknown", nil, false},
	} {
		r := httptest.NewRequest("POST", "/", nil)
		for _, h := range tc.headers {
			r.Header.Add(ciWindowsHeader, h)
		}
		if matchesWindowsProtocol(r, tc.protocol) != tc.want {
			t.Errorf("unexpected match for %q with %q", tc.protocol, tc.headers)
		}
	}
}

func TestWindowsPipelineUsesOnlyOperatorActionNames(t *testing.T) {
	for _, tc := range []struct {
		steps string
		want  bool
	}{
		{"  - [build]\n  - [cook]\n  - [test]\n  - [package]\n", true},
		{"  - [build, argument]\n", false}, {"  - [RunBuild]\n", false}, {"  - ['tool.exe']\n", false},
		{strings.Repeat("  - [a]\n", 16), true}, {strings.Repeat("  - [a]\n", 17), false},
	} {
		p, e := parsePinnedPipeline([]byte("version: 1\nsteps:\n" + tc.steps))
		got := e == nil && validWindowsPlan(p)
		if got != tc.want {
			t.Errorf("steps %q got %v err %v", tc.steps, got, e)
		}
	}
}

// Exercise real HTTP handlers, migrated SQLite and native Lore on an isolated
// daemon. This is protocol qualification, not a claim of Windows execution.
func TestOfficialWindowsPipelineManualProtectedRevision(t *testing.T) {
	native := newNativeMergeTrial(t)
	t.Setenv("HOME", native.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(native.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(native.home, ".local", "share"))
	cli, e := lore.Open(native.bin)
	if e != nil {
		t.Fatal(e)
	}
	f := newCISharedAdminFixture(t)
	f.s.lore, f.s.root, f.s.remote, f.s.tokens = approvalNativeFixtureCLI{cli}, native.root, strings.TrimSuffix(native.remoteURL, "/owner/native-merge"), approvalNativeFixtureTokens{}
	f.mux = http.NewServeMux()
	f.s.registerCIQueue(f.mux)
	storage := uuid.NewString()
	work := filepath.Join(native.root, storage)
	if e := os.Mkdir(work, 0700); e != nil {
		t.Fatal(e)
	}
	native.run(work, "repository", "create", native.remoteURL)
	raw, e := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if e != nil {
		t.Fatal(e)
	}
	f.exec(t, "UPDATE repositories SET storage_id=?,lore_repository_id=?,lore_remote_name='owner/native-merge' WHERE id=?", storage, hex.EncodeToString(raw), f.repoID)
	const plan = "version: 1\nsteps:\n  - [build]\n  - [test]\n"
	native.commit(work, ".sourcelab-ci.yml", plan)
	tip := native.get(work, "main", true)
	url := "/api/v1/repos/" + f.repoID + "/ci-runners"
	owner := f.seed.OwnerID
	fields := map[string]any{"branch_id": tip.ID, "context": "windows/build", "expires_in_days": 1, "pipeline_protocol": ciWindowsPipeline}
	var row struct{ ID, Token string }
	if err := json.Unmarshal([]byte(f.request(t, "POST", url, owner, fields, 201)), &row); err != nil || row.Token == "" {
		t.Fatal("missing registration")
	}
	jobs := url + "/" + row.ID + "/jobs"
	input := map[string]string{"branch_id": tip.ID, "revision": tip.Latest}
	if list := f.request(t, "GET", jobs, owner, nil, 200); strings.TrimSpace(list) != "[]" {
		t.Fatalf("opt-in registration queued a job: %s", list)
	}
	f.request(t, "POST", jobs, f.seed.OutsiderID, input, 403)
	f.request(t, "POST", jobs, owner, input, 409)
	native.run(work, "--remote", "branch", "protect", tip.ID)
	f.request(t, "POST", jobs, owner, input, 201)
	f.request(t, "POST", jobs, owner, input, 200)
	worker := func(header bool, action map[string]string, want int) map[string]string {
		t.Helper()
		payload, _ := json.Marshal(action)
		req := httptest.NewRequest("POST", CIWorkerPath, bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+row.Token)
		req.Header.Set("Content-Type", "application/json")
		if header {
			req.Header.Set(ciWindowsHeader, "1")
		}
		rep := httptest.NewRecorder()
		f.mux.ServeHTTP(rep, req)
		if rep.Code != want {
			t.Fatalf("%s got %d, want %d: %s", action["action"], rep.Code, want, rep.Body)
		}
		var out map[string]string
		if want == 200 {
			if e := json.Unmarshal(rep.Body.Bytes(), &out); e != nil {
				t.Fatal(e)
			}
		}
		return out
	}
	claim := map[string]string{"action": "claim"}
	worker(false, claim, 409)
	native.run(work, "--remote", "branch", "unprotect", tip.ID)
	worker(true, claim, 204)
	var j cijob.Job
	if err := f.orm.Take(&j, "runner_id=?", row.ID).Error; err != nil || j.State != "cancelled" || j.Lease != "" {
		t.Fatal("unprotected queued job was not cancelled")
	}
	native.commit(work, "README.md", "Second pin")
	currentHead := func() string {
		t.Helper()
		b, ok := branchFromInfo(parseLoreEvents(native.run(work, "--remote", "branch", "info", tip.ID)), tip.ID)
		if !ok {
			t.Fatal("missing live native tip")
		}
		return b.Revision
	}
	input["revision"] = currentHead()
	native.run(work, "--remote", "branch", "protect", tip.ID)
	f.request(t, "POST", jobs, owner, input, 201)
	native.run(work, "--remote", "branch", "unprotect", tip.ID)
	native.commit(work, "README.md", "Third pin")
	native.run(work, "--remote", "branch", "protect", tip.ID)
	worker(true, claim, 204) // still protected but the queued revision is stale
	input["revision"] = currentHead()
	f.request(t, "POST", jobs, owner, input, 201)
	lease := worker(true, claim, 200)
	if lease["pipeline_protocol"] != ciWindowsPipeline || lease["pipeline_digest"] != fmt.Sprintf("%x", sha256.Sum256([]byte(plan))) || lease["revision"] != input["revision"] || lease["output_capability"] != "" || lease["lease"] == "" {
		t.Fatalf("incorrect scoped lease: %v", lease)
	}
	proof := map[string]string{"action": "heartbeat", "id": lease["id"], "lease": lease["lease"]}
	worker(false, proof, 409)
	worker(true, proof, 204)
	native.run(work, "--remote", "branch", "unprotect", tip.ID)
	worker(true, proof, 409)
	proof["action"] = "finish"
	proof["result"] = "success"
	worker(true, proof, 409)
	proof["result"] = "failure"
	worker(true, proof, 204)
}
