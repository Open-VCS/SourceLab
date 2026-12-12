package repoapi

import (
	"net/http"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/issueapi"
	"github.com/google/uuid"
)

func TestRepositoryDefaultLabelsSnapshotAndAssignment(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	previous, _ := insertActiveRepository(t, db, seed, "private")

	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, &remoteCLI{}, Options{Root: t.TempDir(), RemoteBaseURL: "lore://127.0.0.1:41337"})
	issues := http.NewServeMux()
	issueapi.Register(issues, db, testUserID)

	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	template := uuid.NewString()
	exec("INSERT INTO instance_default_labels (id,name,name_key,color,description) VALUES (?, 'Bug','bug','#445566','Initial description')", template)
	count := func(q string, args ...any) int {
		t.Helper()
		var n int
		if err := db.QueryRow(q, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := count("SELECT COUNT(*) FROM labels WHERE repository_id=?", previous); n != 0 {
		t.Fatalf("previous repository got defaults: %d", n)
	}
	create := func(slug string, status int) string {
		t.Helper()
		res := request(t, mux, http.MethodPost, "/api/v1/projects/"+seed.ProjectID+"/repos", seed.OwnerID,
			map[string]string{"slug": slug, "visibility": "private"})
		if res.Code != status {
			t.Fatalf("create %q = %d %s", slug, res.Code, res.Body)
		}
		if status != http.StatusCreated {
			return ""
		}
		return decode[repositoryResponse](t, res).ID
	}
	first := create("first", http.StatusCreated)
	var id, name, color, description string
	if err := db.QueryRow("SELECT id,name,color,description FROM labels WHERE repository_id=?", first).
		Scan(&id, &name, &color, &description); err != nil || id == template || name != "Bug" || color != "#445566" || description != "Initial description" {
		t.Fatalf("wrong seeded label: %q %q %q %q (%v)", id, name, color, description, err)
	}
	issueID := uuid.NewString()
	exec(`INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at)
		VALUES (?, ?, ?, 'Fixture issue', '', 'open', ?)`, issueID, first, seed.OwnerID, nowTimestamp())
	res := request(t, issues, http.MethodPut, "/api/v1/repos/"+first+"/issues/"+issueID+"/labels", seed.OwnerID,
		map[string][]string{"label_ids": {id}})
	if res.Code != http.StatusOK || count("SELECT COUNT(*) FROM issue_labels WHERE issue_id=? AND label_id=?", issueID, id) != 1 {
		t.Fatalf("assignment of copied label failed: %d %s", res.Code, res.Body)
	}
	exec("UPDATE instance_default_labels SET name='Defect', name_key='defect' WHERE id=?", template)
	exec("CREATE TRIGGER reject_labels BEFORE INSERT ON labels BEGIN SELECT RAISE(ABORT,'simulated labels failure'); END")
	create("retry", http.StatusInternalServerError)
	if count("SELECT COUNT(*) FROM repositories WHERE slug='retry'") != 0 {
		t.Fatal("repository publication escaped label transaction")
	}
	exec("DROP TRIGGER reject_labels")
	second := create("retry", http.StatusCreated)
	if count("SELECT COUNT(*) FROM labels WHERE repository_id=? AND name='Defect' AND id<>?", second, id) != 1 {
		t.Fatal("retry did not copy latest label exactly once")
	}
	exec("DELETE FROM instance_default_labels WHERE id=?", template)
	third := create("no-defaults", http.StatusCreated)
	if count("SELECT COUNT(*) FROM labels WHERE repository_id=?", third) != 0 ||
		count("SELECT COUNT(*) FROM labels WHERE repository_id=? AND name='Bug'", first) != 1 ||
		count("SELECT COUNT(*) FROM issue_labels WHERE issue_id=? AND label_id=?", issueID, id) != 1 {
		t.Fatal("removing a template changed an old label/assignment or seeded a new one")
	}
}
