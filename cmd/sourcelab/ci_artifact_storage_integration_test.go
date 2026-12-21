package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
)

func TestOfficialLoreS3CIArtifactSurvivesProcessRestart(t *testing.T) {
	cfg := testfixture.S3(t, "sourcelab-ci-artifacts")
	lore, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if lore == "" || daemon == "" || os.Getenv("SOURCELAB_TEST_S3_CA_BUNDLE") == "" {
		t.Fatal("process restart proof requires stock Lore binaries and the disposable TLS fixture CA")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuth(t, lore, daemon, true)
	config := filepath.Join(d.root, "sourcelab.toml")
	selected := d.create(t, "artifact-restart")
	plan := []byte("version: 2\nstages: [build]\njobs:\n  - {name: Build, stage: build, steps: [[echo, verified-pinned-build]]}\n")
	pin := d.seed(t, selected, ".sourcelab-ci.yml", plan)
	remote := d.loreURL + "/" + selected.Native
	roots, err := os.ReadFile(d.ca)
	if err != nil {
		t.Fatal(err)
	}
	authRoot, err := os.ReadFile(d.authCA)
	if err != nil {
		t.Fatal(err)
	}
	certs := filepath.Join(t.TempDir(), "roots.pem")
	mirrorWrite(t, certs, append(roots, authRoot...))
	owner := filepath.Join(t.TempDir(), "owner")
	mirrorLogin(t, lore, t.TempDir(), owner, certs, d.authURL, remote, d.owner.createManagedToken(t, "artifact-owner"))
	branch := mirrorField(t, mirrorCLI(t, lore, t.TempDir(), owner, certs, "repository", "info", remote), "repositoryData", "defaultBranch")
	base := "/api/v1/repos/" + selected.ID
	checkBody := func(path, want string) {
		t.Helper()
		code, raw := d.owner.request(t, http.MethodGet, path, nil)
		if code != 200 || string(raw) != want {
			t.Fatalf("artifact did not read back byte-for-byte: status %d, %d bytes", code, len(raw))
		}
	}
	inline := "prior inline artifact\x00\xff"
	inlinePath, oldJob := drillArtifactPublish(t, d.owner, base, branch, drillArtifactRegister(t, d.owner, base, "inline worker"), inline, pin)
	checkBody(inlinePath, inline)

	d.stop()
	current, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	accessFile, secretFile := filepath.Join(d.root, "artifact-access"), filepath.Join(d.root, "artifact-secret")
	mirrorWrite(t, accessFile, []byte(cfg.AccessKey))
	mirrorWrite(t, secretFile, []byte(cfg.SecretKey))
	if err := os.Chmod(accessFile, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(secretFile, 0600); err != nil {
		t.Fatal(err)
	}
	// Replace the already populated section, rather than adding a duplicate
	// TOML table or depending on undocumented test-only server options.
	start := strings.Index(string(current), "[ci_artifacts]")
	if start < 0 {
		t.Fatal("configured instance did not populate CI artifact settings")
	}
	sectionEnd := strings.Index(string(current[start+len("[ci_artifacts]"):]), "\n[")
	end := len(current)
	if sectionEnd >= 0 {
		end = start + len("[ci_artifacts]") + sectionEnd
	}
	replacement := fmt.Sprintf("[ci_artifacts]\ns3_bucket = %q\ns3_prefix = %q\ns3_region = %q\ns3_endpoint = %q\ns3_path_style = true\ns3_access_key_file = %q\ns3_secret_key_file = %q\n", cfg.Bucket, cfg.Prefix, cfg.Region, cfg.Endpoint, accessFile, secretFile)
	mirrorWrite(t, config, append(append(current[:start:start], []byte(replacement)...), current[end:]...))
	d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	checkBody(inlinePath, inline)

	pin = d.seed(t, selected, "real-artifact-backend.txt", []byte("second exact Lore revision"))
	contents := "opaque verified S3 artifact bytes\x00\xff"
	path, job := drillArtifactPublish(t, d.owner, base, branch, drillArtifactRegister(t, d.owner, base, "remote worker"), contents, pin)
	checkBody(path, contents)
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var objectID, digest, oldObject string
	var size int64
	var inlineSize int
	if err := db.QueryRow("SELECT object_id,digest,size_bytes,length(content) FROM ci_job_outputs WHERE job_id=? AND kind='artifact'", job).Scan(&objectID, &digest, &size, &inlineSize); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT object_id FROM ci_job_outputs WHERE job_id=? AND kind='artifact'", oldJob).Scan(&oldObject); err != nil {
		t.Fatal(err)
	}
	expected := sha256.Sum256([]byte(contents))
	if objectID == "" || oldObject != "" || digest != hex.EncodeToString(expected[:]) || size != int64(len(contents)) || inlineSize != 0 {
		t.Fatal("SQL did not preserve distinct inline and external receipts")
	}
	bucket, err := packageblob.NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := bucket.CheckObject(t.Context(), objectID, size, digest); err != nil {
		t.Fatal(err)
	}
	d.stop()
	d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	checkBody(inlinePath, inline)
	checkBody(path, contents)
	if code, _ := newSessionClient(t, d.webURL).request(t, http.MethodGet, path, nil); code != 401 {
		t.Fatalf("anonymous artifact after restart: HTTP %d", code)
	}
	if _, err := db.Exec("UPDATE ci_job_outputs SET expires_at=1 WHERE job_id=? AND kind='artifact'", job); err != nil {
		t.Fatal(err)
	}
	d.stop()
	d.stop = startMirrorProcess(t, d.root, d.webURL, config)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	for {
		if err := bucket.CheckObject(ctx, objectID, size, digest); errors.Is(err, os.ErrNotExist) {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("restarted instance did not physically retire the expired artifact")
		case <-time.After(150 * time.Millisecond):
		}
	}
	if code, _ := d.owner.request(t, http.MethodGet, path, nil); code != 404 {
		t.Fatalf("expired object after restart: HTTP %d", code)
	}
	checkBody(inlinePath, inline)
}

// Publish opaque fixture bytes through the same pinned lease and attachment
// protocol used by a dedicated test client. This is not runner execution.
func drillArtifactPublish(t *testing.T, owner *sessionClient, base, branch, token, data, rev string) (string, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	status, body := owner.request(t, http.MethodPost, base+"/ci-pipelines", map[string]any{"branch_id": branch, "revision": rev, "parallel": true})
	var run struct{ ID string }
	if status != 201 || json.Unmarshal(body, &run) != nil || run.ID == "" {
		t.Fatalf("queue native pinned pipeline: HTTP %d", status)
	}
	fields := map[string]string{"action": "claim", "executor": "docker", "os": "linux", "arch": "amd64", "pipeline_protocol": "dag-v1", "pipeline_output": "dag-attachments-v1"}
	got, err := machineRequest(owner.base+repoapi.CIPoolWorkerPath, token, fields)
	var item map[string]string
	if err != nil || got.status != 200 || json.Unmarshal(got.body, &item) != nil || item["pipeline_job"] != "Build" || item["revision"] != rev || item["output_capability"] != "dag-attachments-v1" {
		t.Fatalf("claim exact named artifact lease: HTTP %d %v", got.status, err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, owner.base+repoapi.CIPoolWorkerPath+"/"+item["id"]+"/output/artifact", bytes.NewBufferString(data))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-SourceLab-CI-Lease", item["lease"])
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 204 {
		t.Fatalf("upload pinned job artifact: HTTP %d", resp.StatusCode)
	}
	path := base + "/ci-pipelines/" + run.ID + "/jobs/Build/output/artifact"
	if code, _ := owner.request(t, http.MethodGet, path, nil); code != 404 {
		t.Fatalf("unfinished job exposed its artifact: HTTP %d", code)
	}
	done, err := machineRequest(owner.base+repoapi.CIPoolWorkerPath, token, map[string]string{
		"action": "finish", "id": item["id"], "lease": item["lease"], "result": "success",
	})
	if err != nil || done.status != 204 {
		t.Fatalf("finish named pipeline job: HTTP %d %v", done.status, err)
	}
	return path, item["id"]
}

func drillArtifactRegister(t *testing.T, owner *sessionClient, base, name string) string {
	t.Helper()
	status, body := owner.request(t, http.MethodPost, base+"/ci-shared-runners", map[string]any{
		"name": name, "expires_in_days": 1, "executor": "docker", "os": "linux", "arch": "amd64", "run_untagged": true,
	})
	var response struct{ Token string }
	if status != 201 || json.Unmarshal(body, &response) != nil || response.Token == "" {
		t.Fatalf("register artifact fixture worker: HTTP %d", status)
	}
	return response.Token
}
