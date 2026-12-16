package repoapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

const (
	pullFeature     = "01a25125ecb1736bacbd6e0bb90b2095"
	pullMain        = "e726318bbc3fd75ac8733a7e030cc35b"
	pullSame        = "dddddddddddddddddddddddddddddddd"
	pullArchived    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	pullEmpty       = "cccccccccccccccccccccccccccccccc"
	pullFeatureHash = "e922c5d6dd49a42c0ff95c274bf5f61b445d6163da62d754c2950d3e123de657"
	pullMainHash    = "bdaf271ccdb6305b2944dbcf7be11f62d294fd88f6067f9fee7f93c683dae0e8"
)

func pullFixtureEvents() string {
	entry := func(id, name, category, latest string, archived bool) string {
		return fmt.Sprintf(`{"tagName":"branchListEntry","data":{"location":"local","id":%q,"name":%q,"category":%q,"latest":%q,"archived":%t}}`, id, name, category, latest, archived)
	}
	return strings.Join([]string{
		"diagnostic outside JSON",
		`{"tagName":"branchListBegin","data":{"location":"local"}}`,
		entry(pullFeature, "add-file", "feature", pullFeatureHash, false),
		entry(pullMain, "main", "", pullMainHash, false),
		entry(pullSame, "same-base", "", pullMainHash, false),
		entry(pullArchived, "archived", "", pullFeatureHash, true),
		entry(pullEmpty, "empty", "", strings.Repeat("0", 64), false),
		entry("eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "bad-hash", "", strings.Repeat("z", 64), false),
		entry("ffffffffffffffffffffffffffffffff", strings.Repeat("a", 256), "", pullFeatureHash, false),
		`{"tagName":"branchListEntry","data":{}}`,
		`{"tagName":"branchListEnd","data":{"location":"local","count":9}}`,
		`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":"","traceLocations":[]}}}`,
	}, "\n")
}

func TestPullBranchesAndCreate(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, storage := insertActiveRepository(t, db, seed, "private")
	root := t.TempDir()
	cli := &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
		if !offline || dir != filepath.Join(root, storage) || strings.Join(args, " ") != "--json branch list" {
			t.Fatalf("unexpected native request: %q %t %v", dir, offline, args)
		}
		return pullFixtureEvents(), nil
	}}
	mux := newTestMux(t, db, cli, root)
	base := "/api/v1/repos/" + id
	rec := request(t, mux, http.MethodGet, base+"/pull-branches", seed.OwnerID, nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("list status/header/body: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	branches := decode[[]pullBranch](t, rec)
	if len(branches) != 3 || branches[0] != (pullBranch{ID: pullFeature, Name: "add-file", Category: "feature", Latest: pullFeatureHash}) ||
		branches[1] != (pullBranch{ID: pullMain, Name: "main", Latest: pullMainHash}) || branches[2].ID != pullSame {
		t.Fatalf("unexpected branches: %+v", branches)
	}
	const description = "A **real** description.\n"
	rec = request(t, mux, http.MethodPost, base+"/pulls", seed.OwnerID, map[string]string{
		"title": "  Add file  ", "description": description, "source": pullFeature, "target": pullMain,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status/body: %d %s", rec.Code, rec.Body)
	}
	createdID := decode[map[string]string](t, rec)["id"]
	if _, err := uuid.Parse(createdID); err != nil {
		t.Fatalf("invalid created ID %q: %v", createdID, err)
	}
	var owner, repository, title, body, state, source, target, created, updated string
	if err := db.QueryRow(`SELECT author_id, repository_id,title,description,state,source_branch,target_branch,created_at,updated_at FROM pull_requests WHERE id=?`, createdID).Scan(&owner, &repository, &title, &body, &state, &source, &target, &created, &updated); err != nil {
		t.Fatal(err)
	}
	if owner != seed.OwnerID || repository != id || title != "Add file" || body != description || state != "open" || source != "feature/add-file" || target != "main" || created == "" || updated != created {
		t.Fatalf("unexpected persisted pull: %q", []string{owner, repository, title, body, state, source, target, created, updated})
	}
}

func TestPullCreationRollsBackIfComparisonVersionWriteFails(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	cli := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) { return pullFixtureEvents(), nil }}
	mux := newTestMux(t, db, cli, t.TempDir())
	if _, err := db.Exec(`CREATE TRIGGER reject_comparison BEFORE INSERT ON pull_comparison_versions BEGIN
		SELECT RAISE(ABORT,'injected test failure'); END`); err != nil {
		t.Fatal(err)
	}
	res := request(t, mux, http.MethodPost, "/api/v1/repos/"+repo+"/pulls", seed.OwnerID,
		map[string]string{"title": "Atomic comparison", "source": pullFeature, "target": pullMain})
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM pull_requests WHERE repository_id=?", repo).Scan(&count); err != nil || res.Code != http.StatusInternalServerError || count != 0 {
		t.Fatalf("partial PR committed: status %d count %d err %v", res.Code, count, err)
	}
}

func TestCreateDraftPullPersistsOpenStateAndRepositoryListing(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	cli := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) { return pullFixtureEvents(), nil }}
	mux := newTestMux(t, db, cli, t.TempDir())
	endpoint := "/api/v1/repos/" + id + "/pulls"
	rec := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]any{
		"title": "Draft changes", "description": "Early feedback", "source": pullFeature, "target": pullMain, "draft": true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatal(rec.Code, rec.Body)
	}
	created := decode[map[string]string](t, rec)["id"]
	res := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil)
	got := decode[struct{ Items []workbenchPull }](t, res)
	if res.Code != http.StatusOK || len(got.Items) != 1 || got.Items[0].ID != created || !got.Items[0].Draft || got.Items[0].State != "open" {
		t.Fatal(res.Code, res.Body)
	}
}

func TestPullCreationRejectsInvalidBranchesAndPayloads(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	cli := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) { return pullFixtureEvents(), nil }}
	mux := newTestMux(t, db, cli, t.TempDir())
	path := "/api/v1/repos/" + id + "/pulls"
	for _, tc := range []struct{ name, source, target, title, description string }{
		{"unknown source", "not-a-branch", pullMain, "Title", ""},
		{"branch label is not an ID", "feature/add-file", pullMain, "Title", ""},
		{"archived branch", pullArchived, pullMain, "Title", ""},
		{"unknown destination", pullFeature, "unknown", "Title", ""},
		{"uncommitted branch", pullEmpty, pullMain, "Title", ""},
		{"same branch", pullMain, pullMain, "Title", ""},
		{"same revision", pullSame, pullMain, "Title", ""},
		{"empty title", pullFeature, pullMain, " \t ", ""},
		{"too many title characters", pullFeature, pullMain, strings.Repeat("é", 256), ""},
		{"too many description bytes", pullFeature, pullMain, "Title", strings.Repeat("é", 16001)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := request(t, mux, http.MethodPost, path, seed.OwnerID, map[string]string{"title": tc.title, "description": tc.description, "source": tc.source, "target": tc.target})
			if rec.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
		})
	}
	for _, payload := range []string{`{"title":`, `{"title":"ok","unexpected":true}`, `{"title":"ok"} {"title":"trailing"}`, `{"title":"` + strings.Repeat("x", 80<<10) + `"}`} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(payload))
		req.Header.Set("X-Test-User", seed.OwnerID)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("bad payload accepted: %d %s", rec.Code, rec.Body)
		}
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM pull_requests").Scan(&count); err != nil || count != 0 {
		t.Fatalf("created %d pulls from invalid requests: %v", count, err)
	}
}

func TestPullEndpointPermissions(t *testing.T) {
	for _, tc := range []struct {
		name, visibility, caller, role, change string
		want                                   int
	}{
		{"anonymous", "private", "", "", "", 401},
		{"private outsider", "private", "outsider", "", "", 404},
		{"public outsider", "public", "outsider", "", "", 403},
		{"read collaborator", "private", "outsider", "read", "", 403},
		{"write collaborator", "private", "outsider", "write", "", 200},
		{"pulls disabled", "private", "owner", "", "pulls_enabled = 0", 403},
		{"archived", "private", "owner", "", "archived = 1", 403},
		{"still provisioning", "private", "owner", "", "provisioning_state = 'pending'", 404},
		{"invalid repository ID", "private", "owner", "", "", 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			seed := seedBase(t, db)
			id, _ := insertActiveRepository(t, db, seed, tc.visibility)
			if tc.role != "" {
				if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,?,?)`, uuid.NewString(), id, seed.OutsiderID, tc.role, nowTimestamp()); err != nil {
					t.Fatal(err)
				}
			}
			if tc.change != "" {
				if _, err := db.Exec("UPDATE repositories SET "+tc.change+" WHERE id = ?", id); err != nil {
					t.Fatal(err)
				}
			}
			caller := map[string]string{"owner": seed.OwnerID, "outsider": seed.OutsiderID}[tc.caller]
			if tc.want == 422 {
				id = "not-an-id"
			}
			cli := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) { return pullFixtureEvents(), nil }}
			mux := newTestMux(t, db, cli, t.TempDir())
			base := "/api/v1/repos/" + id
			get := request(t, mux, http.MethodGet, base+"/pull-branches", caller, nil)
			post := request(t, mux, http.MethodPost, base+"/pulls", caller, map[string]string{"title": "New pull", "source": pullFeature, "target": pullMain})
			wantPost, wantCalls := tc.want, 0
			if tc.want == 200 {
				wantPost, wantCalls = 201, 2
			}
			if get.Code != tc.want || post.Code != wantPost || len(cli.calls) != wantCalls {
				t.Fatalf("GET %d %s POST %d %s Lore calls %v", get.Code, get.Body, post.Code, post.Body, cli.calls)
			}
		})
	}
}

func TestPullBranchesRemoteCredentials(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, storage := insertActiveRepository(t, db, seed, "private")
	root := t.TempDir()
	const token = "fake-test-viewer-token"
	credentialFails, cliFails := false, false
	cli := &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
		if offline || dir != filepath.Join(root, storage) || strings.Join(args, " ") != "--json --access-token "+token+" --remote branch list" {
			t.Fatalf("unexpected remote arguments: %q %t %v", dir, offline, args)
		}
		if cliFails {
			return "", errors.New("Lore error containing " + token)
		}
		return pullFixtureEvents(), nil
	}}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: root, RemoteBaseURL: "lore://127.0.0.1:41337",
		Tokens: TokenProviderFunc(func(_ context.Context, userID string) (string, error) {
			if userID != seed.OwnerID {
				t.Fatalf("credentials requested for %q", userID)
			}
			if credentialFails {
				return "", errors.New("secret provider error " + token)
			}
			return token, nil
		}),
	})
	path := "/api/v1/repos/" + id + "/pull-branches"
	good := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if good.Code != 200 || len(decode[[]pullBranch](t, good)) != 3 || strings.Contains(good.Body.String(), token) {
		t.Fatalf("good response: %d %s", good.Code, good.Body)
	}
	cliFails = true
	bad := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if bad.Code != 503 || strings.Contains(bad.Body.String(), token) {
		t.Fatalf("failed Lore: %d %s", bad.Code, bad.Body)
	}
	credentialFails = true
	bad = request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if bad.Code != 503 || strings.Contains(bad.Body.String(), token) || len(cli.calls) != 2 {
		t.Fatalf("failed credentials: %d %s, %d Lore calls", bad.Code, bad.Body, len(cli.calls))
	}
}

func TestDeletedPullDoesNotReappearOnKeyedCreateRetry(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "retry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	nativeRequests := 0
	cli := &fakeCLI{run: func(context.Context, string, bool, []string) (string, error) {
		nativeRequests++
		return pullFixtureEvents(), nil
	}}
	mux := newTestMux(t, db, cli, t.TempDir())
	workqueue.Register(mux, db, testUserID)
	endpoint := "/api/v1/repos/" + repoID + "/pulls"
	payload := map[string]string{"title": "Keep the history", "source": pullFeature, "target": pullMain, "request_id": uuid.NewString()}
	create := func() *httptest.ResponseRecorder {
		return request(t, mux, http.MethodPost, endpoint, seed.OwnerID, payload)
	}
	created := create()
	if created.Code != http.StatusCreated {
		t.Fatal(created.Code, created.Body)
	}
	oldID := decode[map[string]string](t, created)["id"]
	reads := nativeRequests
	if retry := create(); retry.Code != http.StatusOK || decode[map[string]string](t, retry)["id"] != oldID || nativeRequests != reads {
		t.Fatal("live receipt no longer idempotent:", retry.Code, retry.Body)
	}
	work := "/api/v1/user/work/pulls/" + oldID
	if removed := request(t, mux, http.MethodDelete, work, seed.OwnerID, nil); removed.Code != http.StatusNoContent {
		t.Fatal(removed.Code, removed.Body)
	}
	if retry := create(); retry.Code != http.StatusConflict || !strings.Contains(retry.Body.String(), "deleted pull request") || nativeRequests != reads {
		t.Fatal("deleted receipt reused or reached Lore:", retry.Code, retry.Body, nativeRequests)
	}
	for _, suffix := range []string{"", "?state=open", "?state=closed", "?state=merged"} {
		list := request(t, mux, http.MethodGet, endpoint+suffix, seed.OwnerID, nil)
		if list.Code != http.StatusOK || len(decode[struct{ Items []workbenchPull }](t, list).Items) != 0 {
			t.Fatal("deleted pull resurfaced in repository list:", suffix, list.Code, list.Body)
		}
	}
	payload["request_id"] = uuid.NewString()
	if new := create(); new.Code != http.StatusCreated || decode[map[string]string](t, new)["id"] == oldID {
		t.Fatal("fresh submit did not create a separate pull:", new.Code, new.Body)
	}
}
