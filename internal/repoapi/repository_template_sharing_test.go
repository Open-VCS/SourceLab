package repoapi

import (
	"errors"
	"testing"
)

func TestRepositoryTemplateSharingRequiresCurrentExplicitConsent(t *testing.T) {
	f := newCISharedAdminFixture(t)
	ctx := t.Context()
	s := f.s
	owner, reader := f.seed.OwnerID, f.seed.OutsiderID
	if _, err := s.setRepositoryTemplateSharing(ctx, f.repoID, owner, "", true); err == nil {
		t.Fatal("private repository accepted as a public template")
	}
	f.exec(t, "UPDATE repositories SET visibility='public' WHERE id=?", f.repoID)
	if _, err := s.requireSharedRepositoryTemplate(ctx, f.orm, f.repoID, f.nativeID, "", reader, false); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("default visibility enabled template sharing: %v", err)
	}
	if _, err := s.setRepositoryTemplateSharing(ctx, f.repoID, reader, "", true); err == nil {
		t.Fatal("public reader can share a template")
	}
	generation, err := s.setRepositoryTemplateSharing(ctx, f.repoID, owner, "", true)
	if err != nil || generation == "" {
		t.Fatalf("enable sharing: %q %v", generation, err)
	}
	if _, err := s.requireSharedRepositoryTemplate(ctx, f.orm, f.repoID, f.nativeID, generation, reader, false); err != nil {
		t.Fatalf("current public template was not visible: %v", err)
	}
	if _, err := s.setRepositoryTemplateSharing(ctx, f.repoID, owner, "", false); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("stale settings disabled sharing: %v", err)
	}
	if _, err := s.setRepositoryTemplateSharing(ctx, f.repoID, owner, generation, false); err != nil {
		t.Fatalf("disable sharing: %v", err)
	}
	renewed, err := s.setRepositoryTemplateSharing(ctx, f.repoID, owner, "", true)
	if err != nil || renewed == "" || renewed == generation {
		t.Fatalf("reused old consent %q: %v", renewed, err)
	}
	if _, err := s.requireSharedRepositoryTemplate(ctx, f.orm, f.repoID, f.nativeID, generation, reader, false); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("old source consent was usable: %v", err)
	}
	f.exec(t, "UPDATE users SET suspended=TRUE WHERE id=?", reader)
	if _, err := s.requireSharedRepositoryTemplate(ctx, f.orm, f.repoID, f.nativeID, renewed, reader, false); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("suspended account can still select a template: %v", err)
	}
	f.exec(t, "UPDATE users SET suspended=FALSE WHERE id=?", reader)
	setMetadata := func(values map[string]any) {
		t.Helper()
		if err := s.updateRepositorySettings(ctx, f.repoID, values); err != nil {
			t.Fatal(err)
		}
	}
	for _, changes := range [][]map[string]any{
		{{"visibility": "private"}, {"visibility": "public"}},
		{{"archived": true}, {"archived": false}},
		{{"owner_id": reader}, {"owner_id": owner}},
	} {
		for _, change := range changes {
			setMetadata(change)
		}
		if _, err := s.requireSharedRepositoryTemplate(ctx, f.orm, f.repoID, f.nativeID, renewed, owner, false); !errors.Is(err, errTemplateSharingChanged) {
			t.Fatalf("eligibility restored stale consent: changes=%v err=%v", changes, err)
		}
		renewed, err = s.setRepositoryTemplateSharing(ctx, f.repoID, owner, "", true)
		if err != nil || renewed == "" {
			t.Fatalf("fresh sharing should require explicit reactivation: %q %v", renewed, err)
		}
	}
}
