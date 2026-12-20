package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"testing"
)

func TestOfficialIssueTemplateReadsExactDefaultBranchRevision(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore tools are not configured")
	}
	d := startMirrorInstance(t, binary, server)
	repo := d.create(t, "issue-template")
	const path = "ISSUE_TEMPLATE.md"
	const original = "## What happened?\n\n- Steps to reproduce\n"
	want := d.seed(t, repo, path, []byte(original))
	base := "/api/v1/repos/" + repo.ID
	status, raw := d.owner.request(t, http.MethodGet, base+"/branch-catalog", nil)
	var catalog struct {
		DefaultID string `json:"default_id"`
		Branches  []struct{ ID, Revision string }
	}
	if status != http.StatusOK || json.Unmarshal(raw, &catalog) != nil || catalog.DefaultID == "" {
		t.Fatalf("native default branch unavailable: %d %s", status, raw)
	}
	var pin string
	for _, branch := range catalog.Branches {
		if branch.ID == catalog.DefaultID {
			pin = branch.Revision
		}
	}
	if pin != want {
		t.Fatalf("unexpected initial template pin: %q, want %q", pin, want)
	}
	if next := d.seed(t, repo, path, []byte("# Newer template")); next == pin {
		t.Fatal("second template update did not advance native history")
	}
	query := url.Values{"path": {path}, "revision": {pin}}
	href := base + "/file?" + query.Encode()
	status, raw = d.owner.request(t, http.MethodGet, href, nil)
	var file struct {
		Path, Revision, Content string
		Size                    int
		Binary                  bool `json:"is_binary"`
		Truncated               bool
	}
	if status != http.StatusOK || json.Unmarshal(raw, &file) != nil || file.Path != path || file.Revision != pin ||
		file.Content != original || file.Size != len(original) || file.Binary || file.Truncated {
		t.Fatalf("pinned template changed after the branch advanced: %d %s", status, raw)
	}

	visitor := newSessionClient(t, d.webURL)
	if status, _ := visitor.request(t, http.MethodGet, href, nil); status != http.StatusNotFound {
		t.Fatalf("anonymous request reached the private template: %d", status)
	}
	status, raw = d.owner.request(t, http.MethodPost, base+"/issues", map[string]string{
		"title": "Template smoke test", "body": file.Content,
	})
	var issue struct{ Body string }
	if status != http.StatusCreated || json.Unmarshal(raw, &issue) != nil || issue.Body != original {
		t.Fatalf("could not file the issue with the pinned, editable template: %d %s", status, raw)
	}
}
