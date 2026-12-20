package workdirectory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workdirectory"
)

func TestTeamRepositoryArchiveFilterAndConcealment(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	const now = "2026-12-17T00:00:00Z"
	for _, user := range []string{"owner", "reader", "collaborator", "outsider"} {
		exec("INSERT INTO users (id,username,email,password_hash,created_at) VALUES (?,?,?,'x',?)", user, "account-"+user, user+"@example.test", now)
	}
	for _, team := range []string{"tools", "another"} {
		exec("INSERT INTO teams (id,slug,name,created_at) VALUES (?,?,?,?)", team, "team-"+team, team, now)
		exec("INSERT INTO projects (id,team_id,slug,name,created_at) VALUES (?,?,?,'Project',?)", team+"-default", team, "default", now)
	}
	exec("INSERT INTO memberships (id,team_id,user_id,role,created_at) VALUES ('membership','tools','reader','guest',?)", now)
	create := func(id, project, slug, visible, provisioning string, archived bool) {
		exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,provisioning_state,archived,lore_remote_name,created_at)
			VALUES (?,?,?,'owner',?,?,?,?,?,?)`, id, project, "storage-"+id, slug, visible, provisioning, archived, "native-"+id, now)
	}
	for i := 0; i < 60; i++ {
		slug := fmt.Sprintf("releases-%02d", i)
		visibility := "private"
		if i == 1 {
			visibility = "public"
		}
		create(slug, "tools-default", slug, visibility, "active", i%2 == 1)
	}
	create("deleting", "tools-default", "a-deleting", "public", "deleting", true)
	create("foreign", "another-default", "a-foreign", "public", "active", true)
	exec("INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES ('edge','releases-01','collaborator','admin',?)", now)
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	workdirectory.Register(mux, orm, func(r *http.Request) (string, error) { return r.Header.Get("Test-User"), nil })

	type row struct {
		ID       string
		Href     string
		State    string
		Archived *bool
	}
	type page struct {
		Items         []row
		NextOffset    *int   `json:"next_offset"`
		ArchiveFilter string `json:"archive_filter"`
	}
	list := func(actor string, query string, status int) page {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "/api/v1/user/work/directory?"+query, nil)
		r.Header.Set("Test-User", actor)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != status || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s: got %d cache=%q: %s", query, w.Code, w.Header().Get("Cache-Control"), w.Body)
		}
		var result page
		if status == http.StatusOK {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}

	const team = "view=team&id=tools"
	t.Run("all is the unchanged default", func(t *testing.T) {
		legacy := list("reader", team, 200)
		explicit := list("reader", team+"&archive=all", 200)
		if legacy.ArchiveFilter != "all" || explicit.ArchiveFilter != "all" || len(legacy.Items) != 25 || len(explicit.Items) != 25 ||
			legacy.NextOffset == nil || *legacy.NextOffset != 25 {
			t.Fatalf("default and explicit all: %+v / %+v", legacy, explicit)
		}
		for i, item := range legacy.Items {
			expect := fmt.Sprintf("releases-%02d", i)
			if item.ID != expect || item.Href != "/account-owner/"+expect || item.Archived == nil || *item.Archived != (i%2 == 1) ||
				item.ID != explicit.Items[i].ID {
				t.Fatalf("mixed page row %d: %+v", i, item)
			}
		}
		if legacy.Items[0].State != "private" || legacy.Items[1].State != "public" {
			t.Fatalf("archive status must not overwrite visibility: %+v", legacy.Items[:2])
		}
	})
	for _, archive := range []string{"active", "archived"} {
		t.Run(archive+" is applied before offset and limit", func(t *testing.T) {
			first := list("reader", team+"&archive="+archive, 200)
			last := list("reader", team+"&archive="+archive+"&offset=25", 200)
			if first.ArchiveFilter != archive || last.ArchiveFilter != archive ||
				len(first.Items) != 25 || len(last.Items) != 5 || first.NextOffset == nil || *first.NextOffset != 25 || last.NextOffset != nil {
				t.Fatalf("filtered pages: %+v / %+v", first, last)
			}
			archived := archive == "archived"
			remainder := 0
			if archived {
				remainder = 1
			}
			for i, item := range append(first.Items, last.Items...) {
				if item.ID != fmt.Sprintf("releases-%02d", i*2+remainder) || item.Archived == nil || *item.Archived != archived {
					t.Fatalf("filtered order/status at row %d: %+v", i, item)
				}
			}
		})
	}
	t.Run("only current Team members can list repositories", func(t *testing.T) {
		list("", team+"&archive=archived", 401)
		list("reader", team+"&archive=unexpected", 400)
		for _, actor := range []string{"owner", "collaborator", "outsider"} {
			for _, archive := range []string{"all", "active", "archived"} {
				got := list(actor, team+"&archive="+archive, 200)
				if got.Items == nil || len(got.Items) != 0 || got.NextOffset != nil {
					t.Fatalf("%s may not discover %s Team repositories: %+v", actor, archive, got)
				}
			}
		}
		notFound := list("reader", "view=team&id=unavailable&archive=archived", 200)
		if len(notFound.Items) != 0 || notFound.NextOffset != nil || notFound.ArchiveFilter != "archived" {
			t.Fatalf("unknown Team is concealed: %+v", notFound)
		}
		exec("DELETE FROM memberships WHERE id = 'membership'")
		if revoked := list("reader", team+"&archive=archived&offset=25", 200); len(revoked.Items) != 0 || revoked.NextOffset != nil {
			t.Fatalf("former member should see no later pages: %+v", revoked)
		}
	})
	if got := list("reader", "view=teams&archive=archived", 200); got.ArchiveFilter != "" {
		t.Fatalf("the Team repo filter should not change unrelated views: %+v", got)
	}
}
