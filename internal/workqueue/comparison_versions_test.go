package workqueue_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/pullversion"
)

func TestPullComparisonHistoryVisibilityAndCursorAfterMerge(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "merged", "owner")
	pull(t, db, "empty", "repo", "open", "owner")
	execute(t, db, `INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES ('history-reader','repo','viewer','read',?)`, createdAt)
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for number := 1; number <= 32; number++ {
		execute(t, db, `INSERT INTO pull_comparison_versions (pull_id,version_number,base_revision,head_revision,reason,recorded_at)
			VALUES ('pr',?,?,?,?,?)`, number, base, head, pullversion.Opened, createdAt)
	}
	type response struct {
		Versions   []pullversion.Version `json:"versions"`
		NextBefore int                   `json:"next_before"`
	}
	read := func(user, path string, status int) response {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/user/work/pulls/"+path, nil)
		req.Header.Set("X-Test-User", user)
		out := httptest.NewRecorder()
		mux.ServeHTTP(out, req)
		if out.Code != status || out.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s -> %d: %s", user, path, out.Code, out.Body)
		}
		var body response
		if status == 200 {
			if err := json.Unmarshal(out.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
		}
		return body
	}
	path := "pr/comparison-versions"
	read("", path, 401)
	read("stranger", path, 404)
	read("viewer", path+"?before=0", 400)
	read("viewer", path+"?before=3&before=5", 400)
	first := read("viewer", path, 200)
	if len(first.Versions) != 30 || first.NextBefore != 3 || first.Versions[0].Number != 32 || first.Versions[0].Base != base || first.Versions[0].Head != head {
		t.Fatalf("incorrect newest versions: %+v", first)
	}
	second := read("viewer", path+"?before=3", 200)
	if len(second.Versions) != 2 || second.NextBefore != 0 || second.Versions[0].Number != 2 || second.Versions[1].Number != 1 {
		t.Fatalf("incorrect older versions: %+v", second)
	}
	if empty := read("owner", "empty/comparison-versions", 200); empty.Versions == nil || len(empty.Versions) != 0 {
		t.Fatalf("empty history invented a version: %+v", empty)
	}
	execute(t, db, "DELETE FROM repository_collaborators WHERE id='history-reader'")
	read("viewer", path, 404)
	execute(t, db, "UPDATE repositories SET pulls_enabled=FALSE WHERE id='repo'")
	read("owner", path, 404)
}
