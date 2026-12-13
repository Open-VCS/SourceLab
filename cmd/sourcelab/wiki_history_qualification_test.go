package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfficialWikiHistoryScope(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore tools are not configured")
	}
	d := startMirrorInstance(t, binary, server)
	parent := d.create(t, "wiki-history-proof")
	route := "/api/v1/repos/" + parent.ID + "/wiki"
	code, data := d.owner.request(t, http.MethodPost, route, map[string]string{"markdown": "# Home"})
	var wiki struct {
		LoreURL  string `json:"lore_url"`
		Revision string
	}
	if code != http.StatusCreated || json.Unmarshal(data, &wiki) != nil {
		t.Fatalf("create wiki: %d %s", code, data)
	}
	home := filepath.Join(t.TempDir(), "native-home")
	mirrorLogin(t, binary, t.TempDir(), home, d.ca, d.webURL, wiki.LoreURL, d.owner.createManagedToken(t, "wiki-history"))
	clone := filepath.Join(t.TempDir(), "wiki")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", wiki.LoreURL, clone)
	const guide = "Guides/Build.md"
	if err := os.Mkdir(filepath.Join(clone, "Guides"), 0o700); err != nil {
		t.Fatal(err)
	}
	mirrorWrite(t, filepath.Join(clone, guide), []byte("# First"))
	mirrorCLI(t, binary, clone, home, d.ca, "stage", guide)
	mirrorCLI(t, binary, clone, home, d.ca, "commit", "Create guide")
	mirrorCLI(t, binary, clone, home, d.ca, "push")
	created := mirrorField(t, mirrorCLI(t, binary, clone, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	mirrorWrite(t, filepath.Join(clone, "Home.md"), []byte("# Unrelated"))
	mirrorCLI(t, binary, clone, home, d.ca, "stage", "Home.md")
	mirrorCLI(t, binary, clone, home, d.ca, "commit", "Unrelated home edit")
	mirrorCLI(t, binary, clone, home, d.ca, "push")
	unrelated := mirrorField(t, mirrorCLI(t, binary, clone, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	mirrorWrite(t, filepath.Join(clone, guide), []byte("# Updated"))
	mirrorCLI(t, binary, clone, home, d.ca, "stage", guide)
	mirrorCLI(t, binary, clone, home, d.ca, "commit", "Update guide")
	mirrorCLI(t, binary, clone, home, d.ca, "push")
	edited := mirrorField(t, mirrorCLI(t, binary, clone, home, d.ca, "--remote", "branch", "info", "main"), "branchInfo", "latestRemote")
	readHistory := func(page string, expected [][2]string, pin string) {
		t.Helper()
		href := route + "?history=1&page=" + url.QueryEscape(page)
		status, raw := d.owner.request(t, http.MethodGet, href, nil)
		var payload struct {
			Revision string
			History  struct {
				Entries  []struct{ Revision, Summary string }
				Examined int
				Complete bool
			}
		}
		if status != http.StatusOK || json.Unmarshal(raw, &payload) != nil ||
			payload.Revision != pin || len(payload.History.Entries) != len(expected) ||
			!payload.History.Complete || payload.History.Examined != 4 {
			t.Fatalf("wrong history for %s: %d %s", page, status, raw)
		}
		for i, row := range expected {
			if payload.History.Entries[i].Revision != row[0] || (row[1] != "" && payload.History.Entries[i].Summary != row[1]) {
				t.Fatalf("wrong history row for %s: %+v", page, payload.History.Entries[i])
			}
		}
		visitor := newSessionClient(t, d.webURL)
		if status, _ := visitor.request(t, http.MethodGet, href, nil); status != http.StatusNotFound {
			t.Fatalf("private wiki history leaked for %s: %d", page, status)
		}
	}
	readHistory(guide, [][2]string{{edited, "Update guide"}, {created, "Create guide"}}, edited)
	readHistory("Home.md", [][2]string{{unrelated, "Unrelated home edit"}, {wiki.Revision, ""}}, edited)
	plain, raw := d.owner.request(t, http.MethodGet, route, nil)
	if plain != http.StatusOK || strings.Contains(string(raw), `"history":`) {
		t.Fatalf("ordinary read unnecessarily included history: %d %s", plain, raw)
	}
}
