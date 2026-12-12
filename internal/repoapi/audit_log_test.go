package repoapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

type auditTestPage struct {
	Items []repositoryAuditItem
	Next  *int `json:"next_offset"`
}

func TestRepositoryAuditRecordsSuccessfulActionsWithoutPayload(t *testing.T) {
	db := newAuditTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	publicID, _ := insertActiveRepository(t, db, seed, "public")
	const secret = "test-credential-never-in-audit"
	const description = "confidential repository description"
	const tokenName = "confidential access token name"
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir(), IssueRepositoryToken: func(string, string, string, time.Time) (string, error) { return secret, nil }})
	base := "/api/v1/repos/" + repoID
	path := base + "/audit-log"
	if got := request(t, mux, http.MethodGet, path, "", nil); got.Code != 401 {
		t.Fatalf("anonymous: %d", got.Code)
	}
	if got := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); got.Code != 404 {
		t.Fatalf("private outsider: %d", got.Code)
	}
	if got := request(t, mux, http.MethodGet, "/api/v1/repos/"+publicID+"/audit-log", seed.OutsiderID, nil); got.Code != 403 {
		t.Fatalf("public outsider: %d", got.Code)
	}
	hit := func(method, suffix string, body any, status int) {
		t.Helper()
		got := request(t, mux, method, base+suffix, seed.OwnerID, body)
		if got.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, suffix, got.Code, status, got.Body)
		}
	}
	hit(http.MethodPatch, "", map[string]string{"visibility": "invalid"}, 422)
	hit(http.MethodPatch, "", map[string]string{"description": description}, 200)
	hit(http.MethodPost, "/archive", nil, 200)
	hit(http.MethodPost, "/archive", nil, 200)
	hit(http.MethodPost, "/unarchive", nil, 200)
	hit(http.MethodPost, "/collaborators", map[string]string{"user_id": seed.OutsiderID, "role": "read"}, 201)
	if got := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); got.Code != 403 {
		t.Fatalf("read collaborator: %d", got.Code)
	}
	hit(http.MethodPatch, "/collaborators/"+seed.OutsiderID, map[string]string{"role": "write"}, 200)
	hit(http.MethodDelete, "/collaborators/"+seed.OutsiderID, nil, 204)
	hit(http.MethodPatch, "/pull-settings", map[string]int{"minimum_approvals": 1}, 200)
	rec := request(t, mux, http.MethodPost, base+"/access-tokens", seed.OwnerID, map[string]any{"name": tokenName, "expires_in_days": 1})
	if rec.Code != 201 {
		t.Fatalf("create token: %d %s", rec.Code, rec.Body)
	}
	id := decode[struct{ ID string }](t, rec).ID
	hit(http.MethodDelete, "/access-tokens/"+id, nil, 204)
	hit(http.MethodDelete, "/access-tokens/"+id, nil, 404)
	hit(http.MethodPost, "/transfer", map[string]string{"user_id": seed.OutsiderID}, 200)
	rec = request(t, mux, http.MethodGet, path, seed.OutsiderID, nil)
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("new owner: %d %s", rec.Code, rec.Body)
	}
	for _, value := range []string{secret, description, tokenName, id} {
		if strings.Contains(rec.Body.String(), value) {
			t.Fatal("audit leaked mutation payload")
		}
	}
	var actions []string
	got := decode[auditTestPage](t, rec)
	for _, event := range got.Items {
		if event.ActorID != seed.OwnerID || event.Actor != "owner" {
			t.Fatalf("invalid actor: %+v", event)
		}
		if _, err := time.Parse(time.RFC3339Nano, event.OccurredAt); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, event.Action)
	}
	want := []string{"transfer", "revoke_access_token", "create_access_token", "update_pull_settings", "remove_collaborator", "update_collaborator", "add_collaborator", "unarchive", "archive", "update_settings"}
	if !slices.Equal(actions, want) || got.Next != nil {
		t.Fatalf("got %v want %v", actions, want)
	}
}

func TestRepositoryAuditMutationRollsBackIfAppendFails(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	if _, err := db.Exec("DROP TABLE repository_audit_events"); err != nil {
		t.Fatal(err)
	}
	mux := newTestMux(t, db, nil, t.TempDir())
	got := request(t, mux, http.MethodPost, "/api/v1/repos/"+id+"/archive", seed.OwnerID, nil)
	if got.Code != 500 {
		t.Fatalf("mutation reported success without audit: %d %s", got.Code, got.Body)
	}
	var archived bool
	if err := db.QueryRow("SELECT archived FROM repositories WHERE id=?", id).Scan(&archived); err != nil || archived {
		t.Fatalf("archive mutation was not rolled back: %v %v", archived, err)
	}
}

func TestRepositoryAuditIndexAndPagination(t *testing.T) {
	db := newAuditTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seed, "private")
	other, _ := insertActiveRepository(t, db, seed, "public")
	const stamp = "2026-12-08T01:00:00.000000001Z"
	var columns []string
	rows, err := db.Query("PRAGMA index_info('idx_repo_audit_page')")
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var seq, col int
		var name string
		if err := rows.Scan(&seq, &col, &name); err != nil {
			t.Fatal(err)
		}
		columns = append(columns, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	if !slices.Equal(columns, []string{"repository_id", "occurred_at", "id"}) {
		t.Fatalf("wrong index columns: %v", columns)
	}
	missingActor := uuid.NewString()
	insert := func(repo, event, actor string) {
		t.Helper()
		_, err := db.Exec("INSERT INTO repository_audit_events (id,repository_id,actor_id,action,occurred_at) VALUES (?,?,?,'archive',?)", event, repo, actor, stamp)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := range 26 {
		insert(id, fmt.Sprintf("00000000-0000-4000-8000-%012d", i), missingActor)
	}
	insert(other, uuid.NewString(), seed.OwnerID)
	mux := newTestMux(t, db, nil, t.TempDir())
	base := "/api/v1/repos/" + id + "/audit-log"
	for _, bad := range []string{"?offset=-1", "?offset=10001", "?offset=1&offset=2"} {
		if rec := request(t, mux, http.MethodGet, base+bad, seed.OwnerID, nil); rec.Code != 400 {
			t.Fatalf("invalid offset %q: %d", bad, rec.Code)
		}
	}
	get := func(query string) auditTestPage {
		t.Helper()
		rec := request(t, mux, http.MethodGet, base+query, seed.OwnerID, nil)
		if rec.Code != 200 {
			t.Fatalf("page: %d %s", rec.Code, rec.Body)
		}
		return decode[auditTestPage](t, rec)
	}
	first := get("")
	if len(first.Items) != 25 || first.Next == nil || *first.Next != 25 || !strings.HasSuffix(first.Items[0].ID, "25") ||
		first.Items[0].Actor != "" || first.Items[0].ActorID != missingActor {
		t.Fatalf("bad first audit page: %+v", first)
	}
	second := get("?offset=25")
	if len(second.Items) != 1 || second.Next != nil || !strings.HasSuffix(second.Items[0].ID, "00") {
		t.Fatalf("bad second audit page: %+v", second)
	}
}

func newAuditTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "audit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	return db
}
