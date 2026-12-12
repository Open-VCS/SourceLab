package repoapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestRepositoryAboutUsesExistingSettingsPermissionsAndStorage(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	id, _ := insertRepositoryWithSlug(t, db, seed, "about", "public")
	root := t.TempDir()
	mux := newTestMux(t, db, &fakeCLI{}, root)
	path := "/api/v1/repos/" + id

	before := request(t, mux, http.MethodGet, path, "", nil)
	if before.Code != http.StatusOK {
		t.Fatalf("legacy read = %d %s", before.Code, before.Body)
	}
	old := decode[repositoryResponse](t, before)
	if old.Website != "" || old.Topics == nil || len(old.Topics) != 0 {
		t.Fatalf("legacy default: %+v", old)
	}

	update := map[string]any{"website": " https://versionlab.example/forge ", "topics": []string{"Lore", "version-control", " lore "}}
	if rec := request(t, mux, http.MethodPatch, path, seed.OutsiderID, update); rec.Code != http.StatusForbidden {
		t.Fatalf("outsider can write About = %d %s", rec.Code, rec.Body)
	}
	rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, update)
	if rec.Code != http.StatusOK {
		t.Fatalf("owner update = %d %s", rec.Code, rec.Body)
	}
	expectedTopics := []string{"lore", "version-control"}
	// Read independently through anonymous repository discovery and General
	// settings: the same persisted metadata drives both responses.
	mux = newTestMux(t, db, &fakeCLI{}, root)
	public := decode[repositoryResponse](t, request(t, mux, http.MethodGet, "/api/v1/repos/by-path/owner/about", "", nil))
	settings := decode[repositorySettingsResponse](t, request(t, mux, http.MethodGet, path+"/settings?include_storage=false", seed.OwnerID, nil))
	if public.Website != "https://versionlab.example/forge" || !slices.Equal(public.Topics, expectedTopics) ||
		settings.Repository.Website != public.Website || !slices.Equal(settings.Repository.Topics, expectedTopics) {
		t.Fatalf("public = %+v; settings = %+v", public, settings.Repository)
	}

	for _, invalid := range []map[string]any{
		{"website": "//example.com"}, {"website": "javascript:alert(1)"},
		{"website": "https://user:secret@example.com"}, {"website": "https://example.com/\\"},
		{"topics": []string{"bad topic"}}, {"topics": []string{strings.Repeat("a", 31)}},
		{"topics": make([]string, 21)},
	} {
		rec := request(t, mux, http.MethodPatch, path, seed.OwnerID, invalid)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("invalid update %+v = %d %s", invalid, rec.Code, rec.Body)
		}
	}
	valid := decode[repositoryResponse](t, request(t, mux, http.MethodGet, path, "", nil))
	if valid.Website != public.Website || !slices.Equal(valid.Topics, expectedTopics) {
		t.Fatalf("invalid update changed data: %+v", valid)
	}

	changed := request(t, mux, http.MethodPatch, path, seed.OwnerID, map[string]any{"visibility": "private"})
	if changed.Code != http.StatusOK {
		t.Fatalf("failed to make private: %d %s", changed.Code, changed.Body)
	}
	if hidden := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); hidden.Code != http.StatusNotFound {
		t.Fatalf("private repository About leaked: %d %s", hidden.Code, hidden.Body)
	}
	cleared := request(t, mux, http.MethodPatch, path, seed.OwnerID, map[string]any{"website": "", "topics": []string{}})
	if cleared.Code != http.StatusOK {
		t.Fatalf("clear = %d %s", cleared.Code, cleared.Body)
	}
	got := decode[repositoryResponse](t, cleared)
	if got.Website != "" || got.Topics == nil || len(got.Topics) != 0 {
		t.Fatalf("topics were not cleared: %+v", got)
	}
}
