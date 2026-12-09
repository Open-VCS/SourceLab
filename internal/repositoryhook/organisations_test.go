package repositoryhook

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func TestOrganisationReleaseHooksEnforceLiveAuthorityAndRepositoryScope(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "org-hooks.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err = db.AutoMigrate(&Endpoint{}, &Delivery{}, &BranchSubscription{}); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		"CREATE TABLE organisations (id TEXT PRIMARY KEY)",
		"INSERT INTO organisations VALUES ('one'),('two')",
		"CREATE TABLE users (id TEXT PRIMARY KEY, suspended BOOLEAN)",
		"INSERT INTO users VALUES ('owner',FALSE),('next',FALSE),('other',FALSE)",
		"CREATE TABLE memberships (organisation_id TEXT, user_id TEXT, role TEXT)",
		"INSERT INTO memberships VALUES ('one','owner','owner'),('one','next','member'),('two','other','owner')",
		"CREATE TABLE projects (id TEXT PRIMARY KEY, organisation_id TEXT)",
		"INSERT INTO projects VALUES ('project','one'),('other-project','two')",
		"CREATE TABLE repositories (id TEXT PRIMARY KEY, project_id TEXT, archived BOOLEAN, provisioning_state TEXT)",
		"INSERT INTO repositories VALUES ('repo','project',FALSE,'active')",
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	svc := New(db, []byte(strings.Repeat("m", 48)))
	key := strings.Repeat("a", 48)
	e, err := svc.CreateOrganisation(db, "one", "owner", "https://ci.example.test/releases", key)
	if err != nil {
		t.Fatal(err)
	}
	other, err := svc.CreateOrganisation(db, "two", "other", "https://ci.example.test/other", key)
	if err != nil {
		t.Fatal(err)
	}
	pin := strings.Repeat("3", 64)
	enqueue := func() {
		t.Helper()
		err := db.Transaction(func(tx *gorm.DB) error {
			return svc.EnqueueOrganisationRelease(tx, Payload{Event: ReleasePublished, RepositoryID: "repo",
				Release: &Release{ID: "released", Version: "v1.0", BranchID: strings.Repeat("2", 32), Revision: pin}})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	var observed int
	svc.post = func(_ context.Context, endpoint Endpoint, delivery Delivery, got []byte, _ int64) (int, error) {
		observed++
		var payload Payload
		if err := json.Unmarshal([]byte(delivery.Payload), &payload); err != nil || endpoint.ID != e.ID ||
			payload.OrganisationID != "one" || payload.RepositoryID != "repo" || payload.Release == nil ||
			payload.Release.Revision != pin || string(got) != key || payload.DeliveryID != delivery.ID {
			t.Fatalf("incorrect org delivery: %+v %v", payload, err)
		}
		return http.StatusNoContent, nil
	}
	send := func(want bool) {
		t.Helper()
		worked, err := svc.once(t.Context())
		if err != nil || worked != want {
			t.Fatalf("dispatch: got %v, want %v: %v", worked, want, err)
		}
	}
	enqueue()
	send(true)
	if got, err := svc.List(t.Context(), other.ID); err != nil || len(got) != 0 {
		t.Fatalf("release leaked across orgs: %+v %v", got, err)
	}
	enqueue()
	if err := db.Exec("UPDATE repositories SET project_id='other-project' WHERE id='repo'").Error; err != nil {
		t.Fatal(err)
	}
	send(true)
	if err := db.Exec("UPDATE repositories SET project_id='project' WHERE id='repo'").Error; err != nil {
		t.Fatal(err)
	}
	enqueue()
	if err := db.Exec("UPDATE memberships SET role='member' WHERE user_id='owner'").Error; err != nil {
		t.Fatal(err)
	}
	send(true)
	if observed != 1 {
		t.Fatalf("dispatch after repository transfer or owner scope loss, sent %d", observed)
	}
	enqueue()
	send(false)
	got, err := svc.OrganisationEndpoints(t.Context(), "one")
	if err != nil || len(got) != 1 || !got[0].Paused {
		t.Fatalf("expected paused integration: %+v %v", got, err)
	}
	if err := db.Transaction(func(tx *gorm.DB) error { return DeleteOrganisation(tx, "one") }); err != nil {
		t.Fatal(err)
	}
	if got, err := svc.List(t.Context(), e.ID); err != nil || len(got) != 0 {
		t.Fatalf("removed organisation retained an outbox: %+v %v", got, err)
	}
}
