package issueapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"
)

func addExtensionUser(t *testing.T, st *sqlStore, id, username string) {
	t.Helper()
	if _, err := st.db.Exec(
		`INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)`,
		id, username, username+"@example.com", storedTime(time.Now().UTC()),
	); err != nil {
		t.Fatalf("seed user %s: %v", username, err)
	}
}

func updateIssueCreatedAt(t *testing.T, st *sqlStore, issueID string, created time.Time) {
	t.Helper()
	if _, err := st.db.Exec(`UPDATE issues SET created_at = ? WHERE id = ?`, storedTime(created), issueID); err != nil {
		t.Fatalf("update issue created_at: %v", err)
	}
}

// extensionSeed creates three issues with distinct labels, milestones,
// assignees, and comment counts for the filter and hydration tests.
func extensionSeed(t *testing.T, st *sqlStore, seed issueTestSeed) (login, crash, docs string) {
	t.Helper()
	ctx := context.Background()
	addMember := func(id, userID, role string) {
		if _, err := st.db.Exec(
			`INSERT INTO memberships (id, organisation_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
			id, seed.orgID, userID, role, storedTime(time.Now().UTC()),
		); err != nil {
			t.Fatalf("seed membership %s: %v", userID, err)
		}
	}
	addMember("m-dev-ext", "dev-1", "developer")
	addMember("m-other-ext", "other-1", "developer")
	addExtensionUser(t, st, "dev-1", "dev")
	addExtensionUser(t, st, "other-1", "other")

	bug, err := st.createLabel(ctx, seed.repository, "owner-1", "bug", "#ff0000", "")
	if err != nil {
		t.Fatalf("create bug label: %v", err)
	}
	ui, err := st.createLabel(ctx, seed.repository, "owner-1", "ui", "#00ff00", "")
	if err != nil {
		t.Fatalf("create ui label: %v", err)
	}
	milestone, err := st.createMilestone(ctx, seed.repository, "owner-1", "v1", "", "", "open")
	if err != nil {
		t.Fatalf("create milestone: %v", err)
	}

	a, err := st.createIssue(ctx, seed.repository, "owner-1", "Login fails", "Cannot sign in", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create login issue: %v", err)
	}
	b, err := st.createIssue(ctx, seed.repository, "owner-1", "Crash on save", "login page crashes", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create crash issue: %v", err)
	}
	c, err := st.createIssue(ctx, seed.repository, "owner-1", "Docs", "update readme", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create docs issue: %v", err)
	}

	if _, err := st.replaceIssueLabels(ctx, seed.repository, a.ID, "owner-1", []string{bug.ID, ui.ID}); err != nil {
		t.Fatalf("assign labels to login: %v", err)
	}
	if _, err := st.replaceIssueLabels(ctx, seed.repository, b.ID, "owner-1", []string{bug.ID}); err != nil {
		t.Fatalf("assign labels to crash: %v", err)
	}
	if _, err := st.replaceIssueLabels(ctx, seed.repository, c.ID, "owner-1", []string{ui.ID}); err != nil {
		t.Fatalf("assign labels to docs: %v", err)
	}
	if _, err := st.setIssueMilestone(ctx, seed.repository, a.ID, "owner-1", &milestone.ID); err != nil {
		t.Fatalf("assign milestone to login: %v", err)
	}
	if _, err := st.setIssueMilestone(ctx, seed.repository, c.ID, "owner-1", &milestone.ID); err != nil {
		t.Fatalf("assign milestone to docs: %v", err)
	}
	if _, err := st.replaceIssueAssignees(ctx, seed.repository, a.ID, "owner-1", []string{"dev-1"}); err != nil {
		t.Fatalf("assign dev to login: %v", err)
	}
	if _, err := st.replaceIssueAssignees(ctx, seed.repository, c.ID, "owner-1", []string{"other-1"}); err != nil {
		t.Fatalf("assign other to docs: %v", err)
	}
	if _, err := st.createComment(ctx, a.ID, "owner-1", "first"); err != nil {
		t.Fatalf("comment: %v", err)
	}
	if _, err := st.createComment(ctx, a.ID, "owner-1", "second"); err != nil {
		t.Fatalf("comment: %v", err)
	}
	if _, err := st.createComment(ctx, c.ID, "owner-1", "third"); err != nil {
		t.Fatalf("comment: %v", err)
	}

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	updateIssueCreatedAt(t, st, a.ID, base)
	updateIssueCreatedAt(t, st, b.ID, base.Add(time.Hour))
	updateIssueCreatedAt(t, st, c.ID, base.Add(2*time.Hour))
	return a.ID, b.ID, c.ID
}

func TestSQLStoreIssueFilters(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	loginID, crashID, docsID := extensionSeed(t, st, seed)

	labelBug := issueLabelID(t, st, seed.repository, "bug")
	labelUI := issueLabelID(t, st, seed.repository, "ui")
	milestoneID := milestoneIDForRepo(t, st, seed.repository, "v1")

	cases := []struct {
		name   string
		filter issueFilter
		want   []string
	}{
		{"query matches title case-insensitively", issueFilter{Query: "LOGIN"}, []string{crashID, loginID}},
		{"query matches body", issueFilter{Query: "readme"}, []string{docsID}},
		{"query escapes wildcards", issueFilter{Query: "%"}, nil},
		{"single label", issueFilter{LabelIDs: []string{labelBug}}, []string{crashID, loginID}},
		{"all labels required", issueFilter{LabelIDs: []string{labelBug, labelUI}}, []string{loginID}},
		{"milestone assigned", issueFilter{Milestone: stringPointer(milestoneID)}, []string{docsID, loginID}},
		{"no milestone", issueFilter{Milestone: stringPointer("")}, []string{crashID}},
		{"assignee assigned", issueFilter{Assignee: stringPointer("dev-1")}, []string{loginID}},
		{"no assignee", issueFilter{Assignee: stringPointer("")}, []string{crashID}},
		{"title ascending", issueFilter{Sort: "title", Order: "asc"}, []string{crashID, docsID, loginID}},
		{"title descending", issueFilter{Sort: "title", Order: "desc"}, []string{loginID, docsID, crashID}},
		{"created ascending", issueFilter{Sort: "created", Order: "asc"}, []string{loginID, crashID, docsID}},
		{"default newest first", issueFilter{}, []string{docsID, crashID, loginID}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			items, total, err := st.listRepositoryIssues(ctx, seed.repository, testCase.filter, 50, 0)
			if err != nil {
				t.Fatalf("listRepositoryIssues: %v", err)
			}
			if total != len(testCase.want) {
				t.Fatalf("total = %d, want %d", total, len(testCase.want))
			}
			if len(items) != len(testCase.want) {
				t.Fatalf("items = %d, want %d", len(items), len(testCase.want))
			}
			for i, id := range testCase.want {
				if items[i].ID != id {
					t.Fatalf("item %d = %s, want %s", i, items[i].ID, id)
				}
			}
		})
	}
}

func issueLabelID(t *testing.T, st *sqlStore, repositoryID, name string) string {
	t.Helper()
	var id string
	if err := st.db.QueryRow(`SELECT id FROM labels WHERE repository_id = ? AND name = ?`, repositoryID, name).Scan(&id); err != nil {
		t.Fatalf("lookup label %s: %v", name, err)
	}
	return id
}

func milestoneIDForRepo(t *testing.T, st *sqlStore, repositoryID, title string) string {
	t.Helper()
	var id string
	if err := st.db.QueryRow(`SELECT id FROM milestones WHERE repository_id = ? AND title = ?`, repositoryID, title).Scan(&id); err != nil {
		t.Fatalf("lookup milestone %s: %v", title, err)
	}
	return id
}

func stringPointer(value string) *string { return &value }

func TestSQLStoreIssueHydration(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	loginID, crashID, _ := extensionSeed(t, st, seed)

	items, _, err := st.listRepositoryIssues(ctx, seed.repository, issueFilter{}, 50, 0)
	if err != nil {
		t.Fatalf("listRepositoryIssues: %v", err)
	}
	byID := make(map[string]issueDTO, len(items))
	for _, item := range items {
		byID[item.ID] = item
	}

	login := byID[loginID]
	if login.AuthorUsername != "owner" {
		t.Fatalf("author_username = %q, want owner", login.AuthorUsername)
	}
	if len(login.Labels) != 2 || login.Labels[0].Name != "bug" || login.Labels[1].Name != "ui" {
		t.Fatalf("labels = %+v", login.Labels)
	}
	if login.Labels[0].ID == "" || login.Labels[0].Color == "" {
		t.Fatalf("label summary is missing fields: %+v", login.Labels[0])
	}
	if login.Milestone == nil || login.Milestone.Title != "v1" || login.Milestone.State != "open" {
		t.Fatalf("milestone = %+v", login.Milestone)
	}
	if len(login.Assignees) != 1 || login.Assignees[0].ID != "dev-1" || login.Assignees[0].Username != "dev" {
		t.Fatalf("assignees = %+v", login.Assignees)
	}
	if login.CommentsCount != 2 {
		t.Fatalf("comments_count = %d, want 2", login.CommentsCount)
	}

	crash := byID[crashID]
	if crash.Milestone != nil {
		t.Fatalf("crash milestone = %+v, want nil", crash.Milestone)
	}
	if len(crash.Assignees) != 0 {
		t.Fatalf("crash assignees = %+v, want empty", crash.Assignees)
	}
	if crash.CommentsCount != 0 {
		t.Fatalf("crash comments_count = %d, want 0", crash.CommentsCount)
	}

	// The point lookup exposes the same additive fields.
	single, err := st.getIssue(ctx, loginID, "owner-1")
	if err != nil {
		t.Fatalf("getIssue: %v", err)
	}
	if single.AuthorUsername != "owner" || len(single.Labels) != 2 || single.CommentsCount != 2 {
		t.Fatalf("getIssue hydration = %+v", single)
	}
}

func TestSQLStoreCreateIssueWithOptions(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	addExtensionUser(t, st, "dev-1", "dev")

	label, err := st.createLabel(ctx, seed.repository, "owner-1", "bug", "#ff0000", "")
	if err != nil {
		t.Fatalf("create label: %v", err)
	}
	milestone, err := st.createMilestone(ctx, seed.repository, "owner-1", "v1", "", "", "open")
	if err != nil {
		t.Fatalf("create milestone: %v", err)
	}

	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "With relations", "Body", issueCreateOptions{
		LabelIDs:    []string{label.ID},
		MilestoneID: &milestone.ID,
		AssigneeIDs: []string{"dev-1"},
	})
	if err != nil {
		t.Fatalf("createIssue with options: %v", err)
	}
	if len(issue.Labels) != 1 || issue.Labels[0].ID != label.ID {
		t.Fatalf("labels = %+v", issue.Labels)
	}
	if issue.Milestone == nil || issue.Milestone.ID != milestone.ID {
		t.Fatalf("milestone = %+v", issue.Milestone)
	}
	if len(issue.Assignees) != 1 || issue.Assignees[0].ID != "dev-1" {
		t.Fatalf("assignees = %+v", issue.Assignees)
	}

	before := countIssues(t, st)
	missingLabel := "00000000-0000-4000-8000-00000000abc1"
	if _, err := st.createIssue(ctx, seed.repository, "owner-1", "Bad", "Body", issueCreateOptions{LabelIDs: []string{missingLabel}}); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown label create = %v, want not found", err)
	}
	if _, err := st.createIssue(ctx, seed.repository, "owner-1", "Bad", "Body", issueCreateOptions{MilestoneID: &missingLabel}); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown milestone create = %v, want not found", err)
	}
	if _, err := st.createIssue(ctx, seed.repository, "owner-1", "Bad", "Body", issueCreateOptions{AssigneeIDs: []string{"missing-user"}}); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown assignee create = %v, want not found", err)
	}
	if after := countIssues(t, st); after != before {
		t.Fatalf("failed creates left issues behind: before=%d after=%d", before, after)
	}
}

func countIssues(t *testing.T, st *sqlStore) int {
	t.Helper()
	var count int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM issues`).Scan(&count); err != nil {
		t.Fatalf("count issues: %v", err)
	}
	return count
}

func TestSQLStoreIssueAssignees(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	addExtensionUser(t, st, "dev-1", "dev")
	addExtensionUser(t, st, "other-1", "other")

	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}

	assignees, err := st.replaceIssueAssignees(ctx, seed.repository, issue.ID, "owner-1", []string{"dev-1", "other-1"})
	if err != nil {
		t.Fatalf("replace assignees: %v", err)
	}
	if len(assignees) != 2 || assignees[0].Username != "dev" || assignees[1].Username != "other" {
		t.Fatalf("assignees = %+v", assignees)
	}

	listed, err := st.listIssueAssignees(ctx, seed.repository, issue.ID, "guest-1")
	if err != nil {
		t.Fatalf("list assignees: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("listed assignees = %+v", listed)
	}

	if _, err := st.replaceIssueAssignees(ctx, seed.repository, issue.ID, "guest-1", []string{"dev-1"}); !errors.Is(err, errForbidden) {
		t.Fatalf("guest replace = %v, want forbidden", err)
	}
	if _, err := st.replaceIssueAssignees(ctx, seed.repository, issue.ID, "owner-1", []string{"missing-user"}); !errors.Is(err, errNotFound) {
		t.Fatalf("unknown assignee = %v, want not found", err)
	}

	cleared, err := st.replaceIssueAssignees(ctx, seed.repository, issue.ID, "owner-1", nil)
	if err != nil {
		t.Fatalf("clear assignees: %v", err)
	}
	if len(cleared) != 0 {
		t.Fatalf("cleared assignees = %+v", cleared)
	}

	if _, err := st.replaceIssueAssignees(ctx, seed.repository, "00000000-0000-4000-8000-0000000000ff", "owner-1", nil); !errors.Is(err, errNotFound) {
		t.Fatalf("missing issue = %v, want not found", err)
	}
}

func TestSQLStoreAnonymousRelationReadsOnPublicRepository(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	publicRepo := "00000000-0000-4000-8000-000000000041"
	insertIssueRepository(t, st, seed, publicRepo, "public")
	addExtensionUser(t, st, "dev-1", "dev")

	label, err := st.createLabel(ctx, publicRepo, "repo-owner-1", "bug", "#ff0000", "")
	if err != nil {
		t.Fatalf("create label: %v", err)
	}
	milestone, err := st.createMilestone(ctx, publicRepo, "repo-owner-1", "v1", "", "", "open")
	if err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	issue, err := st.createIssue(ctx, publicRepo, "repo-owner-1", "Public", "Body", issueCreateOptions{
		LabelIDs:    []string{label.ID},
		MilestoneID: &milestone.ID,
		AssigneeIDs: []string{"dev-1"},
	})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}

	if labels, err := st.listLabels(ctx, publicRepo, ""); err != nil || len(labels) != 1 {
		t.Fatalf("anonymous listLabels = %+v, %v", labels, err)
	}
	if milestones, err := st.listMilestones(ctx, publicRepo, ""); err != nil || len(milestones) != 1 {
		t.Fatalf("anonymous listMilestones = %+v, %v", milestones, err)
	}
	if labels, err := st.listIssueLabels(ctx, publicRepo, issue.ID, ""); err != nil || len(labels) != 1 {
		t.Fatalf("anonymous listIssueLabels = %+v, %v", labels, err)
	}
	if assignees, err := st.listIssueAssignees(ctx, publicRepo, issue.ID, ""); err != nil || len(assignees) != 1 {
		t.Fatalf("anonymous listIssueAssignees = %+v, %v", assignees, err)
	}

	// Private repositories stay concealed from anonymous callers.
	if _, err := st.listLabels(ctx, seed.repository, ""); !errors.Is(err, errNotFound) {
		t.Fatalf("anonymous private labels = %v, want not found", err)
	}
	if _, err := st.listMilestones(ctx, seed.repository, ""); !errors.Is(err, errNotFound) {
		t.Fatalf("anonymous private milestones = %v, want not found", err)
	}
	// Writes remain authenticated and authorised.
	if _, err := st.createLabel(ctx, publicRepo, "", "anon", "#ffffff", ""); !errors.Is(err, errForbidden) {
		t.Fatalf("anonymous create label = %v, want forbidden", err)
	}
}

// Handler tests.

func TestListRepositoryIssuesAdditiveQueryParams(t *testing.T) {
	var got issueFilter
	fake := &fakeStore{
		listRepositoryIssuesFn: func(_ context.Context, _ string, filter issueFilter, limit, offset int) ([]issueDTO, int, error) {
			got = filter
			return []issueDTO{}, 0, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	labelA := "00000000-0000-4000-8000-0000000000a1"
	labelB := "00000000-0000-4000-8000-0000000000b2"
	milestoneID := "00000000-0000-4000-8000-0000000000c3"
	assigneeID := "00000000-0000-4000-8000-0000000000d4"
	target := "/api/v1/repos/" + testUUID + "/issues?q=Login&state=open&labels=" + labelA + "," + labelB +
		"&milestone=" + milestoneID + "&assignee=" + assigneeID + "&sort=title&order=asc&page=2&per_page=5"

	rec := request(t, mux, target)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got.Query != "Login" || got.State != "open" {
		t.Fatalf("filter = %+v", got)
	}
	if len(got.LabelIDs) != 2 || got.LabelIDs[0] != labelA || got.LabelIDs[1] != labelB {
		t.Fatalf("label filter = %+v", got.LabelIDs)
	}
	if got.Milestone == nil || *got.Milestone != milestoneID {
		t.Fatalf("milestone filter = %+v", got.Milestone)
	}
	if got.Assignee == nil || *got.Assignee != assigneeID {
		t.Fatalf("assignee filter = %+v", got.Assignee)
	}
	if got.Sort != "title" || got.Order != "asc" {
		t.Fatalf("sort/order = %q/%q", got.Sort, got.Order)
	}

	rec = request(t, mux, "/api/v1/repos/"+testUUID+"/issues?milestone=none&assignee=none")
	if rec.Code != http.StatusOK {
		t.Fatalf("none filters status = %d", rec.Code)
	}
	if got.Milestone == nil || *got.Milestone != "" || got.Assignee == nil || *got.Assignee != "" {
		t.Fatalf("none filters = %+v / %+v", got.Milestone, got.Assignee)
	}
}

func TestListRepositoryIssuesInvalidAdditiveValues(t *testing.T) {
	calls := 0
	fake := &fakeStore{
		listRepositoryIssuesFn: func(context.Context, string, issueFilter, int, int) ([]issueDTO, int, error) {
			calls++
			return nil, 0, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	targets := []string{
		"/api/v1/repos/" + testUUID + "/issues?sort=bogus",
		"/api/v1/repos/" + testUUID + "/issues?order=bogus",
		"/api/v1/repos/" + testUUID + "/issues?labels=not-a-uuid",
		"/api/v1/repos/" + testUUID + "/issues?milestone=not-a-uuid",
		"/api/v1/repos/" + testUUID + "/issues?assignee=not-a-uuid",
	}
	for _, target := range targets {
		rec := request(t, mux, target)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s status = %d, want 400", target, rec.Code)
		}
	}
	if calls != 0 {
		t.Fatalf("store called %d times for invalid filters", calls)
	}
}

func TestCreateIssueWithOptionalFields(t *testing.T) {
	var gotOptions issueCreateOptions
	fake := &fakeStore{
		createIssueFn: func(_ context.Context, repositoryID, authorID, title, body string, options issueCreateOptions) (issueDTO, error) {
			gotOptions = options
			return issueDTO{ID: testUUID, RepositoryID: repositoryID, Title: title, Body: body, State: "open", AuthorID: authorID,
				Labels: []labelSummaryDTO{}, Assignees: []assigneeSummaryDTO{}}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	labelID := "00000000-0000-4000-8000-0000000000a1"
	milestoneID := "00000000-0000-4000-8000-0000000000c3"
	assigneeID := "00000000-0000-4000-8000-0000000000d4"
	body := `{"title":"Bug","body":"Broken","label_ids":["` + labelID + `"],"milestone_id":"` + milestoneID + `","assignee_ids":["` + assigneeID + `"]}`
	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	if len(gotOptions.LabelIDs) != 1 || gotOptions.LabelIDs[0] != labelID {
		t.Fatalf("label ids = %+v", gotOptions.LabelIDs)
	}
	if gotOptions.MilestoneID == nil || *gotOptions.MilestoneID != milestoneID {
		t.Fatalf("milestone = %+v", gotOptions.MilestoneID)
	}
	if len(gotOptions.AssigneeIDs) != 1 || gotOptions.AssigneeIDs[0] != assigneeID {
		t.Fatalf("assignee ids = %+v", gotOptions.AssigneeIDs)
	}
}

func TestCreateIssueInvalidOptionalIDs(t *testing.T) {
	called := false
	fake := &fakeStore{
		createIssueFn: func(context.Context, string, string, string, string, issueCreateOptions) (issueDTO, error) {
			called = true
			return issueDTO{}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	bodies := []string{
		`{"title":"Bug","body":"x","label_ids":["bad"]}`,
		`{"title":"Bug","body":"x","milestone_id":"bad"}`,
		`{"title":"Bug","body":"x","assignee_ids":["bad"]}`,
	}
	for _, body := range bodies {
		rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("body %s status = %d, want 422", body, rec.Code)
		}
	}
	if called {
		t.Fatal("store should not be called with invalid optional IDs")
	}
}

func TestIssueAssigneeRoutes(t *testing.T) {
	var gotCaller string
	var gotIDs []string
	assigneeID := "00000000-0000-4000-8000-0000000000d4"
	fake := &fakeStore{
		listIssueAssigneesFn: func(_ context.Context, repositoryID, issueID, userID string) ([]assigneeSummaryDTO, error) {
			gotCaller = userID
			return []assigneeSummaryDTO{{ID: assigneeID, Username: "dev"}}, nil
		},
		replaceIssueAssigneesFn: func(_ context.Context, repositoryID, issueID, userID string, assigneeIDs []string) ([]assigneeSummaryDTO, error) {
			gotIDs = assigneeIDs
			return []assigneeSummaryDTO{{ID: assigneeID, Username: "dev"}}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := request(t, mux, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/assignees")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d: %s", rec.Code, rec.Body.String())
	}
	if gotCaller != "user-1" {
		t.Fatalf("GET caller = %q", gotCaller)
	}
	var got issueAssigneesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got.Assignees) != 1 || got.Assignees[0].Username != "dev" {
		t.Fatalf("assignees = %+v", got.Assignees)
	}

	body := `{"assignee_ids":["` + assigneeID + `","` + assigneeID + `"]}`
	rec = requestWith(t, mux, http.MethodPut, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/assignees", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT status = %d: %s", rec.Code, rec.Body.String())
	}
	if len(gotIDs) != 1 || gotIDs[0] != assigneeID {
		t.Fatalf("PUT ids = %+v, want deduplicated", gotIDs)
	}

	rec = requestWith(t, mux, http.MethodPut, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/assignees", `{}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("PUT missing field status = %d, want 400", rec.Code)
	}
	rec = requestWith(t, mux, http.MethodPut, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/assignees", `{"assignee_ids":["bad"]}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("PUT invalid id status = %d, want 422", rec.Code)
	}
}

func TestAnonymousReadOnlyIssueRelations(t *testing.T) {
	var gotLabelCaller, gotMilestoneCaller, gotIssueLabelCaller, gotAssigneeCaller string
	fake := newLabelFakeStore()
	fake.listLabelsFn = func(_ context.Context, _, userID string) ([]labelDTO, error) {
		gotLabelCaller = userID
		return []labelDTO{}, nil
	}
	fake.listMilestonesFn = func(_ context.Context, _, userID string) ([]milestoneDTO, error) {
		gotMilestoneCaller = userID
		return []milestoneDTO{}, nil
	}
	fake.listIssueLabelsFn = func(_ context.Context, _, _, userID string) ([]labelDTO, error) {
		gotIssueLabelCaller = userID
		return []labelDTO{}, nil
	}
	fake.listIssueAssigneesFn = func(_ context.Context, _, _, userID string) ([]assigneeSummaryDTO, error) {
		gotAssigneeCaller = userID
		return []assigneeSummaryDTO{}, nil
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser(""))

	for _, target := range []string{
		"/api/v1/repos/" + testUUID + "/labels",
		"/api/v1/repos/" + testUUID + "/milestones",
		"/api/v1/repos/" + testUUID + "/issues/" + testUUID + "/labels",
		"/api/v1/repos/" + testUUID + "/issues/" + testUUID + "/assignees",
	} {
		rec := request(t, mux, target)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d, want 200: %s", target, rec.Code, rec.Body.String())
		}
	}
	if gotLabelCaller != "" || gotMilestoneCaller != "" || gotIssueLabelCaller != "" || gotAssigneeCaller != "" {
		t.Fatalf("anonymous callers = %q %q %q %q", gotLabelCaller, gotMilestoneCaller, gotIssueLabelCaller, gotAssigneeCaller)
	}
}

// TestIssueResponseBackwardsCompatible verifies that clients that only send the
// historical fields keep working and still receive every additive field.
func TestIssueResponseBackwardsCompatible(t *testing.T) {
	fake := &fakeStore{
		createIssueFn: func(_ context.Context, repositoryID, authorID, title, body string, options issueCreateOptions) (issueDTO, error) {
			if len(options.LabelIDs) != 0 || options.MilestoneID != nil || len(options.AssigneeIDs) != 0 {
				return issueDTO{}, errors.New("unexpected options for a title/body request")
			}
			return issueDTO{
				ID:             testUUID,
				RepositoryID:   repositoryID,
				Title:          title,
				Body:           body,
				State:          "open",
				AuthorID:       authorID,
				AuthorUsername: "user",
				CreatedAt:      "2026-01-01T00:00:00Z",
				UpdatedAt:      "2026-01-01T00:00:00Z",
				Labels:         []labelSummaryDTO{},
				Assignees:      []assigneeSummaryDTO{},
			}, nil
		},
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/issues", `{"title":"Legacy","body":"Client"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, key := range []string{"id", "repository_id", "title", "body", "state", "author_id", "created_at", "updated_at"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("legacy field %q missing from response: %v", key, body)
		}
	}
	for _, key := range []string{"author_username", "labels", "milestone", "assignees", "comments_count"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("additive field %q missing from response: %v", key, body)
		}
	}
	if body["author_username"] != "user" {
		t.Fatalf("author_username = %v", body["author_username"])
	}
	if labels, ok := body["labels"].([]any); !ok || len(labels) != 0 {
		t.Fatalf("labels = %v, want []", body["labels"])
	}
	if body["milestone"] != nil {
		t.Fatalf("milestone = %v, want null", body["milestone"])
	}
	if count, ok := body["comments_count"].(float64); !ok || count != 0 {
		t.Fatalf("comments_count = %v, want 0", body["comments_count"])
	}
}

func TestCreateIssueRelationsRespectRepositoryWritePermission(t *testing.T) {
	ctx := t.Context()
	st, seed := newIssueTestStore(t)
	addExtensionUser(t, st, "reporter-1", "reporter")
	addExtensionUser(t, st, "writer-1", "writer")
	if _, err := st.db.Exec(
		`INSERT INTO memberships (id, organisation_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		"membership-reporter", seed.orgID, "reporter-1", "reporter", storedTime(time.Now().UTC()),
	); err != nil {
		t.Fatal(err)
	}
	insertIssueCollaborator(t, st, seed.repository, "writer-1", "write")
	label, err := st.createLabel(ctx, seed.repository, "owner-1", "bug", "#ff0000", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.createIssue(ctx, seed.repository, "reporter-1", "Report", "Body", issueCreateOptions{}); err != nil {
		t.Fatalf("reporter should be able to create title/body issue: %v", err)
	}
	before := countIssues(t, st)
	if _, err := st.createIssue(ctx, seed.repository, "reporter-1", "Blocked", "Body", issueCreateOptions{LabelIDs: []string{label.ID}}); !errors.Is(err, errForbidden) {
		t.Fatalf("reporter setting a label: %v, want forbidden", err)
	}
	if after := countIssues(t, st); after != before {
		t.Fatalf("forbidden attempt created an issue: %d to %d", before, after)
	}
	issue, err := st.createIssue(ctx, seed.repository, "writer-1", "Labeled", "Body", issueCreateOptions{LabelIDs: []string{label.ID}})
	if err != nil || len(issue.Labels) != 1 || issue.Labels[0].ID != label.ID {
		t.Fatalf("write collaborator creation = %+v, %v", issue, err)
	}
	if _, err := st.db.Exec(`UPDATE repositories SET archived = TRUE WHERE id = ?`, seed.repository); err != nil {
		t.Fatal(err)
	}
	if _, err := st.createIssue(ctx, seed.repository, "owner-1", "Archived", "Body", issueCreateOptions{}); !errors.Is(err, errForbidden) {
		t.Fatalf("archived creation: %v, want forbidden", err)
	}
}
