package repoapi

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

func TestRepositoryDeletionRemovesOnlyItsCustomIssueFieldData(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "issue-fields-cleanup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	repoMux, issueMux := http.NewServeMux(), http.NewServeMux()
	server := RegisterWithOptions(repoMux, db, testUserID, nil, Options{Root: t.TempDir()})
	issueapi.Register(issueMux, db, testUserID)
	makeRepo := func() string {
		t.Helper()
		repo, _ := insertActiveRepository(t, db, seed, "private")
		issue := uuid.NewString()
		if _, err := db.Exec(`INSERT INTO issues(id,repository_id,author_id,title,body,state,created_at) VALUES (?,?,?,'test','','open',?)`, issue, repo, seed.OwnerID, nowTimestamp()); err != nil {
			t.Fatal(err)
		}
		base := "/api/v1/repos/" + repo
		created := request(t, issueMux, "POST", base+"/issue-fields", seed.OwnerID, map[string]any{
			"name": "Target", "kind": "select", "choices": []map[string]string{{"label": "Linux"}},
		})
		if created.Code != 201 {
			t.Fatalf("create field: %d %s", created.Code, created.Body)
		}
		field := decode[struct {
			ID      string
			Choices []struct{ ID string }
		}](t, created)
		set := request(t, issueMux, "PUT", base+"/issues/"+issue+"/fields/"+field.ID, seed.OwnerID,
			map[string]any{"definition_revision": 1, "revision": 0, "value": field.Choices[0].ID})
		if set.Code != 200 {
			t.Fatalf("set field: %d %s", set.Code, set.Body)
		}
		return repo
	}
	remove, keep := makeRepo(), makeRepo()
	if err := server.deleteRepositoryMetadata(t.Context(), remove); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"issue_field_values", "issue_field_definitions", "issue_field_choices", "issues"} {
		for repo, want := range map[string]int{remove: 0, keep: 1} {
			var rows int
			if err := db.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE repository_id=?", repo).Scan(&rows); err != nil || rows != want {
				t.Fatalf("%s for repo %s: %d want %d (%v)", table, repo, rows, want, err)
			}
		}
	}
}
