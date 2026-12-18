package repoapi

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
	"github.com/google/uuid"
)

func TestPinnedRootOwnFileDistinguishesMissingFromReadFailure(t *testing.T) {
	for _, filename := range []string{codeOwnersFilename, ".sourcelab-ci.yml"} {
		t.Run(filename, func(t *testing.T) {
			begin := loreEvent{TagName: "repositoryDumpBegin", Data: []byte(`{"Repository":"native","Revision":"revision"}`)}
			end := loreEvent{TagName: "repositoryDumpEnd", Data: []byte(`{}`)}
			done := loreEvent{TagName: "complete", Data: []byte(`{"Status":0}`)}
			file := func(name string, flags, size int) loreEvent {
				return loreEvent{TagName: "repositoryStateDumpNode", Data: []byte(fmt.Sprintf(`{"Name":%q,"Flags":%d,"Size":%d,"Mode":420,"TypeData":"addr abc"}`, name, flags, size))}
			}
			for _, tc := range []struct {
				name            string
				events          []loreEvent
				present, failed bool
			}{
				{"genuinely absent", []loreEvent{begin, file("other.txt", 0, 1), end, done}, false, false},
				{"regular file", []loreEvent{begin, file(filename, 0, 8), end, done}, true, false},
				{"wrong repository", []loreEvent{{TagName: begin.TagName, Data: []byte(`{"Repository":"different","Revision":"revision"}`)}, end, done}, false, true},
				{"wrong revision", []loreEvent{{TagName: begin.TagName, Data: []byte(`{"Repository":"native","Revision":"different"}`)}, end, done}, false, true},
				{"incomplete", []loreEvent{begin, end}, false, true},
				{"failed completion", []loreEvent{begin, end, {TagName: "complete", Data: []byte(`{"Status":1}`)}}, false, true},
				{"directory", []loreEvent{begin, file(filename+"/", 0, 8), end, done}, false, true},
				{"link", []loreEvent{begin, file(filename, 2, 8), end, done}, false, true},
				{"oversized", []loreEvent{begin, file(filename, 0, 33<<10), end, done}, false, true},
				{"duplicate", []loreEvent{begin, file(filename, 0, 8), file(filename, 0, 8), end, done}, false, true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					size, found, err := pinnedRootOwnFile(tc.events, "native", "revision", filename, 32<<10)
					if (err != nil) != tc.failed || (!tc.failed && (found != tc.present || found && size != 8)) {
						t.Fatalf("size=%d found=%t err=%v", size, found, err)
					}
					if filename != ".sourcelab-ci.yml" {
						return
					}
					e := normalizeError(classifyPinnedPipelineMissing(tc.events, "native", "revision", nil))
					want := http.StatusServiceUnavailable
					if !tc.failed && !tc.present {
						want = http.StatusNotFound
					}
					if e.status != want {
						t.Fatalf("status=%d want=%d", e.status, want)
					}
					if z := normalizeError(classifyPinnedPipelineMissing(tc.events, "native", "revision", errors.New("command failed"))); z.status != http.StatusServiceUnavailable {
						t.Fatalf("command error status=%d", z.status)
					}
				})
			}
		})
	}
}

func TestOfficialPipelineAbsenceIsVerified(t *testing.T) {
	f := newNativeMergeTrial(t)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	fixture := newCISharedAdminFixture(t)
	actor := fixture.seed.OwnerID
	server := fixture.s
	server.lore, server.root, server.remote = cli, f.root, strings.TrimSuffix(f.remoteURL, "/owner/native-merge")
	server.issueRunnerCheckoutToken = func(context.Context, string) (string, error) { return "fixture-checkout-token", nil }
	server.tokens = TokenProviderFunc(func(context.Context, string) (string, error) { return "", nil })
	fixture.mux = http.NewServeMux()
	server.registerCIQueue(fixture.mux)
	root := uuid.NewString()
	workspace := filepath.Join(f.root, root)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	raw, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	native := hex.EncodeToString(raw)
	repo := &repository{StorageID: root, LoreRepositoryID: &native}
	f.commit(workspace, "README.md", "# Fixture")
	empty := f.get(workspace, "main", false).Latest
	if _, err := server.readPinnedPipeline(t.Context(), repo, actor, empty); err == nil || normalizeError(err).status != http.StatusNotFound {
		t.Fatalf("valid pinned absence was not classified: %v", err)
	}
	wrong := strings.Repeat("0", 64)
	if wrong == empty {
		wrong = strings.Repeat("1", 64)
	}
	if _, err := server.readPinnedPipeline(t.Context(), repo, actor, wrong); err == nil || normalizeError(err).status == http.StatusNotFound {
		t.Fatalf("unavailable pin reported genuine absence: %v", err)
	}
	f.commit(workspace, pipeline.Filename, "version: 1\nsteps: [[echo, hello]]\n")
	configured := f.get(workspace, "main", false).Latest
	if got, err := server.readPinnedPipeline(t.Context(), repo, actor, configured); err != nil || got.Plan.Version != 1 {
		t.Fatalf("configured pipeline read: %v / %v", got.Plan.Version, err)
	}
	if _, err := server.readPinnedPipeline(t.Context(), repo, actor, empty); err == nil || normalizeError(err).status != http.StatusNotFound {
		t.Fatalf("reading old revision followed new tip: %v", err)
	}
	if err := server.checkSerialPipelineApproval(t.Context(), repo, actor, empty); err != nil {
		t.Fatalf("verified absence should admit serial jobs: %v", err)
	}
	f.commit(workspace, pipeline.Filename, "version: 2\nstages: [deploy]\njobs:\n  - name: publish\n    stage: deploy\n    requires_approval: true\n    steps: [[echo, publish]]\n")
	gated := f.get(workspace, "main", false).Latest
	if err := server.checkSerialPipelineApproval(t.Context(), repo, actor, gated); !errors.Is(err, errCIPipelineApprovalRequired) {
		t.Fatalf("the exact gated revision must not enter the serial queue: %v", err)
	}
	plan, err := server.readPinnedPipeline(t.Context(), repo, actor, gated)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plan.newDAGRun(uuid.NewString(), uuid.NewString(), native, native, gated); !errors.Is(err, errCIPipelineApprovalRequired) {
		t.Fatalf("existing DAG protocol must not admit the gated graph: %v", err)
	}

	f.commit(workspace, pipeline.Filename, "version: 3\nstages: [build]\njobs: [{name: Compile, stage: build, cache_key: build-v1, steps: [[echo, cache]]}]\n")
	cached := f.get(workspace, "main", false).Latest

	fixture.exec(t, "UPDATE repositories SET storage_id=?, lore_repository_id=?, lore_remote_name='owner/native-merge' WHERE id=?", root, native, fixture.repoID)
	tip := f.get(workspace, "main", true)
	now := time.Now().Unix()
	queue := func(revision, actorID string, seq int64) string {
		t.Helper()
		id := uuid.NewString()
		row := cijob.PoolRun{ID: id, RepositoryID: fixture.repoID, NativeID: native, ActorID: actorID,
			Branch: tip.ID, Revision: revision, State: "queued", Created: now + seq}
		if err := fixture.orm.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
		return id
	}
	unattributed := queue(empty, "", 0)
	forbidden := queue(gated, actor, 1)
	projectOK := queue(empty, actor, 2)
	sharedOK := queue(configured, actor, 3)
	// Old releases recorded successful approval checks on both ordinary and
	// cached serial requests. Only an exact pinned recheck can distinguish them.
	cachedV1 := queue(cached, actor, 4)
	for _, id := range []string{sharedOK, cachedV1} {
		if err := fixture.orm.Model(&cijob.PoolRun{}).Where("id=?", id).Update("serial_approval_policy", ciSerialApprovalOnlyPolicy).Error; err != nil {
			t.Fatal(err)
		}
	}
	base := "/api/v1/repos/" + fixture.repoID
	reg := func(path string, body any) string {
		t.Helper()
		var result struct{ Token string }
		if err := json.Unmarshal([]byte(fixture.request(t, "POST", base+path, actor, body, 201)), &result); err != nil || result.Token == "" {
			t.Fatalf("runner registration: %v", err)
		}
		return result.Token
	}
	send := func(token string, data map[string]string, expected int) *httptest.ResponseRecorder {
		t.Helper()
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest("POST", CIPoolWorkerPath, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		fixture.mux.ServeHTTP(rec, req)
		if rec.Code != expected {
			t.Fatalf("%s returned %d, want %d: %s", data["action"], rec.Code, expected, rec.Body)
		}
		return rec
	}
	projectToken := reg("/ci-pool-runners", map[string]any{"name": "Legacy project", "expires_in_days": 1})
	sharedToken := reg("/ci-shared-runners", ciSharedRunnerInput{Name: "Shared Docker", Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true, ExpiresInDays: 1})
	for _, mode := range []struct {
		token, expected string
		data            map[string]string
	}{
		{projectToken, projectOK, map[string]string{"action": "claim"}},
		{sharedToken, sharedOK, map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64"}},
	} {
		var assignment struct{ ID, Lease string }
		r := send(mode.token, mode.data, 200)
		if err := json.Unmarshal(r.Body.Bytes(), &assignment); err != nil || assignment.ID != mode.expected || assignment.Lease == "" {
			t.Fatalf("wrong recovered assignment: %s (%v)", r.Body, err)
		}
		if mode.token == sharedToken {
			// Simulate an already-issued ordinary pre-upgrade lease. It
			// must retain checkout/finish without creating another claim.
			if err := fixture.orm.Model(&cijob.PoolRun{}).Where("id=?", assignment.ID).Update("serial_approval_policy", ciSerialApprovalOnlyPolicy).Error; err != nil {
				t.Fatal(err)
			}
			send(mode.token, map[string]string{"action": "checkout", "id": assignment.ID, "lease": assignment.Lease}, 200)
		}
		send(mode.token, map[string]string{"action": "finish", "id": assignment.ID, "lease": assignment.Lease, "result": "success"}, 204)
	}
	send(projectToken, map[string]string{"action": "claim"}, 204)
	for id, decision := range map[string]int{unattributed: 0, forbidden: ciSerialApprovalBlocked, cachedV1: ciSerialCacheBlocked} {
		var row cijob.PoolRun
		if err := fixture.orm.Where("id=?", id).Take(&row).Error; err != nil || row.Attempts != 0 || row.SerialApprovalPolicy != decision {
			t.Fatalf("unverified run admitted or misclassified: %v %+v", err, row)
		}
	}

}
