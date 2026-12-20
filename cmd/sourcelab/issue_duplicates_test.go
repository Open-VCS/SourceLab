package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func verifyIssueDuplicatesMatrix(t *testing.T, db *sql.DB,
	request func(string, string, string, []*http.Cookie, int) *httptest.ResponseRecorder,
	owner, reader []*http.Cookie, repo string,
) {
	t.Helper()
	issues := "/api/v1/repos/" + repo + "/issues"
	create := func(title string) string {
		t.Helper()
		created := request(http.MethodPost, issues, fmt.Sprintf(`{"title":%q,"body":"original"}`, title), owner, http.StatusCreated)
		var item struct{ ID string }
		if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil || item.ID == "" {
			t.Fatalf("issue fixture: %v %s", err, created.Body)
		}
		return item.ID
	}
	a, b, c := create("Duplicate fixture A"), create("Canonical fixture B"), create("Duplicate fixture C")
	aa, bb := issues+"/"+a+"/duplicates", issues+"/"+b+"/duplicates"
	// A signed-in request with no Origin or CSRF proof is rejected by
	// the application authenticator before it reaches relationship writes.
	request(http.MethodPut, aa+"/"+b, "", owner, http.StatusUnauthorized)
	request(http.MethodPut, aa+"/"+b, "{}", reader, http.StatusForbidden)
	request(http.MethodPut, aa+"/"+b, "{}", owner, http.StatusNoContent)
	request(http.MethodPut, aa+"/"+b, "{}", owner, http.StatusNoContent)
	request(http.MethodPut, issues+"/"+c+"/duplicates/"+b, "{}", owner, http.StatusNoContent)
	request(http.MethodPut, bb+"/"+a, "{}", owner, http.StatusConflict)
	request(http.MethodDelete, issues+"/"+b, "{}", owner, http.StatusConflict)
	request(http.MethodDelete, "/api/v1/admin/repositories/"+repo+"/issues/"+b, "{}", owner, http.StatusConflict)

	response := request(http.MethodGet, bb+"?page=2&per_page=1", "", reader, http.StatusOK)
	var view struct {
		Duplicates struct {
			Total, Page int
			Items       []struct{ ID, State string }
		}
		CanEdit bool `json:"can_edit"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &view); err != nil || view.CanEdit ||
		view.Duplicates.Total != 2 || view.Duplicates.Page != 2 || len(view.Duplicates.Items) != 1 ||
		view.Duplicates.Items[0].ID != c || view.Duplicates.Items[0].State != "open" {
		t.Fatalf("canonical inverse direction, ACL or page: %v %s", err, response.Body)
	}
	request(http.MethodDelete, aa+"/"+b, "{}", owner, http.StatusNoContent)
	request(http.MethodDelete, issues+"/"+c, "{}", owner, http.StatusNoContent)
	request(http.MethodDelete, issues+"/"+b, "{}", owner, http.StatusNoContent)
	request(http.MethodDelete, issues+"/"+a, "{}", owner, http.StatusNoContent)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM issue_duplicates WHERE repository_id=?", repo).Scan(&count); err != nil || count != 0 {
		t.Fatalf("removed issue links left %d duplicates: %v", count, err)
	}
}

func TestOfficialLoreIssueDuplicatesBrowser(t *testing.T) {
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_ISSUE_PAGINATION_WEB"), os.Getenv("SOURCELAB_TEST_ISSUE_DUPLICATES_BROWSER")
	if bin == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled SourceLab frontend and duplicate links browser script required")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, bin, daemon, false, web)
	t.Cleanup(d.stop)
	var repo mirrorRepo
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos",
		map[string]string{"slug": "duplicate-issues", "visibility": "public"}, &repo, http.StatusCreated)
	d.seed(t, repo, "README.md", []byte("Disposable duplicate issue verification.\n"))
	out, err := exec.CommandContext(t.Context(), "node", script, "--stock-lore", d.webURL, repo.Native).CombinedOutput()
	if err != nil {
		t.Fatalf("official Lore duplicate issue browser: %v\n%s", err, out)
	}
	t.Log(string(out))

	// Verify deletion of an entire native-backed repository cleans its
	// relationship rows without needing to unlink every pair first.
	issueAPI := "/api/v1/repos/" + repo.ID + "/issues"
	create := func(title string) string {
		var item struct{ ID string }
		drillJSON(t, d.owner, http.MethodPost, issueAPI, map[string]string{"title": title, "body": ""}, &item, http.StatusCreated)
		return item.ID
	}
	duplicate, canonical := create("Repository deletion duplicate"), create("Repository deletion canonical")
	drillJSON(t, d.owner, http.MethodPut, issueAPI+"/"+duplicate+"/duplicates/"+canonical, struct{}{}, nil, http.StatusNoContent)
	drillJSON(t, d.owner, http.MethodDelete, "/api/v1/repos/"+repo.ID,
		map[string]string{"confirm": "duplicate-issues"}, nil, http.StatusNoContent)
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM issue_duplicates WHERE repository_id=?", repo.ID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("native-backed repository deletion left %d duplicate links: %v", count, err)
	}
}
