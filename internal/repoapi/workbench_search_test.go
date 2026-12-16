package repoapi

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestWorkbenchPullSearch(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	private, _ := insertActiveRepository(t, db, seed, "private")
	public, _ := insertActiveRepository(t, db, seed, "public")
	disabled, _ := insertActiveRepository(t, db, seed, "public")
	if _, err := db.Exec("UPDATE repositories SET pulls_enabled=FALSE WHERE id=?", disabled); err != nil {
		t.Fatal(err)
	}
	insert := func(repo, title, description, state string) {
		t.Helper()
		const stamp = "2026-12-07T15:00:00Z"
		if _, err := db.Exec(`INSERT INTO pull_requests
			(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
			VALUES (?,?,?,?,?,?,'topic/render','release/v1',?,?)`,
			uuid.NewString(), repo, seed.OwnerID, title, description, state, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 30 {
		insert(private, fmt.Sprintf("Filler %d", i), "", "open")
	}
	insert(private, "Fix 100%_! error", "Only in the text", "open")
	insert(private, "Fix 100AB! error", "", "closed")
	insert(private, "Fix merged", "Only in the text", "merged")
	insert(public, "Fix outside", "Only in the text", "open")
	mux := newTestMux(t, db, nil, t.TempDir())
	get := func(repo, user, term, filters string, status int) []workbenchPull {
		t.Helper()
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repo+"/pulls?q="+url.QueryEscape(term)+filters, user, nil)
		if rec.Code != status || strings.Contains(rec.Body.String(), "Only in the text") {
			t.Fatalf("pull search: %d want %d: %s", rec.Code, status, rec.Body)
		}
		if status != 200 {
			return nil
		}
		return decode[struct{ Items []workbenchPull }](t, rec).Items
	}

	get(private, seed.OutsiderID, "fix", "", 404)
	get(public, "", "fix", "", 401)
	get(disabled, seed.OwnerID, "fix", "", 404)
	for _, invalid := range []string{"\xff", "test\x00", strings.Repeat("a", 257)} {
		get(public, seed.OwnerID, invalid, "", 400)
	}
	for _, tc := range []struct {
		term, filters string
		want          int
	}{
		{" FIX ", "", 3},
		{"ONLY IN THE TEXT", "&state=open", 1},
		{"only in the text", "&state=closed", 1},
		{"topic/RENDER", "&state=closed", 2},
		{"release/V1", "&state=merged", 1},
		{"fix", "&state=closed&offset=1", 1},
		{"fix", "&state=closed&offset=2", 0},
		{"%_!", "", 1},
		{"_", "", 1},
		{"%", "", 1},
		{"!", "", 2},
		{"' & + #", "", 0},
	} {
		items := get(private, seed.OwnerID, tc.term, tc.filters, 200)
		if len(items) != tc.want {
			t.Fatalf("q=%q filters=%s: got %d, want %d", tc.term, tc.filters, len(items), tc.want)
		}
	}
}
