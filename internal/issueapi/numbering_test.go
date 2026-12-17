package issueapi

import (
	"errors"
	"testing"
)

func TestIssueNumberSurvivesLifecycleAndIsNotReused(t *testing.T) {
	s, seed := newIssueTestStore(t)
	ctx := t.Context()
	const owner = "repo-owner-1"
	first, err := s.createIssue(ctx, seed.repository, owner, "Real issue", "Original body", issueCreateOptions{})
	if err != nil || first.Number == nil || *first.Number != 1 {
		t.Fatalf("first issue number: %+v %v", first, err)
	}
	for _, action := range []func() (issueDTO, error){
		func() (issueDTO, error) { return s.closeIssue(ctx, first.ID, owner) },
		func() (issueDTO, error) { return s.reopenIssue(ctx, first.ID, owner) },
		func() (issueDTO, error) { return s.getIssue(ctx, first.ID, owner) },
	} {
		got, err := action()
		if err != nil || got.ID != first.ID || got.Number == nil || *got.Number != 1 {
			t.Fatalf("lifecycle changed identity or number: %+v, %v", got, err)
		}
	}
	if _, err := s.db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", seed.repository); err != nil {
		t.Fatal(err)
	}
	if _, err := s.createIssue(ctx, seed.repository, owner, "Blocked", "", issueCreateOptions{}); !errors.Is(err, errForbidden) {
		t.Fatalf("archived fixture accepted issue creation: %v", err)
	}
	if got, err := s.getIssue(ctx, first.ID, owner); err != nil || got.Number == nil || *got.Number != 1 {
		t.Fatalf("archival changed the issue number: %+v, %v", got, err)
	}
	if _, err := s.db.Exec("UPDATE repositories SET archived=FALSE WHERE id=?", seed.repository); err != nil {
		t.Fatal(err)
	}
	if err := s.deleteIssue(ctx, first.ID, owner); err != nil {
		t.Fatal(err)
	}
	second, err := s.createIssue(ctx, seed.repository, owner, "After deletion", "", issueCreateOptions{})
	if err != nil || second.ID == first.ID || second.Number == nil || *second.Number != 2 {
		t.Fatalf("issue number after deletion: %+v %v", second, err)
	}
}
