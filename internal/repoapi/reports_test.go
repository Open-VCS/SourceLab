package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/adminapi"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestRepositoryReportsPermissionsAndLifecycle(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "reports.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	// The repository owner is deliberately not an administrator.
	if _, err := db.Exec("UPDATE users SET is_admin = TRUE WHERE id = ?", seed.OutsiderID); err != nil {
		t.Fatal(err)
	}
	publicID, _ := insertActiveRepository(t, db, seed, "public")
	privateID, _ := insertActiveRepository(t, db, seed, "private")
	caller := func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil }
	mux := http.NewServeMux()
	RegisterWithCLI(mux, db, caller, nil, t.TempDir())
	adminapi.Register(mux, db, caller, adminapi.Options{})
	const queue = "/api/v1/admin/repository-reports"
	const reason = "Please review the details in this repository."
	body := map[string]string{"category": "other", "reason": reason}
	post := func(repo, user string, body any, wanted int) {
		t.Helper()
		rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repo+"/report", user, body)
		if rec.Code != wanted {
			t.Fatalf("report status = %d, want %d: %s", rec.Code, wanted, rec.Body.String())
		}
	}
	post(publicID, "", body, http.StatusUnauthorized)
	post(privateID, seed.OutsiderID, body, http.StatusNotFound)
	post(publicID, seed.OwnerID, map[string]string{"category": "other", "reason": "short"}, http.StatusUnprocessableEntity)
	post(publicID, seed.OwnerID, map[string]string{"category": "unknown", "reason": reason}, http.StatusUnprocessableEntity)
	post(publicID, seed.OwnerID, map[string]string{"category": "other", "reason": strings.Repeat("文", 2001)}, http.StatusUnprocessableEntity)
	statuses := make(chan int, 2)
	for range 2 {
		go func() {
			statuses <- request(t, mux, http.MethodPost, "/api/v1/repos/"+publicID+"/report", seed.OwnerID, body).Code
		}()
	}
	first, second := <-statuses, <-statuses
	if !((first == http.StatusNoContent && second == http.StatusConflict) ||
		(first == http.StatusConflict && second == http.StatusNoContent)) {
		t.Fatalf("concurrent reports = %d, %d; expected one success and one duplicate", first, second)
	}
	post(strings.ToUpper(publicID), seed.OwnerID, body, http.StatusConflict)

	for _, test := range []struct {
		who  string
		want int
	}{{"", http.StatusUnauthorized}, {seed.OwnerID, http.StatusForbidden}} {
		if rec := request(t, mux, http.MethodGet, queue, test.who, nil); rec.Code != test.want || strings.Contains(rec.Body.String(), reason) {
			t.Fatalf("unprivileged list = %d: %s", rec.Code, rec.Body.String())
		}
	}
	rec := request(t, mux, http.MethodGet, queue, seed.OutsiderID, nil)
	var listing struct {
		Items []struct{ ID, Reason, Status string }
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &listing) != nil || len(listing.Items) != 1 ||
		listing.Items[0].Reason != reason || listing.Items[0].Status != "open" || strings.Contains(rec.Body.String(), seed.OwnerID) {
		t.Fatalf("admin listing = %d: %s", rec.Code, rec.Body.String())
	}
	review := queue + "/" + listing.Items[0].ID
	decision := map[string]string{"status": "resolved"}
	if rec := request(t, mux, http.MethodPatch, review, seed.OwnerID, decision); rec.Code != http.StatusForbidden {
		t.Fatalf("owner resolution = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, mux, http.MethodPatch, review, seed.OutsiderID, decision); rec.Code != http.StatusNoContent {
		t.Fatalf("admin resolution = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, mux, http.MethodPatch, review, seed.OutsiderID, decision); rec.Code != http.StatusConflict {
		t.Fatalf("repeated resolution = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, mux, http.MethodGet, queue+"?status=resolved", seed.OutsiderID, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), reason) {
		t.Fatalf("resolved filter = %d: %s", rec.Code, rec.Body.String())
	}
	post(publicID, seed.OwnerID, body, http.StatusNoContent)
	for i := 0; i < maxReportsPerDay-2; i++ {
		repoID, _ := insertActiveRepository(t, db, seed, "public")
		post(repoID, seed.OwnerID, body, http.StatusNoContent)
	}
	another, _ := insertActiveRepository(t, db, seed, "public")
	post(another, seed.OwnerID, body, http.StatusTooManyRequests)
	if _, err := db.Exec("UPDATE repository_reports SET created_at = ? WHERE reporter_id = ?", time.Now().UTC().Add(-25*time.Hour).Format(reportTimeFormat), seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	post(another, seed.OwnerID, body, http.StatusNoContent)

	if _, err := db.Exec("UPDATE users SET suspended = TRUE WHERE id = ?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	post(privateID, seed.OwnerID, body, http.StatusForbidden)
	if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+publicID, seed.OwnerID, nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), reason) {
		t.Fatalf("normal repo metadata exposed report data: %d", rec.Code)
	}
}
