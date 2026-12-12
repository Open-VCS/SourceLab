package workqueue_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/workqueue"
)

func TestReviewedFileProgressIsPrivateAndPinned(t *testing.T) {
	db, mux := newFixture(t)
	repository(t, db, "repo", "project", "owner", "private", "active", true, true)
	pull(t, db, "pr", "repo", "open", "viewer")
	pull(t, db, "other", "repo", "open", "viewer")
	execute(t, db, `INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES ('c1','repo','viewer','read',?)`, createdAt)
	base, head, moved := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	execute(t, db, "UPDATE pull_requests SET base_revision=?,head_revision=?", base, head)
	raceHead := ""
	workqueue.RegisterReviewedFiles(mux, db, func(r *http.Request) (string, error) { return r.Header.Get("X-Test-User"), nil },
		func(_ context.Context, user, repo, b, h, path string) (bool, error) {
			if raceHead != "" {
				execute(t, db, "UPDATE pull_requests SET head_revision=? WHERE id='pr'", raceHead)
			}
			return (user == "viewer" || user == "owner") && repo == "repo" && b == base &&
				(h == head || h == moved) && (path == "src/a.txt" || path == "asset # 1.png"), nil
		}, nil)
	call := func(method, user, target, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "/api/v1/user/work/pulls/"+target, strings.NewReader(body))
		req.Header.Set("X-Test-User", user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		if w.Code != want || w.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s by %s = %d (%s), expected %d", method, target, user, w.Code, w.Body, want)
		}
		return w
	}
	path := "pr/reviewed-files"
	withPins := func(target, revision string) string {
		return target + "?base_revision=" + base + "&head_revision=" + revision
	}
	input := func(path, revision string, done bool) string {
		data, _ := json.Marshal(map[string]any{"base_revision": base, "head_revision": revision, "path": path, "reviewed": done})
		return string(data)
	}
	assertList := func(user, target, revision string, want []string) {
		t.Helper()
		w := call("GET", user, withPins(target, revision), "", 200)
		var list struct {
			Reviewed []string
			CanMark  bool `json:"can_mark"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || !list.CanMark || strings.Join(list.Reviewed, ",") != strings.Join(want, ",") {
			t.Fatal(w.Body, err)
		}
	}
	call("GET", "", withPins(path, head), "", 401)
	call("GET", "stranger", withPins(path, head), "", 404)
	call("PUT", "stranger", path, input("src/a.txt", head, true), 404)
	call("PUT", "viewer", path, input("missing.txt", head, true), 422)
	call("PUT", "viewer", path, input("src/a.txt", head, true), 200)
	call("PUT", "viewer", path, input("src/a.txt", head, true), 200)
	assertList("viewer", path, head, []string{"src/a.txt"})
	assertList("owner", path, head, nil)
	assertList("viewer", "other/reviewed-files", head, nil)
	call("PUT", "owner", path, input("asset # 1.png", head, true), 200)
	assertList("owner", path, head, []string{"asset # 1.png"})
	call("PUT", "viewer", path, input("src/a.txt", head, false), 200)
	call("PUT", "viewer", path, input("src/a.txt", head, false), 200)
	assertList("viewer", path, head, nil)
	raceHead = moved
	call("PUT", "viewer", path, input("asset # 1.png", head, true), 409)
	raceHead = ""
	call("GET", "owner", withPins(path, head), "", 409)
	assertList("owner", path, moved, nil)
	assertList("viewer", path, moved, nil)
	call("PUT", "viewer", path, input("asset # 1.png", moved, true), 200)
	assertList("viewer", path, moved, []string{"asset # 1.png"})
	execute(t, db, "UPDATE repositories SET archived=TRUE WHERE id='repo'")
	call("PUT", "viewer", path, input("asset # 1.png", moved, false), 403)
}
