package issueapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestRepositoryIssuePageSizeUpdatesWithoutChangingCommentPagination(t *testing.T) {
	var config, err = instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var issueSize, issueOffset, commentSize int
	var lookup issueFilter
	fake := &fakeStore{
		listRepositoryIssuesFn: func(_ context.Context, _ string, filter issueFilter, limit, offset int) ([]issueDTO, int, error) {
			issueSize, issueOffset, lookup = limit, offset, filter
			return nil, 29, nil
		},
		listIssueCommentsFn: func(_ context.Context, _ string, limit, _ int) ([]commentDTO, int, error) {
			commentSize = limit
			return nil, 0, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"), config)
	list := "/api/v1/repos/" + testUUID + "/issues"
	check := func(url string, wantSize, wantOffset, wantPages int) {
		t.Helper()
		got := request(t, mux, url)
		var p page[issueDTO]
		if got.Code != 200 || json.Unmarshal(got.Body.Bytes(), &p) != nil {
			t.Fatalf("request %s: %d %s", url, got.Code, got.Body)
		}
		if issueSize != wantSize || issueOffset != wantOffset || p.PerPage != wantSize || p.TotalPages != wantPages {
			t.Errorf("%s: store size/offset %d/%d, response %+v", url, issueSize, issueOffset, p)
		}
	}
	check(list, 20, 0, 2)
	_, err = config.Update(config.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.RepositoryWorkItemsPerPageKey: json.RawMessage("5"),
	})
	if err != nil {
		t.Fatal(err)
	}
	check(list+"?page=3&state=closed&q=compile", 5, 10, 6)
	if lookup.State != "closed" || lookup.Query != "compile" {
		t.Fatalf("numbered page dropped filters: %+v", lookup)
	}
	check(list+"?page=2&per_page=10", 10, 10, 3)

	got := request(t, mux, fmt.Sprintf("/api/v1/issues/%s/comments", testUUID))
	if got.Code != 200 || commentSize != 20 {
		t.Errorf("comment default was changed: %d / %d / %s", got.Code, commentSize, got.Body)
	}
}
