package repoapi

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/google/uuid"
)

func TestRepositoryTemplateReceiptFencesExactSourceAndPublication(t *testing.T) {
	f := newCISharedAdminFixture(t)
	ctx, s := t.Context(), f.s
	actor := f.seed.OwnerID
	scope := teamcreation.Scope{ProjectID: f.seed.ProjectID, TeamID: f.seed.TeamNamespaceID}
	f.exec(t, "UPDATE repositories SET visibility='public' WHERE id=?", f.repoID)
	generation, err := s.setRepositoryTemplateSharing(ctx, f.repoID, actor, "", true)
	if err != nil {
		t.Fatal(err)
	}
	pin := repositoryTemplatePin{RepositoryID: f.repoID, NativeID: f.nativeID, Generation: generation,
		Branch: strings.Repeat("b", 32), Revision: strings.Repeat("c", 64)}
	files := []repositoryInitialFile{{"Docs/Starter.md", []byte("starter")}}
	newDestination := func(slug string) repository {
		return repository{ID: uuid.NewString(), ProjectID: scope.ProjectID, StorageID: uuid.NewString(), OwnerID: actor,
			Slug: slug, LoreRemoteName: "owner/" + slug, Visibility: "private", CreatedAt: nowTimestamp()}
	}
	dst := newDestination("from-template")
	first, err := s.acquireRepositoryCreation(ctx, dst, false, files, scope, nil, &pin)
	if err != nil || first.TemplateBinding == nil || first.InitialFiles == nil {
		t.Fatalf("reserve template: %v, %+v", err, first)
	}
	s.releaseRepositoryCreation(ctx, first, true)
	changed := pin
	changed.Revision = strings.Repeat("d", 64)
	for _, tc := range []struct {
		name  string
		pin   *repositoryTemplatePin
		files []repositoryInitialFile
	}{
		{"different revision", &changed, files},
		{"unbound legacy", nil, files},
		{"different bytes", &pin, []repositoryInitialFile{{"Docs/Starter.md", []byte("different")}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.acquireRepositoryCreation(t.Context(), dst, false, tc.files, scope, nil, tc.pin)
			if err == nil || normalizeError(err).status != http.StatusConflict {
				t.Fatalf("template reservation accepted a changed retry: %v", err)
			}
		})
	}
	retry, err := s.acquireRepositoryCreation(ctx, dst, false, files, scope, nil, &pin)
	if err != nil || retry.RepositoryID != first.RepositoryID || retry.LoreID != first.LoreID || retry.LeaseID == first.LeaseID {
		t.Fatalf("identical retry lost its reservation: %v, %+v", err, retry)
	}
	dst.ID, dst.StorageID, dst.LoreRepositoryID, dst.ProvisioningState = retry.RepositoryID, retry.StorageID, &retry.LoreID, "active"
	if err := s.publishRepositoryCreation(ctx, retry, dst, false, scope); err == nil {
		t.Fatal("template published without a recorded native initialization")
	}
	f.exec(t, "UPDATE repository_creations SET initial_revision=? WHERE repository_id=?", strings.Repeat("f", 64), retry.RepositoryID)
	if err := s.updateRepositorySettings(ctx, f.repoID, map[string]any{"visibility": "private"}); err != nil {
		t.Fatal(err)
	}
	if err := s.publishRepositoryCreation(ctx, retry, dst, false, scope); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("revoked source was published: %v", err)
	}
	if repo, err := s.getRepositoryByProjectSlug(ctx, scope.ProjectID, dst.Slug); err != nil || repo != nil {
		t.Fatalf("revoked template became visible: %v %v", repo, err)
	}
	var saved repositoryCreation
	if err := f.orm.Where("repository_id=?", retry.RepositoryID).Take(&saved).Error; err != nil ||
		saved.TemplateBinding == nil || *saved.TemplateBinding != *retry.TemplateBinding || saved.InitialRevision == nil {
		t.Fatalf("receipt mutated after refusing publication: %+v %v", saved, err)
	}

	if err := s.updateRepositorySettings(ctx, f.repoID, map[string]any{"visibility": "public"}); err != nil {
		t.Fatal(err)
	}
	current, err := s.setRepositoryTemplateSharing(ctx, f.repoID, actor, "", true)
	if err != nil || current == generation {
		t.Fatalf("source consent was not renewed: %q %v", current, err)
	}
	if err := s.publishRepositoryCreation(ctx, retry, dst, false, scope); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("renewed sharing revived a revoked receipt: %v", err)
	}
	pin.Generation = current
	if _, err := s.acquireRepositoryCreation(ctx, dst, false, files, scope, nil, &pin); err == nil || normalizeError(err).status != http.StatusConflict {
		t.Fatalf("new consent stole a live reservation: %v", err)
	}
	s.releaseRepositoryCreation(ctx, retry, true)
	renewedRetry, err := s.acquireRepositoryCreation(ctx, dst, false, files, scope, nil, &pin)
	if err != nil || renewedRetry.RepositoryID != retry.RepositoryID || renewedRetry.LoreID != retry.LoreID ||
		renewedRetry.LeaseID == retry.LeaseID || renewedRetry.TemplateBinding == nil || *renewedRetry.TemplateBinding == *retry.TemplateBinding {
		t.Fatalf("renewed exact selection did not fence the old reservation: %+v / %v", renewedRetry, err)
	}
	if err := s.publishRepositoryCreation(ctx, retry, dst, false, scope); !errors.Is(err, errTemplateSharingChanged) {
		t.Fatalf("old lease became valid after new consent: %v", err)
	}
	if err := s.publishRepositoryCreation(ctx, renewedRetry, dst, false, scope); err != nil {
		t.Fatalf("new exact consent could not publish verified existing bytes: %v", err)
	}
	fresh := newDestination("from-current-template")
	receipt, err := s.acquireRepositoryCreation(ctx, fresh, false, files, scope, nil, &pin)
	if err != nil {
		t.Fatal(err)
	}
	f.exec(t, "UPDATE repository_creations SET initial_revision=? WHERE repository_id=?", strings.Repeat("f", 64), receipt.RepositoryID)
	fresh.LoreRepositoryID, fresh.ProvisioningState = &receipt.LoreID, "active"
	if err := s.publishRepositoryCreation(ctx, receipt, fresh, false, scope); err != nil {
		t.Fatalf("current verified template could not publish: %v", err)
	}
	if repo, err := s.getRepositoryByProjectSlug(ctx, scope.ProjectID, fresh.Slug); err != nil || repo == nil || repo.Visibility != "private" {
		t.Fatalf("template publication changed destination policy: %v %v", repo, err)
	}
}
