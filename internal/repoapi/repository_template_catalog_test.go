package repoapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/google/uuid"
)

func TestRepositoryTemplateCatalogLiveEligibilityAndPaging(t *testing.T) {
	f := newCISharedAdminFixture(t)
	f.s.registerRepositoryTemplates(f.mux)
	db, err := f.orm.DB()
	if err != nil {
		t.Fatal(err)
	}
	const base = "/api/v1/repository-templates"
	reader, owner := f.seed.OutsiderID, f.seed.OwnerID
	f.request(t, http.MethodGet, base, "", nil, 401)
	list := func(path string) repositoryTemplatePage {
		t.Helper()
		body := f.request(t, http.MethodGet, path, reader, nil, 200)
		var p repositoryTemplatePage
		if json.Unmarshal([]byte(body), &p) != nil || p.Items == nil {
			t.Fatalf("invalid catalog: %s", body)
		}
		return p
	}
	if p := list(base); len(p.Items) != 0 || p.Next != nil {
		t.Fatalf("new catalog is not empty: %+v", p)
	}
	ownerName, err := f.s.usernameByID(t.Context(), owner)
	if err != nil {
		t.Fatal(err)
	}
	add := func(slug, visibility string, shared bool) string {
		t.Helper()
		id, _ := insertRepositoryWithSlug(t, db, f.seed, slug, visibility)
		f.exec(t, "UPDATE repositories SET lore_repository_id=? WHERE id=?", strings.ReplaceAll(uuid.NewString(), "-", ""), id)
		if shared {
			if _, err := f.s.setRepositoryTemplateSharing(t.Context(), id, owner, "", true); err != nil {
				t.Fatalf("share %s: %v", slug, err)
			}
		}
		return id
	}
	private := add("starter-private", "private", false)
	f.exec(t, "UPDATE repositories SET template_sharing_generation=? WHERE id=?", uuid.NewString(), private)
	add("starter-unshared", "public", false)
	archived := add("starter-archived", "public", true)
	f.exec(t, "UPDATE repositories SET archived=TRUE WHERE id=?", archived)
	staging := add("starter-staging", "public", true)
	f.exec(t, "UPDATE repositories SET provisioning_state='creating' WHERE id=?", staging)
	nonNative := add("starter-unavailable", "public", true)
	f.exec(t, "UPDATE repositories SET lore_repository_id=NULL WHERE id=?", nonNative)
	var first string
	for i := range repositoryTemplatePageSize + 1 {
		id := add(fmt.Sprintf("starter_%02d", i), "public", true)
		if i == 0 {
			first = id
		}
	}
	path := base + "?q=" + url.QueryEscape(strings.ToUpper(ownerName)+"/starter_")
	p1 := list(path)
	if len(p1.Items) != repositoryTemplatePageSize || p1.Next == nil || p1.Items[0] != (repositoryTemplateChoice{ID: first, Owner: ownerName, Slug: "starter_00"}) {
		t.Fatalf("incorrect first catalog page: %+v", p1)
	}
	p2 := list(path + "&after=" + url.QueryEscape(*p1.Next))
	if len(p2.Items) != 1 || p2.Next != nil || p2.Items[0].Slug != "starter_10" {
		t.Fatalf("incorrect final catalog page: %+v", p2)
	}
	// Literal percent isn't a wildcard, and eligibility applies before paging.
	if p := list(base + "?q=" + url.QueryEscape("starter%")); len(p.Items) != 0 || p.Next != nil {
		t.Fatalf("catalog search treated punctuation as SQL syntax: %+v", p)
	}
	if p := list(base + "?q=starter_00"); len(p.Items) != 1 {
		t.Fatalf("expected one matching template: %+v", p)
	}

	var row repositoryRow
	if err := f.orm.Where("id=?", first).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.setRepositoryTemplateSharing(t.Context(), first, owner, row.TemplateSharingGeneration, false); err != nil {
		t.Fatal(err)
	}
	if p := list(base + "?q=starter_00"); len(p.Items) != 0 {
		t.Fatalf("consent change did not remove discovery: %+v", p)
	}
	f.request(t, http.MethodGet, "/api/v1/repos/"+first+"/template", reader, nil, 404)
	if calls := f.s.lore.(*fakeCLI).calls; len(calls) != 0 {
		t.Fatalf("metadata discovery and rejected selection invoked Lore: %v", calls)
	}
	f.request(t, http.MethodGet, base+"?after=not-a-cursor", reader, nil, 400)
	f.request(t, http.MethodGet, base+"?q="+strings.Repeat("x", maxRepositorySearchQuery+1), reader, nil, 400)
	f.exec(t, "UPDATE users SET suspended=TRUE WHERE id=?", reader)
	f.request(t, http.MethodGet, base, reader, nil, 403)
}

func TestRepositoryTemplateCatalogRespectsLiveInstanceCreationPolicy(t *testing.T) {
	f := newCISharedAdminFixture(t)
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	f.s.configuration = m
	f.s.registerRepositoryTemplates(f.mux)
	const base = "/api/v1/repository-templates"
	owner := f.seed.OwnerID
	f.request(t, http.MethodGet, base, owner, nil, 200)
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.AllowUserRepositoryCreationKey: json.RawMessage("false"),
	}); err != nil {
		t.Fatal(err)
	}
	f.request(t, http.MethodGet, base, owner, nil, 403)
	f.exec(t, "UPDATE users SET is_admin=TRUE WHERE id=?", owner)
	f.request(t, http.MethodGet, base, owner, nil, 200)
}
