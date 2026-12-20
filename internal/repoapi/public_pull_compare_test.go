package repoapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/google/uuid"
)

func TestOfficialPublicPullCompareReadsColdPins(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	db := newUsageTestDB(t)
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	native := &usageNativeProbe{CLI: cli}
	tokens := &usageProbeTokens{actor: seed.OwnerID}
	server := RegisterWithOptions(mux, db, testUserID, native, Options{Root: f.root, Tokens: tokens, ServiceContext: t.Context(), ManagedPublicCode: true, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	rec := request(t, mux, "POST", "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID, map[string]string{"slug": "native-merge", "visibility": "public"})
	if rec.Code != 201 {
		t.Fatalf("create: %s", rec.Body)
	}
	id := decode[repositoryResponse](t, rec).ID
	var storage, nativeID string
	if err := db.QueryRow("SELECT storage_id,lore_repository_id FROM repositories WHERE id=?", id).Scan(&storage, &nativeID); err != nil {
		t.Fatal(err)
	}
	tokens.repository, tokens.native = id, nativeID
	// Push both revisions from another checkout; the API checkout is never
	// switched, fetched or seeded with the new branch's private workspace.
	f.commit(filepath.Join(f.root, storage), "seed.txt", "initial repository\n")
	dir := f.clone("writer", "main")
	f.commit(dir, "review.txt", "old contents\n")
	target := f.get(dir, "main", false)
	f.run(dir, "branch", "create", "topic", "--scope", "default")
	f.run(dir, "branch", "switch", "topic")
	f.commit(dir, "review.txt", "new contents\n")
	source := f.get(dir, "topic", false)
	pull := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_requests(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES(?,?,?,'public pull','','open','topic','main',?,?,?,?,?,?)`, pull, id, seed.OwnerID, nowTimestamp(), nowTimestamp(), source.ID, target.ID, target.Latest, source.Latest); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/public/repositories/" + id + "/pulls/" + pull + "/compare"
	get := func(path string, code int) string {
		t.Helper()
		r := request(t, mux, "GET", path, "", nil)
		if r.Code != code {
			t.Fatalf("%s: %d %s; stock commands %v", path, r.Code, r.Body, native.calls)
		}
		return r.Body.String()
	}
	result := get(path, 200)
	if !strings.Contains(result, "+new contents") || !strings.Contains(result, "-old contents") || !strings.Contains(result, source.Latest) || !strings.Contains(result, target.Latest) || strings.Contains(result, "fixture-scoped-token") || !tokens.issued || !tokens.released {
		t.Fatalf("unverified guest diff: %s; commands %v", result, native.calls)
	}
	total := len(native.calls)
	if get(path, 200) != result || len(native.calls) != total {
		t.Fatal("immutable guest patch was not shared")
	}
	// The review remains the exact saved comparison even after its source is archived.
	f.run(dir, "branch", "switch", "main")
	f.run(dir, "--remote", "branch", "archive", source.ID)
	if _, err := db.Exec("UPDATE pull_requests SET state='closed' WHERE id=?", pull); err != nil {
		t.Fatal(err)
	}
	server.publicCode.invalidate(branchUpdateKey{native: nativeID, branch: source.ID})
	if got := get(path, 200); got != result {
		t.Fatal("closed PR lost its original pinned comparison")
	}
	total = len(native.calls)
	get(path+"?head="+source.Latest, 422)
	get(strings.Replace(path, id, uuid.NewString(), 1), 404)
	for _, q := range []string{"UPDATE repositories SET pulls_enabled=FALSE WHERE id=?", "UPDATE repositories SET visibility='private', pulls_enabled=TRUE WHERE id=?", "UPDATE repositories SET visibility='public',provisioning_state='failed' WHERE id=?"} {
		if _, err := db.Exec(q, id); err != nil {
			t.Fatal(err)
		}
		get(path, 404)
	}
	if len(native.calls) != total {
		t.Fatal("withdrawn or unrelated PR opened a native lease")
	}
}

func TestPublicPullPatchesExcludeLinkedContent(t *testing.T) {
	pins := publicComparisonPins{Source: strings.Repeat("a", 32), Target: strings.Repeat("b", 32), Head: strings.Repeat("c", 64), Base: strings.Repeat("d", 64)}
	cli := &publicCodeTestCLI{fakeCLI: &fakeCLI{}}
	const native = "exact-native"
	calls := 0
	cli.runScoped = func(args []string) (string, error) {
		calls++
		pin := argValue(args, "--revision")
		if pin != pins.Target+"@"+pins.Base && pin != pins.Source+"@"+pins.Head {
			return "", fmt.Errorf("unexpected pin %q", pin)
		}
		if strings.Contains(strings.Join(args, " "), "--path=") {
			return "", fmt.Errorf("descended into a linked tree")
		}
		return fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"repository":%q,"revision":%q}}
{"tagName":"repositoryStateDumpNode","data":{"name":"visible.txt","mode":420,"flags":0,"size":7,"typeData":"addr x"}}
{"tagName":"repositoryStateDumpNode","data":{"name":"vendor/","mode":0,"flags":2,"size":0,"typeData":"link foreign"}}
{"tagName":"repositoryDumpEnd","data":{}}
{"tagName":"complete","data":{"status":0}}`, native, strings.Split(pin, "@")[1]), nil
	}
	s := &Server{lore: cli}
	events := []loreEvent{{"revisionDiffFile", json.RawMessage(`{"action":"move","path":"visible.txt","fromPath":"vendor/secret.txt"}`)},
		{"fileDiff", json.RawMessage(`{"action":"keep","path":"vendor/secret.txt","patch":"unpublished content"}`)},
		{"fileDiff", json.RawMessage(`{"action":"move","path":"visible.txt","patch":"unpublished content"}`)},
		{"fileDiff", json.RawMessage(`{"action":"keep","path":"visible.txt","patch":"public edit"}`)}}
	got, moves, err := s.ownedComparisonPatches(t.Context(), publicCodeReader{Token: "fixture-read-only", Native: native}, pins, events)
	if err != nil || len(moves) != 0 || len(got) != 1 || !strings.Contains(string(got[0].Data), "public edit") || calls != 2 {
		t.Fatalf("incorrect scoped patch set (reads %d): %v %v", calls, got, err)
	}
}
