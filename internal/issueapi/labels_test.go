package issueapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func addMembership(t *testing.T, st *sqlStore, seed issueTestSeed, id, userID, role string) {
	t.Helper()
	if _, err := st.db.Exec(
		`INSERT INTO memberships (id, organisation_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		id, seed.orgID, userID, role, storedTime(time.Now().UTC()),
	); err != nil {
		t.Fatalf("seed membership %s: %v", role, err)
	}
}

func addRepository(t *testing.T, st *sqlStore, seed issueTestSeed, id, slug string) {
	t.Helper()
	if _, err := st.db.Exec(
		`INSERT INTO repositories (id, project_id, owner_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		id, seed.projectID, "repo-owner-1", slug, slug, storedTime(time.Now().UTC()),
	); err != nil {
		t.Fatalf("seed repository %s: %v", slug, err)
	}
}

func TestSQLStoreLabelCRUD(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	addMembership(t, st, seed, "m-dev", "dev-1", "developer")
	addMembership(t, st, seed, "m-reporter", "reporter-1", "reporter")

	label, err := st.createLabel(ctx, seed.repository, "dev-1", "bug", "#AABBCC", "Something is broken")
	if err != nil {
		t.Fatalf("create label: %v", err)
	}
	if label.Color != "#aabbcc" {
		t.Fatalf("color = %q, want lower-case hex", label.Color)
	}
	if label.RepositoryID != seed.repository || label.Name != "bug" {
		t.Fatalf("unexpected label %+v", label)
	}
	if label.CreatedAt == "" {
		t.Fatal("created_at is empty")
	}

	if _, err := st.createLabel(ctx, seed.repository, "dev-1", "bug", "#ffffff", ""); !errors.Is(err, errConflict) {
		t.Fatalf("duplicate label = %v, want errConflict", err)
	}
	// The same name is allowed in another repository.
	otherRepo := "00000000-0000-4000-8000-000000000031"
	addRepository(t, st, seed, otherRepo, "other")
	if _, err := st.createLabel(ctx, otherRepo, "owner-1", "bug", "#ffffff", ""); err != nil {
		t.Fatalf("same name in another repository: %v", err)
	}

	if _, err := st.createLabel(ctx, seed.repository, "guest-1", "guest", "#ffffff", ""); !errors.Is(err, errForbidden) {
		t.Fatalf("guest create = %v, want forbidden", err)
	}
	if _, err := st.createLabel(ctx, seed.repository, "reporter-1", "reporter", "#ffffff", ""); !errors.Is(err, errForbidden) {
		t.Fatalf("reporter create = %v, want forbidden", err)
	}

	updated, err := st.updateLabel(ctx, seed.repository, label.ID, "dev-1", "Bug", "#00FF00", "Updated")
	if err != nil {
		t.Fatalf("update label: %v", err)
	}
	if updated.Name != "Bug" || updated.Color != "#00ff00" || updated.Description != "Updated" {
		t.Fatalf("unexpected updated label %+v", updated)
	}
	if _, err := st.updateLabel(ctx, seed.repository, "00000000-0000-4000-8000-0000000000ff", "dev-1", "x", "#ffffff", ""); !errors.Is(err, errNotFound) {
		t.Fatalf("update missing = %v, want not found", err)
	}

	labels, err := st.listLabels(ctx, seed.repository, "guest-1")
	if err != nil {
		t.Fatalf("list labels as guest: %v", err)
	}
	if len(labels) != 1 || labels[0].ID != label.ID {
		t.Fatalf("list labels = %+v", labels)
	}

	// Assignment rows are removed with the label.
	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}
	if _, err := st.replaceIssueLabels(ctx, seed.repository, issue.ID, "dev-1", []string{label.ID}); err != nil {
		t.Fatalf("assign label: %v", err)
	}
	if err := st.deleteLabel(ctx, seed.repository, label.ID, "dev-1"); !errors.Is(err, errForbidden) {
		t.Fatalf("developer delete = %v, want forbidden", err)
	}
	if err := st.deleteLabel(ctx, seed.repository, label.ID, "owner-1"); err != nil {
		t.Fatalf("delete label: %v", err)
	}
	assigned, err := st.listIssueLabels(ctx, seed.repository, issue.ID, "owner-1")
	if err != nil {
		t.Fatalf("list issue labels after delete: %v", err)
	}
	if len(assigned) != 0 {
		t.Fatalf("label associations remain after delete: %+v", assigned)
	}
	if err := st.deleteLabel(ctx, seed.repository, label.ID, "owner-1"); !errors.Is(err, errNotFound) {
		t.Fatalf("delete missing = %v, want not found", err)
	}
}

func TestSQLStoreMilestoneCRUD(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	addMembership(t, st, seed, "m-dev", "dev-1", "developer")

	milestone, err := st.createMilestone(ctx, seed.repository, "dev-1", "v1.0", "First release", "2026-01-15T00:00:00Z", "open")
	if err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	if milestone.DueDate == nil || *milestone.DueDate != "2026-01-15T00:00:00Z" {
		t.Fatalf("due date = %v", milestone.DueDate)
	}
	if milestone.ClosedAt != nil {
		t.Fatalf("open milestone has closed_at %v", milestone.ClosedAt)
	}

	closed, err := st.createMilestone(ctx, seed.repository, "owner-1", "v0.9", "", "", "closed")
	if err != nil {
		t.Fatalf("create closed milestone: %v", err)
	}
	if closed.ClosedAt == nil {
		t.Fatal("closed milestone is missing closed_at")
	}

	reopened, err := st.updateMilestone(ctx, seed.repository, closed.ID, "owner-1", "v0.9", "", "", "open")
	if err != nil {
		t.Fatalf("reopen milestone: %v", err)
	}
	if reopened.ClosedAt != nil {
		t.Fatalf("reopened milestone still has closed_at %v", reopened.ClosedAt)
	}
	if reopened.DueDate != nil {
		t.Fatalf("reopened milestone due_date = %v, want nil", reopened.DueDate)
	}

	if _, err := st.updateMilestone(ctx, seed.repository, "00000000-0000-4000-8000-0000000000ff", "owner-1", "x", "", "", "open"); !errors.Is(err, errNotFound) {
		t.Fatalf("update missing milestone = %v, want not found", err)
	}

	milestones, err := st.listMilestones(ctx, seed.repository, "guest-1")
	if err != nil {
		t.Fatalf("list milestones: %v", err)
	}
	if len(milestones) != 2 {
		t.Fatalf("milestone count = %d, want 2", len(milestones))
	}

	if err := st.deleteMilestone(ctx, seed.repository, milestone.ID, "dev-1"); !errors.Is(err, errForbidden) {
		t.Fatalf("developer delete = %v, want forbidden", err)
	}
	if err := st.deleteMilestone(ctx, seed.repository, milestone.ID, "owner-1"); err != nil {
		t.Fatalf("delete milestone: %v", err)
	}
	if err := st.deleteMilestone(ctx, seed.repository, milestone.ID, "owner-1"); !errors.Is(err, errNotFound) {
		t.Fatalf("delete missing = %v, want not found", err)
	}
}

func TestSQLStoreMilestoneProgressFollowsLinkedIssueStates(t *testing.T) {
	ctx := t.Context()
	st, seed := newIssueTestStore(t)
	createMilestone := func(title string) milestoneDTO {
		t.Helper()
		milestone, err := st.createMilestone(ctx, seed.repository, "owner-1", title, "", "", "open")
		if err != nil {
			t.Fatal(err)
		}
		return milestone
	}
	milestone, empty := createMilestone("Release"), createMilestone("Later")
	createIssue := func(title string, milestoneID *string) issueDTO {
		t.Helper()
		issue, err := st.createIssue(ctx, seed.repository, "owner-1", title, "", issueCreateOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if milestoneID != nil {
			if _, err := st.setIssueMilestone(ctx, seed.repository, issue.ID, "owner-1", milestoneID); err != nil {
				t.Fatal(err)
			}
		}
		return issue
	}
	first := createIssue("first", &milestone.ID)
	_ = createIssue("second", &milestone.ID)
	unlinked := createIssue("unlinked", nil)
	for _, id := range []string{first.ID, unlinked.ID} {
		if _, err := st.closeIssue(ctx, id, "owner-1"); err != nil {
			t.Fatal(err)
		}
	}
	check := func(expected milestoneProgress) {
		t.Helper()
		list, err := st.listMilestones(ctx, seed.repository, "guest-1")
		if err != nil || len(list) != 2 {
			t.Fatalf("list = %+v, err = %v", list, err)
		}
		for _, item := range list {
			want := milestoneProgress{}
			if item.ID == milestone.ID {
				want = expected
			} else if item.ID != empty.ID {
				t.Fatalf("unexpected milestone: %+v", item)
			}
			if item.Progress == nil || *item.Progress != want {
				t.Fatalf("milestone %q progress = %+v, want %+v", item.Title, item.Progress, want)
			}
		}
	}
	check(milestoneProgress{Closed: 1, Total: 2})
	if _, err := st.reopenIssue(ctx, first.ID, "owner-1"); err != nil {
		t.Fatal(err)
	}
	check(milestoneProgress{Closed: 0, Total: 2})
	if _, err := st.setIssueMilestone(ctx, seed.repository, first.ID, "owner-1", nil); err != nil {
		t.Fatal(err)
	}
	check(milestoneProgress{Closed: 0, Total: 1})
}

func TestSQLStoreIssueLabelAssignment(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	addMembership(t, st, seed, "m-dev", "dev-1", "developer")

	bug, err := st.createLabel(ctx, seed.repository, "owner-1", "bug", "#ff0000", "")
	if err != nil {
		t.Fatalf("create bug: %v", err)
	}
	feature, err := st.createLabel(ctx, seed.repository, "owner-1", "feature", "#00ff00", "")
	if err != nil {
		t.Fatalf("create feature: %v", err)
	}
	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}

	labels, err := st.replaceIssueLabels(ctx, seed.repository, issue.ID, "dev-1", []string{bug.ID, feature.ID})
	if err != nil {
		t.Fatalf("assign labels: %v", err)
	}
	if len(labels) != 2 || labels[0].Name != "bug" || labels[1].Name != "feature" {
		t.Fatalf("assigned labels = %+v", labels)
	}

	labels, err = st.replaceIssueLabels(ctx, seed.repository, issue.ID, "dev-1", []string{feature.ID})
	if err != nil {
		t.Fatalf("replace labels: %v", err)
	}
	if len(labels) != 1 || labels[0].ID != feature.ID {
		t.Fatalf("replaced labels = %+v", labels)
	}

	labels, err = st.replaceIssueLabels(ctx, seed.repository, issue.ID, "dev-1", nil)
	if err != nil {
		t.Fatalf("clear labels: %v", err)
	}
	if len(labels) != 0 {
		t.Fatalf("cleared labels = %+v", labels)
	}

	// A label from another repository cannot be attached.
	otherRepo := "00000000-0000-4000-8000-000000000031"
	addRepository(t, st, seed, otherRepo, "other")
	foreign, err := st.createLabel(ctx, otherRepo, "owner-1", "foreign", "#123456", "")
	if err != nil {
		t.Fatalf("create foreign label: %v", err)
	}
	if _, err := st.replaceIssueLabels(ctx, seed.repository, issue.ID, "dev-1", []string{foreign.ID}); !errors.Is(err, errNotFound) {
		t.Fatalf("cross-repository label = %v, want not found", err)
	}
	if _, err := st.replaceIssueLabels(ctx, otherRepo, issue.ID, "owner-1", nil); !errors.Is(err, errNotFound) {
		t.Fatalf("issue/repository mismatch = %v, want not found", err)
	}
	if _, err := st.replaceIssueLabels(ctx, seed.repository, issue.ID, "guest-1", []string{bug.ID}); !errors.Is(err, errForbidden) {
		t.Fatalf("guest assignment = %v, want forbidden", err)
	}
	if _, err := st.listIssueLabels(ctx, seed.repository, issue.ID, "guest-1"); err != nil {
		t.Fatalf("guest list issue labels: %v", err)
	}
}

func TestSQLStoreIssueMilestoneAssignment(t *testing.T) {
	ctx := context.Background()
	st, seed := newIssueTestStore(t)
	addMembership(t, st, seed, "m-dev", "dev-1", "developer")

	milestone, err := st.createMilestone(ctx, seed.repository, "owner-1", "v1.0", "", "", "open")
	if err != nil {
		t.Fatalf("create milestone: %v", err)
	}
	issue, err := st.createIssue(ctx, seed.repository, "owner-1", "Title", "Body", issueCreateOptions{})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}

	assigned, err := st.setIssueMilestone(ctx, seed.repository, issue.ID, "dev-1", &milestone.ID)
	if err != nil {
		t.Fatalf("assign milestone: %v", err)
	}
	if assigned == nil || assigned.ID != milestone.ID {
		t.Fatalf("assigned milestone = %+v", assigned)
	}

	// Replacing with nil clears the association.
	cleared, err := st.setIssueMilestone(ctx, seed.repository, issue.ID, "dev-1", nil)
	if err != nil {
		t.Fatalf("clear milestone: %v", err)
	}
	if cleared != nil {
		t.Fatalf("cleared milestone = %+v, want nil", cleared)
	}

	otherRepo := "00000000-0000-4000-8000-000000000031"
	addRepository(t, st, seed, otherRepo, "other")
	foreign, err := st.createMilestone(ctx, otherRepo, "owner-1", "foreign", "", "", "open")
	if err != nil {
		t.Fatalf("create foreign milestone: %v", err)
	}
	if _, err := st.setIssueMilestone(ctx, seed.repository, issue.ID, "dev-1", &foreign.ID); !errors.Is(err, errNotFound) {
		t.Fatalf("cross-repository milestone = %v, want not found", err)
	}
	if _, err := st.setIssueMilestone(ctx, otherRepo, issue.ID, "owner-1", &foreign.ID); !errors.Is(err, errNotFound) {
		t.Fatalf("issue/repository mismatch = %v, want not found", err)
	}
	if _, err := st.setIssueMilestone(ctx, seed.repository, issue.ID, "guest-1", &milestone.ID); !errors.Is(err, errForbidden) {
		t.Fatalf("guest assignment = %v, want forbidden", err)
	}

	// Deleting the milestone removes the association and leaves the issue.
	if _, err := st.setIssueMilestone(ctx, seed.repository, issue.ID, "owner-1", &milestone.ID); err != nil {
		t.Fatalf("reassign milestone: %v", err)
	}
	if err := st.deleteMilestone(ctx, seed.repository, milestone.ID, "owner-1"); err != nil {
		t.Fatalf("delete milestone: %v", err)
	}
	if _, err := st.queryOneIssue(ctx, issue.ID); err != nil {
		t.Fatalf("issue missing after milestone delete: %v", err)
	}
	var count int64
	if err := st.orm.WithContext(ctx).Model(&issueMilestoneRow{}).Where("milestone_id = ?", milestone.ID).Count(&count).Error; err != nil {
		t.Fatalf("count associations: %v", err)
	}
	if count != 0 {
		t.Fatalf("milestone associations remain: %d", count)
	}
}

// labelFakeStore keeps the existing fakeStore behaviour and adds the label
// persistence seam used by the new routes.
type labelFakeStore struct {
	*fakeStore
	listLabelsFn         func(context.Context, string, string) ([]labelDTO, error)
	createLabelFn        func(context.Context, string, string, string, string, string) (labelDTO, error)
	updateLabelFn        func(context.Context, string, string, string, string, string, string) (labelDTO, error)
	deleteLabelFn        func(context.Context, string, string, string) error
	listMilestonesFn     func(context.Context, string, string) ([]milestoneDTO, error)
	createMilestoneFn    func(context.Context, string, string, string, string, string, string) (milestoneDTO, error)
	updateMilestoneFn    func(context.Context, string, string, string, string, string, string, string) (milestoneDTO, error)
	deleteMilestoneFn    func(context.Context, string, string, string) error
	listIssueLabelsFn    func(context.Context, string, string, string) ([]labelDTO, error)
	replaceIssueLabelsFn func(context.Context, string, string, string, []string) ([]labelDTO, error)
	setIssueMilestoneFn  func(context.Context, string, string, string, *string) (*milestoneDTO, error)
}

func newLabelFakeStore() *labelFakeStore {
	return &labelFakeStore{fakeStore: &fakeStore{}}
}

func (f *labelFakeStore) listLabels(ctx context.Context, repositoryID, userID string) ([]labelDTO, error) {
	if f.listLabelsFn == nil {
		return nil, nil
	}
	return f.listLabelsFn(ctx, repositoryID, userID)
}

func (f *labelFakeStore) createLabel(ctx context.Context, repositoryID, userID, name, color, description string) (labelDTO, error) {
	if f.createLabelFn == nil {
		return labelDTO{}, nil
	}
	return f.createLabelFn(ctx, repositoryID, userID, name, color, description)
}

func (f *labelFakeStore) updateLabel(ctx context.Context, repositoryID, labelID, userID, name, color, description string) (labelDTO, error) {
	if f.updateLabelFn == nil {
		return labelDTO{}, nil
	}
	return f.updateLabelFn(ctx, repositoryID, labelID, userID, name, color, description)
}

func (f *labelFakeStore) deleteLabel(ctx context.Context, repositoryID, labelID, userID string) error {
	if f.deleteLabelFn == nil {
		return nil
	}
	return f.deleteLabelFn(ctx, repositoryID, labelID, userID)
}

func (f *labelFakeStore) listMilestones(ctx context.Context, repositoryID, userID string) ([]milestoneDTO, error) {
	if f.listMilestonesFn == nil {
		return nil, nil
	}
	return f.listMilestonesFn(ctx, repositoryID, userID)
}

func (f *labelFakeStore) createMilestone(ctx context.Context, repositoryID, userID, title, description, dueDate, state string) (milestoneDTO, error) {
	if f.createMilestoneFn == nil {
		return milestoneDTO{}, nil
	}
	return f.createMilestoneFn(ctx, repositoryID, userID, title, description, dueDate, state)
}

func (f *labelFakeStore) updateMilestone(ctx context.Context, repositoryID, milestoneID, userID, title, description, dueDate, state string) (milestoneDTO, error) {
	if f.updateMilestoneFn == nil {
		return milestoneDTO{}, nil
	}
	return f.updateMilestoneFn(ctx, repositoryID, milestoneID, userID, title, description, dueDate, state)
}

func (f *labelFakeStore) deleteMilestone(ctx context.Context, repositoryID, milestoneID, userID string) error {
	if f.deleteMilestoneFn == nil {
		return nil
	}
	return f.deleteMilestoneFn(ctx, repositoryID, milestoneID, userID)
}

func (f *labelFakeStore) listIssueLabels(ctx context.Context, repositoryID, issueID, userID string) ([]labelDTO, error) {
	if f.listIssueLabelsFn == nil {
		return nil, nil
	}
	return f.listIssueLabelsFn(ctx, repositoryID, issueID, userID)
}

func (f *labelFakeStore) replaceIssueLabels(ctx context.Context, repositoryID, issueID, userID string, labelIDs []string) ([]labelDTO, error) {
	if f.replaceIssueLabelsFn == nil {
		return nil, nil
	}
	return f.replaceIssueLabelsFn(ctx, repositoryID, issueID, userID, labelIDs)
}

func (f *labelFakeStore) setIssueMilestone(ctx context.Context, repositoryID, issueID, userID string, milestoneID *string) (*milestoneDTO, error) {
	if f.setIssueMilestoneFn == nil {
		return nil, nil
	}
	return f.setIssueMilestoneFn(ctx, repositoryID, issueID, userID, milestoneID)
}

func TestLabelRoutesRequireAuthentication(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, nil, func(*http.Request) (string, error) {
		return "", errors.New("no session")
	})
	targets := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/repos/" + testUUID + "/labels"},
		{http.MethodPatch, "/api/v1/repos/" + testUUID + "/labels/" + testUUID},
		{http.MethodDelete, "/api/v1/repos/" + testUUID + "/labels/" + testUUID},
		{http.MethodPost, "/api/v1/repos/" + testUUID + "/milestones"},
		{http.MethodPatch, "/api/v1/repos/" + testUUID + "/milestones/" + testUUID},
		{http.MethodDelete, "/api/v1/repos/" + testUUID + "/milestones/" + testUUID},
		{http.MethodPut, "/api/v1/repos/" + testUUID + "/issues/" + testUUID + "/labels"},
		{http.MethodPut, "/api/v1/repos/" + testUUID + "/issues/" + testUUID + "/assignees"},
		{http.MethodPatch, "/api/v1/repos/" + testUUID + "/issues/" + testUUID + "/milestone"},
	}
	for _, target := range targets {
		t.Run(target.method+" "+target.path, func(t *testing.T) {
			rec := requestWith(t, mux, target.method, target.path, "{}")
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401", rec.Code)
			}
		})
	}
}

func TestCreateLabelHandler(t *testing.T) {
	var gotName, gotColor, gotDescription string
	fake := newLabelFakeStore()
	fake.createLabelFn = func(_ context.Context, repositoryID, userID, name, color, description string) (labelDTO, error) {
		if repositoryID != testUUID || userID != "user-1" {
			return labelDTO{}, fmt.Errorf("unexpected arguments")
		}
		gotName, gotColor, gotDescription = name, color, description
		return labelDTO{ID: testUUID, Name: name, Color: color, Description: description}, nil
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/labels",
		`{"name":"  bug  ","color":"#AABBCC","description":"broken"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	if gotName != "bug" || gotColor != "#AABBCC" || gotDescription != "broken" {
		t.Fatalf("unexpected args name=%q color=%q description=%q", gotName, gotColor, gotDescription)
	}
}

func TestCreateLabelHandlerValidation(t *testing.T) {
	called := false
	fake := newLabelFakeStore()
	fake.createLabelFn = func(context.Context, string, string, string, string, string) (labelDTO, error) {
		called = true
		return labelDTO{}, nil
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing color", `{"name":"bug"}`, http.StatusBadRequest},
		{"empty name", `{"name":"  ","color":"#ffffff"}`, http.StatusUnprocessableEntity},
		{"long name", `{"name":"` + strings.Repeat("a", 65) + `","color":"#ffffff"}`, http.StatusUnprocessableEntity},
		{"bad color", `{"name":"bug","color":"red"}`, http.StatusUnprocessableEntity},
		{"long description", `{"name":"bug","color":"#ffffff","description":"` + strings.Repeat("a", 256) + `"}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/labels", tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
	if called {
		t.Fatal("store was called for invalid label input")
	}
}

func TestCreateLabelConflict(t *testing.T) {
	fake := newLabelFakeStore()
	fake.createLabelFn = func(context.Context, string, string, string, string, string) (labelDTO, error) {
		return labelDTO{}, fmt.Errorf("%w: label name", errConflict)
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/labels",
		`{"name":"bug","color":"#ffffff"}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
}

func TestCreateMilestoneHandler(t *testing.T) {
	var gotDueDate, gotState string
	fake := newLabelFakeStore()
	fake.createMilestoneFn = func(_ context.Context, repositoryID, userID, title, description, dueDate, state string) (milestoneDTO, error) {
		gotDueDate, gotState = dueDate, state
		return milestoneDTO{ID: testUUID, Title: title, Description: description, State: state}, nil
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/milestones",
		`{"title":"v1.0","description":"First","due_date":"2026-01-15","state":"closed"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	if gotDueDate != "2026-01-15T00:00:00Z" || gotState != "closed" {
		t.Fatalf("due=%q state=%q", gotDueDate, gotState)
	}
}

func TestMilestoneHandlerValidation(t *testing.T) {
	fake := newLabelFakeStore()
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing title", `{"description":"x"}`, http.StatusBadRequest},
		{"empty title", `{"title":"  "}`, http.StatusUnprocessableEntity},
		{"bad due date", `{"title":"v1","due_date":"soon"}`, http.StatusUnprocessableEntity},
		{"bad state", `{"title":"v1","state":"doing"}`, http.StatusUnprocessableEntity},
		{"long description", `{"title":"v1","description":"` + strings.Repeat("a", 4097) + `"}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := requestWith(t, mux, http.MethodPost, "/api/v1/repos/"+testUUID+"/milestones", tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestReplaceIssueLabelsHandler(t *testing.T) {
	var got []string
	fake := newLabelFakeStore()
	fake.replaceIssueLabelsFn = func(_ context.Context, repositoryID, issueID, userID string, labelIDs []string) ([]labelDTO, error) {
		got = labelIDs
		return []labelDTO{{ID: labelIDs[0], Name: "bug"}}, nil
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	body := `{"label_ids":["` + testUUID + `","` + testUUID + `"]}`
	rec := requestWith(t, mux, http.MethodPut, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/labels", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if len(got) != 1 {
		t.Fatalf("duplicate ids not collapsed: %v", got)
	}
	var response issueLabelsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if len(response.Labels) != 1 || response.Labels[0].Name != "bug" {
		t.Fatalf("unexpected response %+v", response)
	}
}

func TestReplaceIssueLabelsValidation(t *testing.T) {
	fake := newLabelFakeStore()
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing field", `{}`, http.StatusBadRequest},
		{"invalid id", `{"label_ids":["nope"]}`, http.StatusUnprocessableEntity},
		{"too many", `{"label_ids":[` + strings.TrimSuffix(strings.Repeat(`"`+testUUID+`",`, 101), ",") + `]}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := requestWith(t, mux, http.MethodPut, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/labels", tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestSetIssueMilestoneHandler(t *testing.T) {
	var got *string
	fake := newLabelFakeStore()
	fake.setIssueMilestoneFn = func(_ context.Context, repositoryID, issueID, userID string, milestoneID *string) (*milestoneDTO, error) {
		got = milestoneID
		if milestoneID == nil {
			return nil, nil
		}
		return &milestoneDTO{ID: *milestoneID, Title: "v1"}, nil
	}
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	rec := requestWith(t, mux, http.MethodPatch, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/milestone",
		`{"milestone_id":"`+testUUID+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got == nil || *got != testUUID {
		t.Fatalf("milestone id = %v", got)
	}
	var response issueMilestoneResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Milestone == nil || response.Milestone.ID != testUUID {
		t.Fatalf("unexpected response %+v", response)
	}

	rec = requestWith(t, mux, http.MethodPatch, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/milestone",
		`{"milestone_id":null}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if got != nil {
		t.Fatalf("clear passed %v, want nil", *got)
	}
	var cleared issueMilestoneResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil {
		t.Fatalf("decode cleared response: %v", err)
	}
	if cleared.Milestone != nil {
		t.Fatalf("cleared milestone = %+v", cleared.Milestone)
	}
}

func TestSetIssueMilestoneValidation(t *testing.T) {
	fake := newLabelFakeStore()
	mux := http.NewServeMux()
	register(mux, fake, staticUser("user-1"))

	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing field", `{}`, http.StatusBadRequest},
		{"invalid id", `{"milestone_id":"nope"}`, http.StatusUnprocessableEntity},
		{"wrong type", `{"milestone_id":5}`, http.StatusUnprocessableEntity},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := requestWith(t, mux, http.MethodPatch, "/api/v1/repos/"+testUUID+"/issues/"+testUUID+"/milestone", tc.body)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestLabelRoutesForwardStoreErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"not found", fmt.Errorf("%w: label", errNotFound), http.StatusNotFound},
		{"forbidden", fmt.Errorf("%w: label", errForbidden), http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := newLabelFakeStore()
			fake.listLabelsFn = func(context.Context, string, string) ([]labelDTO, error) {
				return nil, tc.err
			}
			mux := http.NewServeMux()
			register(mux, fake, staticUser("user-1"))
			rec := requestWith(t, mux, http.MethodGet, "/api/v1/repos/"+testUUID+"/labels", "")
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}
