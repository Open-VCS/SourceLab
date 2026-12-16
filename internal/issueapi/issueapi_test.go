package issueapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testUUID = "00000000-0000-4000-8000-000000000001"

type fakeStore struct {
	authorizeRepositoryFn   func(context.Context, string, string) error
	authorizeIssueFn        func(context.Context, string, string) error
	listRepositoryIssuesFn  func(context.Context, string, issueFilter, int, int) ([]issueDTO, int, error)
	listUserIssuesFn        func(context.Context, string) ([]issueDTO, error)
	listIssueCommentsFn     func(context.Context, string, int, int) ([]commentDTO, int, error)
	listUserPullRequestsFn  func(context.Context, string) ([]pullRequestDTO, error)
	createIssueFn           func(context.Context, string, string, string, string, issueCreateOptions) (issueDTO, error)
	getIssueFn              func(context.Context, string, string) (issueDTO, error)
	updateIssueFn           func(context.Context, string, string, string, string, string) (issueDTO, error)
	closeIssueFn            func(context.Context, string, string) (issueDTO, error)
	reopenIssueFn           func(context.Context, string, string) (issueDTO, error)
	deleteIssueFn           func(context.Context, string, string) error
	createCommentFn         func(context.Context, string, string, string) (commentDTO, error)
	getCommentFn            func(context.Context, string, string) (commentDTO, error)
	updateCommentFn         func(context.Context, string, string, string) (commentDTO, error)
	deleteCommentFn         func(context.Context, string, string) error
	listIssueAssigneesFn    func(context.Context, string, string, string) ([]assigneeSummaryDTO, error)
	replaceIssueAssigneesFn func(context.Context, string, string, string, []string) ([]assigneeSummaryDTO, error)
}

func (f *fakeStore) authorizeRepository(ctx context.Context, repositoryID, userID string) error {
	if f.authorizeRepositoryFn == nil {
		return nil
	}
	return f.authorizeRepositoryFn(ctx, repositoryID, userID)
}

func (f *fakeStore) authorizeIssue(ctx context.Context, issueID, userID string) error {
	if f.authorizeIssueFn == nil {
		return nil
	}
	return f.authorizeIssueFn(ctx, issueID, userID)
}

func (f *fakeStore) listRepositoryIssues(ctx context.Context, repositoryID string, filter issueFilter, limit, offset int) ([]issueDTO, int, error) {
	if f.listRepositoryIssuesFn == nil {
		return nil, 0, nil
	}
	return f.listRepositoryIssuesFn(ctx, repositoryID, filter, limit, offset)
}

func (f *fakeStore) listUserIssues(ctx context.Context, userID string) ([]issueDTO, error) {
	if f.listUserIssuesFn == nil {
		return nil, nil
	}
	return f.listUserIssuesFn(ctx, userID)
}

func (f *fakeStore) listIssueComments(ctx context.Context, issueID string, limit, offset int) ([]commentDTO, int, error) {
	if f.listIssueCommentsFn == nil {
		return nil, 0, nil
	}
	return f.listIssueCommentsFn(ctx, issueID, limit, offset)
}

func (f *fakeStore) listUserPullRequests(ctx context.Context, userID string) ([]pullRequestDTO, error) {
	if f.listUserPullRequestsFn == nil {
		return nil, nil
	}
	return f.listUserPullRequestsFn(ctx, userID)
}

func (f *fakeStore) createIssue(ctx context.Context, repositoryID, authorID, title, body string, options issueCreateOptions) (issueDTO, error) {
	if f.createIssueFn == nil {
		return issueDTO{}, nil
	}
	return f.createIssueFn(ctx, repositoryID, authorID, title, body, options)
}

func (f *fakeStore) issueRepository(context.Context, string) (string, error) {
	return testUUID, nil
}

func (f *fakeStore) getIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	if f.getIssueFn == nil {
		return issueDTO{}, nil
	}
	return f.getIssueFn(ctx, issueID, userID)
}

func (f *fakeStore) updateIssue(ctx context.Context, issueID, userID, title, body, state string) (issueDTO, error) {
	if f.updateIssueFn == nil {
		return issueDTO{}, nil
	}
	return f.updateIssueFn(ctx, issueID, userID, title, body, state)
}

func (f *fakeStore) closeIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	if f.closeIssueFn == nil {
		return issueDTO{}, nil
	}
	return f.closeIssueFn(ctx, issueID, userID)
}

func (f *fakeStore) reopenIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	if f.reopenIssueFn == nil {
		return issueDTO{}, nil
	}
	return f.reopenIssueFn(ctx, issueID, userID)
}

func (f *fakeStore) deleteIssue(ctx context.Context, issueID, userID string) error {
	if f.deleteIssueFn == nil {
		return nil
	}
	return f.deleteIssueFn(ctx, issueID, userID)
}

func (f *fakeStore) createComment(ctx context.Context, issueID, authorID, body string) (commentDTO, error) {
	if f.createCommentFn == nil {
		return commentDTO{}, nil
	}
	return f.createCommentFn(ctx, issueID, authorID, body)
}

func (f *fakeStore) getComment(ctx context.Context, commentID, userID string) (commentDTO, error) {
	if f.getCommentFn == nil {
		return commentDTO{}, nil
	}
	return f.getCommentFn(ctx, commentID, userID)
}

func (f *fakeStore) updateComment(ctx context.Context, commentID, userID, body string) (commentDTO, error) {
	if f.updateCommentFn == nil {
		return commentDTO{}, nil
	}
	return f.updateCommentFn(ctx, commentID, userID, body)
}

func (f *fakeStore) deleteComment(ctx context.Context, commentID, userID string) error {
	if f.deleteCommentFn == nil {
		return nil
	}
	return f.deleteCommentFn(ctx, commentID, userID)
}

func (f *fakeStore) listIssueAssignees(ctx context.Context, repositoryID, issueID, userID string) ([]assigneeSummaryDTO, error) {
	if f.listIssueAssigneesFn == nil {
		return nil, nil
	}
	return f.listIssueAssigneesFn(ctx, repositoryID, issueID, userID)
}

func (f *fakeStore) replaceIssueAssignees(ctx context.Context, repositoryID, issueID, userID string, assigneeIDs []string) ([]assigneeSummaryDTO, error) {
	if f.replaceIssueAssigneesFn == nil {
		return nil, nil
	}
	return f.replaceIssueAssigneesFn(ctx, repositoryID, issueID, userID, assigneeIDs)
}

func staticUser(id string) func(*http.Request) (string, error) {
	return func(*http.Request) (string, error) { return id, nil }
}

func request(t *testing.T, mux *http.ServeMux, target string) *httptest.ResponseRecorder {
	t.Helper()
	return requestWith(t, mux, http.MethodGet, target, "")
}

func requestWith(t *testing.T, mux *http.ServeMux, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, target, reader))
	return rec
}

func decodeError(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode error body: %v", err)
	}
	return body.Error
}

func TestRegisterRequiresAuthentication(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, nil, func(*http.Request) (string, error) {
		return "", errors.New("no session")
	})

	targets := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/user/issues"},
		{http.MethodGet, "/api/v1/user/pulls"},
		{http.MethodPost, "/api/v1/repos/" + testUUID + "/issues"},
		{http.MethodPatch, "/api/v1/repos/" + testUUID + "/issues/" + testUUID},
		{http.MethodPost, "/api/v1/repos/" + testUUID + "/issues/" + testUUID + "/close"},
		{http.MethodDelete, "/api/v1/repos/" + testUUID + "/issues/" + testUUID},
		{http.MethodPost, "/api/v1/issues/" + testUUID + "/comments"},
		{http.MethodPatch, "/api/v1/comments/" + testUUID},
		{http.MethodDelete, "/api/v1/comments/" + testUUID},
	}
	for _, target := range targets {
		t.Run(target.method+" "+target.path, func(t *testing.T) {
			rec := requestWith(t, mux, target.method, target.path, "{}")
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
			if decodeError(t, rec) != "authentication required" {
				t.Fatalf("unexpected error body: %s", rec.Body.String())
			}
		})
	}
}

func TestAnonymousReadsReachStoreWithEmptyCaller(t *testing.T) {
	var gotRepositoryCaller, gotIssueCaller, gotCommentCaller string
	fake := &fakeStore{
		authorizeRepositoryFn: func(_ context.Context, _, userID string) error {
			gotRepositoryCaller = userID
			return nil
		},
		authorizeIssueFn: func(_ context.Context, _, userID string) error {
			gotIssueCaller = userID
			return nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser(""))

	for _, target := range []string{
		"/api/v1/repos/" + testUUID + "/issues",
		"/api/v1/issues/" + testUUID + "/comments",
		"/api/v1/repos/" + testUUID + "/issues/" + testUUID,
	} {
		rec := request(t, mux, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200: %s", target, rec.Code, rec.Body.String())
		}
	}

	fake.getCommentFn = func(_ context.Context, _, userID string) (commentDTO, error) {
		gotCommentCaller = userID
		return commentDTO{ID: testUUID, IssueID: testUUID, Body: "body", CreatedAt: "2026-07-27T10:00:00Z"}, nil
	}
	if rec := request(t, mux, "/api/v1/comments/"+testUUID); rec.Code != http.StatusOK {
		t.Fatalf("get comment status = %d, want 200", rec.Code)
	}

	if gotRepositoryCaller != "" || gotIssueCaller != "" || gotCommentCaller != "" {
		t.Fatalf("anonymous callers reached store with users %q, %q, %q",
			gotRepositoryCaller, gotIssueCaller, gotCommentCaller)
	}
}

func TestEmptyUserIDIsUnauthorized(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser(""))

	rec := request(t, mux, "/api/v1/user/issues")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestListUserIssues(t *testing.T) {
	var gotCaller string
	fake := &fakeStore{
		listUserIssuesFn: func(_ context.Context, userID string) ([]issueDTO, error) {
			gotCaller = userID
			return []issueDTO{{
				ID:           "00000000-0000-4000-8000-000000000011",
				RepositoryID: "00000000-0000-4000-8000-000000000012",
				Title:        "Test issue",
				Body:         "Body",
				State:        "open",
				AuthorID:     "00000000-0000-4000-8000-000000000013",
				CreatedAt:    "2026-07-27T10:00:00Z",
				UpdatedAt:    "2026-07-27T10:00:00Z",
			}}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/user/issues")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotCaller != "user-1" {
		t.Fatalf("caller = %q, want user-1", gotCaller)
	}

	var items []issueDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(items) != 1 || items[0].Title != "Test issue" {
		t.Fatalf("unexpected items: %+v", items)
	}
	if items[0].AuthorID == "" || items[0].UpdatedAt == "" {
		t.Fatalf("expected author_id and updated_at in response: %+v", items[0])
	}
}

func TestListUserIssuesEmptyReturnsArray(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/user/issues")
	if body := strings.TrimSpace(rec.Body.String()); body != "[]" {
		t.Fatalf("body = %s, want []", body)
	}
}

func TestListUserPullRequests(t *testing.T) {
	fake := &fakeStore{
		listUserPullRequestsFn: func(context.Context, string) ([]pullRequestDTO, error) {
			return []pullRequestDTO{{
				ID:           "00000000-0000-4000-8000-000000000021",
				RepositoryID: "00000000-0000-4000-8000-000000000022",
				Title:        "Fix login",
				Description:  "Details",
				State:        "open",
				AuthorID:     "00000000-0000-4000-8000-000000000023",
				SourceBranch: "fix/login",
				TargetBranch: "main",
				CreatedAt:    "2026-07-01T12:00:00Z",
				UpdatedAt:    "2026-07-02T12:00:00Z",
			}}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/user/pulls")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var items []pullRequestDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(items) != 1 || items[0].SourceBranch != "fix/login" || items[0].UpdatedAt == "" {
		t.Fatalf("unexpected items: %+v", items)
	}
}

func TestListRepositoryIssuesPaginationAndState(t *testing.T) {
	var gotState string
	var gotLimit, gotOffset int
	fake := &fakeStore{
		listRepositoryIssuesFn: func(_ context.Context, _ string, filter issueFilter, limit, offset int) ([]issueDTO, int, error) {
			gotState, gotLimit, gotOffset = filter.State, limit, offset
			return []issueDTO{}, 21, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues?state=closed&page=2&per_page=10")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotState != "closed" || gotLimit != 10 || gotOffset != 10 {
		t.Fatalf("got state=%q limit=%d offset=%d", gotState, gotLimit, gotOffset)
	}

	var got page[issueDTO]
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Total != 21 || got.Page != 2 || got.PerPage != 10 || got.TotalPages != 3 {
		t.Fatalf("unexpected page: %+v", got)
	}
}

func TestListRepositoryIssuesUnknownStateIgnored(t *testing.T) {
	var gotState = "unset"
	fake := &fakeStore{
		listRepositoryIssuesFn: func(_ context.Context, _ string, filter issueFilter, _, _ int) ([]issueDTO, int, error) {
			gotState = filter.State
			return nil, 0, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues?state=bogus")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if gotState != "" {
		t.Fatalf("state = %q, want empty filter", gotState)
	}
}

func TestListRepositoryIssuesInvalidID(t *testing.T) {
	authorized := false
	fake := &fakeStore{
		authorizeRepositoryFn: func(context.Context, string, string) error {
			authorized = true
			return nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/not-a-uuid/issues")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if authorized {
		t.Fatal("authorization should not run for an invalid id")
	}
}

func TestListRepositoryIssuesInvalidPagination(t *testing.T) {
	authorized := false
	fake := &fakeStore{
		authorizeRepositoryFn: func(context.Context, string, string) error {
			authorized = true
			return nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues?page=-1")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if authorized {
		t.Fatal("authorization should not run for invalid pagination")
	}
}

func TestListRepositoryIssuesForbidden(t *testing.T) {
	fake := &fakeStore{
		authorizeRepositoryFn: func(context.Context, string, string) error {
			return fmt.Errorf("%w: repository", errForbidden)
		},
		listRepositoryIssuesFn: func(context.Context, string, issueFilter, int, int) ([]issueDTO, int, error) {
			t.Fatal("list should not run without authorization")
			return nil, 0, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestListRepositoryIssuesNotFound(t *testing.T) {
	fake := &fakeStore{
		authorizeRepositoryFn: func(context.Context, string, string) error {
			return fmt.Errorf("%w: repository", errNotFound)
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestListIssueComments(t *testing.T) {
	var gotIssueID string
	var gotLimit, gotOffset int
	fake := &fakeStore{
		authorizeIssueFn: func(_ context.Context, issueID, userID string) error {
			gotIssueID = issueID
			if userID != "user-1" {
				return fmt.Errorf("unexpected caller %q", userID)
			}
			return nil
		},
		listIssueCommentsFn: func(_ context.Context, _ string, limit, offset int) ([]commentDTO, int, error) {
			gotLimit, gotOffset = limit, offset
			return []commentDTO{{
				ID:        "00000000-0000-4000-8000-000000000031",
				IssueID:   testUUID,
				Body:      "A comment",
				CreatedAt: "2026-07-27T10:00:00Z",
			}}, 1, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/issues/"+testUUID+"/comments?per_page=5")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotIssueID != testUUID || gotLimit != 5 || gotOffset != 0 {
		t.Fatalf("got issue=%q limit=%d offset=%d", gotIssueID, gotLimit, gotOffset)
	}

	var got page[commentDTO]
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Total != 1 || got.TotalPages != 1 || len(got.Items) != 1 || got.Items[0].Body != "A comment" {
		t.Fatalf("unexpected page: %+v", got)
	}
}

func TestListIssueCommentsInvalidIssueID(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/issues/bad/comments")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestListIssueCommentsForbidden(t *testing.T) {
	fake := &fakeStore{
		authorizeIssueFn: func(context.Context, string, string) error {
			return fmt.Errorf("%w: issue", errForbidden)
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/issues/"+testUUID+"/comments")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestCreateIssue(t *testing.T) {
	var gotRepo, gotAuthor, gotTitle, gotBody string
	fake := &fakeStore{
		createIssueFn: func(_ context.Context, repositoryID, authorID, title, body string, options issueCreateOptions) (issueDTO, error) {
			gotRepo, gotAuthor, gotTitle, gotBody = repositoryID, authorID, title, body
			return issueDTO{ID: testUUID, RepositoryID: repositoryID, Title: title, Body: body, State: "open", AuthorID: authorID}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", `{"title":"Bug","body":"Broken"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	if gotRepo != testUUID || gotAuthor != "user-1" || gotTitle != "Bug" || gotBody != "Broken" {
		t.Fatalf("unexpected args repo=%q author=%q title=%q body=%q", gotRepo, gotAuthor, gotTitle, gotBody)
	}
}

func TestCreateIssueMissingField(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", `{"body":"x"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestCreateIssueEmptyTitle(t *testing.T) {
	called := false
	fake := &fakeStore{
		createIssueFn: func(context.Context, string, string, string, string, issueCreateOptions) (issueDTO, error) {
			called = true
			return issueDTO{}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", `{"title":"","body":"x"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if called {
		t.Fatal("store should not be called for an invalid title")
	}
}

func TestCreateIssueForbidden(t *testing.T) {
	fake := &fakeStore{
		createIssueFn: func(context.Context, string, string, string, string, issueCreateOptions) (issueDTO, error) {
			return issueDTO{}, fmt.Errorf("%w: repository", errForbidden)
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", `{"title":"Bug","body":"x"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestGetIssue(t *testing.T) {
	fake := &fakeStore{
		getIssueFn: func(_ context.Context, issueID, userID string) (issueDTO, error) {
			if issueID != testUUID || userID != "user-1" {
				return issueDTO{}, fmt.Errorf("unexpected args")
			}
			return issueDTO{ID: issueID, Title: "Bug", State: "open"}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues/"+testUUID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestGetIssueNotFound(t *testing.T) {
	fake := &fakeStore{
		getIssueFn: func(context.Context, string, string) (issueDTO, error) {
			return issueDTO{}, fmt.Errorf("%w: issue", errNotFound)
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues/"+testUUID)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestGetIssueInvalidID(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues/bad")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestUpdateIssue(t *testing.T) {
	var gotState string
	fake := &fakeStore{
		updateIssueFn: func(_ context.Context, issueID, userID, title, body, state string) (issueDTO, error) {
			gotState = state
			return issueDTO{ID: issueID, Title: title, Body: body, State: state}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/repos/"+testUUID+"/issues/"+testUUID,
		`{"title":"Updated","body":"Body","state":"closed"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotState != "closed" {
		t.Fatalf("state = %q, want closed", gotState)
	}
}

func TestUpdateIssueInvalidState(t *testing.T) {
	called := false
	fake := &fakeStore{
		updateIssueFn: func(context.Context, string, string, string, string, string) (issueDTO, error) {
			called = true
			return issueDTO{}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/repos/"+testUUID+"/issues/"+testUUID,
		`{"title":"Updated","body":"Body","state":"merged"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if called {
		t.Fatal("store should not be called for an invalid state")
	}
}

func TestUpdateIssueEmptyTitle(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/repos/"+testUUID+"/issues/"+testUUID,
		`{"title":"","body":"Body","state":"open"}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestCloseIssue(t *testing.T) {
	fake := &fakeStore{
		closeIssueFn: func(_ context.Context, issueID, userID string) (issueDTO, error) {
			return issueDTO{ID: issueID, State: "closed"}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/close", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestReopenIssue(t *testing.T) {
	var gotUser string
	fake := &fakeStore{
		reopenIssueFn: func(_ context.Context, issueID, userID string) (issueDTO, error) {
			gotUser = userID
			return issueDTO{ID: issueID, State: "open"}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/reopen", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if gotUser != "user-1" {
		t.Fatalf("caller = %q, want user-1", gotUser)
	}
	var body issueDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.State != "open" {
		t.Fatalf("state = %q, want open", body.State)
	}
}

func TestReopenIssueInvalidID(t *testing.T) {
	called := false
	fake := &fakeStore{
		reopenIssueFn: func(context.Context, string, string) (issueDTO, error) {
			called = true
			return issueDTO{}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues/not-a-uuid/reopen", "")
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if called {
		t.Fatal("store should not be called for an invalid issue ID")
	}
}

func TestDeleteIssue(t *testing.T) {
	called := false
	fake := &fakeStore{
		deleteIssueFn: func(_ context.Context, issueID, userID string) error {
			called = true
			return nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodDelete, "/api/v1/repos/"+testUUID+"/issues/"+testUUID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if !called {
		t.Fatal("store delete was not called")
	}
}

func TestCreateComment(t *testing.T) {
	var gotIssue, gotAuthor, gotBody string
	fake := &fakeStore{
		createCommentFn: func(_ context.Context, issueID, authorID, body string) (commentDTO, error) {
			gotIssue, gotAuthor, gotBody = issueID, authorID, body
			return commentDTO{ID: "00000000-0000-4000-8000-000000000041", IssueID: issueID, Body: body}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/issues/"+testUUID+"/comments", `{"body":"A comment"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	if gotIssue != testUUID || gotAuthor != "user-1" || gotBody != "A comment" {
		t.Fatalf("unexpected args issue=%q author=%q body=%q", gotIssue, gotAuthor, gotBody)
	}
}

func TestCreateCommentEmptyBody(t *testing.T) {
	called := false
	fake := &fakeStore{
		createCommentFn: func(context.Context, string, string, string) (commentDTO, error) {
			called = true
			return commentDTO{}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/issues/"+testUUID+"/comments", `{"body":""}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
	if called {
		t.Fatal("store should not be called for an empty body")
	}
}

func TestGetComment(t *testing.T) {
	fake := &fakeStore{
		getCommentFn: func(_ context.Context, commentID, userID string) (commentDTO, error) {
			return commentDTO{ID: commentID, IssueID: testUUID, Body: "A comment"}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/comments/"+testUUID)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateComment(t *testing.T) {
	fake := &fakeStore{
		updateCommentFn: func(_ context.Context, commentID, userID, body string) (commentDTO, error) {
			return commentDTO{ID: commentID, Body: body}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/comments/"+testUUID, `{"body":"Updated"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}

func TestUpdateCommentEmptyBody(t *testing.T) {
	mux := http.NewServeMux()
	register(mux, &fakeStore{}, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/comments/"+testUUID, `{"body":""}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", rec.Code)
	}
}

func TestDeleteComment(t *testing.T) {
	called := false
	fake := &fakeStore{
		deleteCommentFn: func(_ context.Context, commentID, userID string) error {
			called = true
			return nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodDelete, "/api/v1/comments/"+testUUID, "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if !called {
		t.Fatal("store delete was not called")
	}
}

func TestCommentChangeForbidden(t *testing.T) {
	fake := &fakeStore{
		updateCommentFn: func(context.Context, string, string, string) (commentDTO, error) {
			return commentDTO{}, fmt.Errorf("%w: comment", errForbidden)
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/comments/"+testUUID, `{"body":"Updated"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestRoleAllows(t *testing.T) {
	tests := []struct {
		role     string
		required permission
		want     bool
	}{
		{"guest", permViewRepository, true},
		{"guest", permCreateIssue, false},
		{"guest", permCommentOnIssue, false},
		{"guest", permAdministerRepository, false},
		{"reporter", permCreateIssue, true},
		{"reporter", permCommentOnIssue, true},
		{"reporter", permWriteRepository, false},
		{"reporter", permAdministerRepository, false},
		{"developer", permCreateIssue, true},
		{"developer", permWriteRepository, true},
		{"developer", permAdministerRepository, false},
		{"maintainer", permWriteRepository, true},
		{"maintainer", permAdministerRepository, true},
		{"owner", permAdministerRepository, true},
		{"owner", permWriteRepository, true},
		{"owner", permViewRepository, true},
		{"guest", permWriteRepository, false},
		{"unknown", permViewRepository, false},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("%s/%d", test.role, test.required), func(t *testing.T) {
			if got := roleAllows(test.role, test.required); got != test.want {
				t.Fatalf("roleAllows(%q, %d) = %t, want %t", test.role, test.required, got, test.want)
			}
		})
	}
}

func TestNewUUID(t *testing.T) {
	first, err := newUUID()
	if err != nil {
		t.Fatalf("newUUID: %v", err)
	}
	second, err := newUUID()
	if err != nil {
		t.Fatalf("newUUID: %v", err)
	}
	if !validUUID(first) || !validUUID(second) {
		t.Fatalf("generated invalid UUIDs: %q %q", first, second)
	}
	if first == second {
		t.Fatal("expected unique UUIDs")
	}
}

func TestParsePagination(t *testing.T) {
	tests := []struct {
		target  string
		page    int
		perPage int
		offset  int
		wantErr bool
	}{
		{target: "", page: 1, perPage: 20, offset: 0},
		{target: "?page=0&per_page=0", page: 1, perPage: 1, offset: 0},
		{target: "?page=3&per_page=10", page: 3, perPage: 10, offset: 20},
		{target: "?per_page=500", page: 1, perPage: 100, offset: 0},
		{target: "?page=abc", wantErr: true},
		{target: "?page=-1", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.target, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/x"+test.target, nil)
			got, err := parsePagination(r)
			if test.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.page != test.page || got.perPage != test.perPage || got.offset != test.offset {
				t.Fatalf("got page=%d perPage=%d offset=%d", got.page, got.perPage, got.offset)
			}
		})
	}
}

func TestFormatTimestamp(t *testing.T) {
	instant := time.Date(2026, 7, 27, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		value any
		want  string
	}{
		{name: "time", value: instant, want: "2026-07-27T10:00:00Z"},
		{name: "rfc3339", value: "2026-07-27T10:00:00Z", want: "2026-07-27T10:00:00Z"},
		{name: "sqlite", value: "2026-07-27 10:00:00", want: "2026-07-27T10:00:00Z"},
		{name: "bytes", value: []byte("2026-07-27 10:00:00"), want: "2026-07-27T10:00:00Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := formatTimestamp(test.value)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != test.want {
				t.Fatalf("got %q, want %q", got, test.want)
			}
		})
	}

	if _, err := formatTimestamp("not a timestamp"); err == nil {
		t.Fatal("expected error for invalid timestamp")
	}
	if _, err := formatTimestamp(nil); err == nil {
		t.Fatal("expected error for nil timestamp")
	}
}

func TestValidUUID(t *testing.T) {
	if !validUUID(testUUID) {
		t.Fatal("expected valid UUID")
	}
	if validUUID("not-a-uuid") || validUUID("") {
		t.Fatal("expected invalid UUID")
	}
}

func TestAnonymousPublicIssueReadsAndConcealedPrivateReads(t *testing.T) {
	st, seed := newIssueTestStore(t)
	ctx := context.Background()

	publicRepo := "00000000-0000-4000-8000-000000000040"
	now := storedTime(time.Now().UTC())
	if _, err := st.db.Exec(`
		INSERT INTO repositories (id, project_id, owner_id, slug, name, visibility, created_at)
		VALUES (?, ?, ?, ?, ?, 'public', ?)`,
		publicRepo, seed.projectID, "repo-owner-1", "public-repo", "Public Repo", now); err != nil {
		t.Fatalf("seed public repository: %v", err)
	}

	privateIssue, err := st.createIssue(ctx, seed.repository, "repo-owner-1", "Private issue", "Private body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create private issue: %v", err)
	}
	publicIssue, err := st.createIssue(ctx, publicRepo, "repo-owner-1", "Public issue", "Public body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create public issue: %v", err)
	}
	if _, err := st.createLabel(ctx, publicRepo, "repo-owner-1", "bug", "#f00", ""); err != nil && !errors.Is(err, errConflict) {
		t.Fatalf("create public label: %v", err)
	}

	mux := http.NewServeMux()
	register(mux, st, func(r *http.Request) (string, error) {
		id := r.Header.Get("X-Test-User")
		if id == "" {
			return "", errors.New("no session")
		}
		return id, nil
	})
	read := func(target, userID string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, target, strings.NewReader(""))
		if userID != "" {
			req.Header.Set("X-Test-User", userID)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	publicPaths := []string{
		"/api/v1/repos/" + publicRepo + "/issues",
		"/api/v1/repos/" + publicRepo + "/issues/" + publicIssue.ID,
		"/api/v1/repos/" + publicRepo + "/labels",
		"/api/v1/repos/" + publicRepo + "/milestones",
	}
	privatePaths := []string{
		"/api/v1/repos/" + seed.repository + "/issues",
		"/api/v1/repos/" + seed.repository + "/issues/" + privateIssue.ID,
		"/api/v1/repos/" + seed.repository + "/labels",
		"/api/v1/repos/" + seed.repository + "/milestones",
	}

	for _, target := range publicPaths {
		if rec := read(target, ""); rec.Code != http.StatusOK {
			t.Fatalf("anonymous public %s = %d: %s", target, rec.Code, rec.Body.String())
		}
		if rec := read(target, "outsider"); rec.Code != http.StatusOK {
			t.Fatalf("authenticated public %s = %d: %s", target, rec.Code, rec.Body.String())
		}
	}
	for _, target := range privatePaths {
		if rec := read(target, ""); rec.Code != http.StatusNotFound {
			t.Fatalf("anonymous private %s = %d, want 404", target, rec.Code)
		}
		// Authenticated non-members stay forbidden; only anonymous callers get
		// the concealing 404.
		if rec := read(target, "outsider"); rec.Code != http.StatusForbidden {
			t.Fatalf("outsider private %s = %d, want 403", target, rec.Code)
		}
		if rec := read(target, "repo-owner-1"); rec.Code != http.StatusOK {
			t.Fatalf("authenticated private %s = %d: %s", target, rec.Code, rec.Body.String())
		}
	}
}
