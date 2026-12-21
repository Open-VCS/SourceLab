package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/testfixture/gitlfspeer"
)

// Create an actual remote target at the historical pin, before the source
// branch advances. Do not fabricate either branch or its revisions in SQL.
func drillReviewBranches(t *testing.T, client *sessionClient, repoPath, pin string) (string, string) {
	t.Helper()
	var branches []struct{ ID, Name, Latest string }
	drillJSON(t, client, http.MethodGet, repoPath+"/pull-branches", nil, &branches, http.StatusOK)
	for _, branch := range branches {
		if branch.Name != "main" || branch.Latest != pin {
			continue
		}
		var target struct{ ID, Name, Revision string }
		drillJSON(t, client, http.MethodPost, repoPath+"/branches", map[string]string{"name": "recovery-base", "from": branch.ID, "revision": pin}, &target, http.StatusCreated)
		if target.ID == "" || target.Name != "recovery-base" || target.Revision != pin {
			t.Fatal("review target did not retain its native branch or revision")
		}
		return branch.ID, target.ID
	}
	t.Fatal("source branch not found at the historical revision")
	return "", ""
}

type sqliteRestoreCanaries struct {
	issueID, pullID, commentID, issueBody, commentBody, pullBody string
	packageID, download, pin, head                               string
	payload                                                      []byte
}

func seedRecoveryCanaries(t *testing.T, owner *sessionClient, repo mirrorRepo, source, target, pin, head string) sqliteRestoreCanaries {
	t.Helper()
	c := sqliteRestoreCanaries{pin: pin, head: head, issueBody: "Restore the original **discussion** and its review.", payload: []byte("versioned package\x00\xff\x01")}
	repoPath := "/api/v1/repos/" + repo.ID
	var issue, pull, comment struct{ ID string }
	drillJSON(t, owner, http.MethodPost, repoPath+"/issues", map[string]string{"title": "Recovery follow-up", "body": c.issueBody}, &issue, http.StatusCreated)
	if issue.ID == "" {
		t.Fatal("missing original issue ID")
	}
	c.issueID = issue.ID
	// A successful old-server publication can precede its remote branch
	// catalog. Wait only for this precise pair, not a transient HTTP failure.
	deadline := time.Now().Add(15 * time.Second)
	for {
		var observed []struct{ ID, Latest string }
		drillJSON(t, owner, http.MethodGet, repoPath+"/pull-branches", nil, &observed, http.StatusOK)
		seenHead, seenBase := false, false
		for _, branch := range observed {
			seenHead = seenHead || branch.ID == source && branch.Latest == head
			seenBase = seenBase || branch.ID == target && branch.Latest == pin
		}
		if seenHead && seenBase {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("source/target not observed at exact historical tips: %+v", observed)
		}
		time.Sleep(150 * time.Millisecond)
	}
	c.pullBody = "Addresses [the original issue](/drillowner/saved-repository/issues/" + issue.ID + ")."
	drillJSON(t, owner, http.MethodPost, repoPath+"/pulls", map[string]string{"title": "Recovery review", "description": c.pullBody, "source": source, "target": target}, &pull, http.StatusCreated)
	if pull.ID == "" {
		t.Fatal("missing original pull request ID")
	}
	c.pullID = pull.ID
	c.commentBody = "Tracked in [the open review](/dashboard/pulls/" + pull.ID + ")."
	drillJSON(t, owner, http.MethodPost, "/api/v1/issues/"+issue.ID+"/comments", map[string]string{"body": c.commentBody}, &comment, http.StatusCreated)
	if comment.ID == "" {
		t.Fatal("missing original comment ID")
	}
	c.commentID = comment.ID
	c.packageID, c.download = drillUploadPackage(t, owner, repoPath, c.payload)
	return c
}

func drillUploadPackage(t *testing.T, owner *sessionClient, repoPath string, payload []byte) (string, string) {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("name", "recovery-fixture"); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteField("version", "1.0.0"); err != nil {
		t.Fatal(err)
	}
	f, err := w.CreateFormFile("file", "fixture.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, owner.base+repoPath+"/packages", &body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Origin", owner.base)
	req.Header.Set("X-CSRF-Token", owner.csrf)
	resp, err := owner.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var pkg struct {
		ID, SHA256 string
		Size       int    `json:"size_bytes"`
		Download   string `json:"download_url"`
	}
	if resp.StatusCode != http.StatusCreated || json.NewDecoder(resp.Body).Decode(&pkg) != nil || pkg.ID == "" || pkg.SHA256 != fmt.Sprintf("%x", sha256.Sum256(payload)) || pkg.Size != len(payload) || pkg.Download != repoPath+"/package-download?id="+pkg.ID {
		t.Fatalf("package upload did not return the expected size, content digest and scoped download link (HTTP %d)", resp.StatusCode)
	}
	return pkg.ID, pkg.Download
}

func (c sqliteRestoreCanaries) verify(t *testing.T, owner, outsider *sessionClient, repo mirrorRepo, ownerID string) {
	t.Helper()
	repoPath := "/api/v1/repos/" + repo.ID
	var issue struct {
		ID, Title, Body, State string
		Repo                   string `json:"repository_id"`
		Author                 string `json:"author_id"`
	}
	issuePath := repoPath + "/issues/" + c.issueID
	drillJSON(t, owner, http.MethodGet, issuePath, nil, &issue, http.StatusOK)
	if issue.ID != c.issueID || issue.Title != "Recovery follow-up" || issue.Body != c.issueBody || issue.State != "open" || issue.Repo != repo.ID || issue.Author != ownerID {
		t.Fatal("restored issue lost body, author, state or repository")
	}
	var comment struct {
		ID, Body string
		Issue    string `json:"issue_id"`
	}
	commentPath := "/api/v1/comments/" + c.commentID
	drillJSON(t, owner, http.MethodGet, commentPath, nil, &comment, http.StatusOK)
	if comment.ID != c.commentID || comment.Issue != c.issueID || comment.Body != c.commentBody {
		t.Fatal("restored comment lost its issue or review link")
	}
	var pull struct {
		ID, Title, Description, State string
		Repo                          string `json:"repository_id"`
		Source                        string `json:"source_branch"`
		Target                        string `json:"target_branch"`
		Base                          string `json:"base_revision"`
		Head                          string `json:"head_revision"`
	}
	pullPath := "/api/v1/user/work/pulls/" + c.pullID
	drillJSON(t, owner, http.MethodGet, pullPath, nil, &pull, http.StatusOK)
	if pull.ID != c.pullID || pull.Title != "Recovery review" || pull.State != "open" || pull.Description != c.pullBody || pull.Repo != repo.ID || pull.Source != "main" || pull.Target != "recovery-base" || pull.Base != c.pin || pull.Head != c.head {
		t.Fatal("restored pull request lost its issue link, repository, native branch names or revision pair")
	}
	status, got := owner.request(t, http.MethodGet, c.download, nil)
	if status != http.StatusOK || !bytes.Equal(got, c.payload) {
		t.Fatalf("restored package %s: wanted exact original bytes, HTTP %d", c.packageID, status)
	}
	for _, path := range []string{issuePath, commentPath} {
		drillJSON(t, outsider, http.MethodGet, path, nil, nil, http.StatusForbidden)
	}
	for _, path := range []string{pullPath, c.download} {
		drillJSON(t, outsider, http.MethodGet, path, nil, nil, http.StatusNotFound)
	}
}

func configureSQLiteDrillPeer(t *testing.T, site restoreDrillSite, repoID string, p gitlfspeer.Peer) {
	t.Helper()
	scratch := t.TempDir()
	if err := os.Chmod(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(t.TempDir(), "peers.toml")
	mirrorWrite(t, manifest, []byte(fmt.Sprintf(`workspace_root = %q
[[peers]]
id = "restore-peer"
label = "Disposable recovery peer"
kind = "git"
repository_id = %q
url = %q
allowed_origin = %q
branch = "main"
username = %q
secret_file = %q
ca_file = %q
`, scratch, repoID, p.Remote.URL, p.Remote.AllowedOrigin, p.Remote.Username, p.SecretFile, p.Remote.CAFile)))
	if _, err := mirrorconfig.Load(manifest); err != nil {
		t.Fatal(err)
	}
	// This is the fresh minimal config, before the binary reconciles it.
	f, err := os.OpenFile(site.config, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(f, "\n[mirroring]\npeer_manifest = %q\n", manifest)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatal("cannot configure isolated recovery peer")
	}
}

func verifySQLiteMirror(t *testing.T, client *sessionClient, path, id string, p gitlfspeer.Peer, data []byte) {
	t.Helper()
	oid := fmt.Sprintf("%x", sha256.Sum256(data))
	pointer := fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, len(data))
	deadline := time.Now().Add(25 * time.Second)
	var latest string
	for time.Now().Before(deadline) {
		var list struct {
			Mirrors []struct {
				ID, Status string
				Running    bool
			}
		}
		drillJSON(t, client, http.MethodGet, path, nil, &list, http.StatusOK)
		if len(list.Mirrors) != 1 || list.Mirrors[0].ID != id {
			t.Fatal("restored repository does not contain the original mirror mapping")
		}
		m := list.Mirrors[0]
		latest = m.Status
		if !m.Running && m.Status == "synced" {
			got, err := exec.CommandContext(t.Context(), p.Git, "--git-dir", p.Bare, "show", "refs/heads/main:payload.dat").Output()
			obj, ok := p.Objects.Load(oid)
			if err == nil && string(got) == pointer && ok && bytes.Equal(obj.([]byte), data) {
				return
			}
		}
		time.Sleep(125 * time.Millisecond)
	}
	t.Fatalf("restored mirror did not publish the expected LFS pointer and payload; last state %q", latest)
}
