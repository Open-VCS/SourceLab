package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuthenticatedStockLoreBranchProtection(t *testing.T) {
	binary, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || daemon == "" {
		t.Skip("the pinned official Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstance(t, binary, daemon)
	repo := d.create(t, "protected-demo")
	initial := d.seed(t, repo, "initial.txt", []byte("native initial revision"))
	remote := d.loreURL + "/" + repo.Native
	work := t.TempDir()
	writer := newSessionClient(t, d.webURL)
	actor := writer.register(t, "branchwriter", "branchwriter@example.test", "disposable-strong-password")
	endpoint := "/api/v1/repos/" + repo.ID
	if code, _ := d.owner.request(t, http.MethodPost, endpoint+"/collaborators",
		map[string]string{"user_id": actor, "role": "write"}); code != http.StatusCreated {
		t.Fatalf("grant collaborator write: HTTP %d", code)
	}
	ownerHome, writerHome := filepath.Join(work, "owner-home"), filepath.Join(work, "writer-home")
	mirrorLogin(t, binary, work, ownerHome, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "owner"))
	mirrorLogin(t, binary, work, writerHome, d.ca, d.webURL, remote, writer.createManagedToken(t, "writer"))
	branch := mirrorField(t, mirrorCLI(t, binary, work, ownerHome, d.ca, "repository", "info", remote), "repositoryData", "defaultBranch")
	clone := filepath.Join(work, "writer")
	mirrorCLI(t, binary, work, writerHome, d.ca, "clone", remote, clone)
	path := endpoint + "/branches/" + branch
	arg := func(old, next, confirm bool, revision string) map[string]any {
		return map[string]any{"expected_protected": old, "protected": next, "confirm_unprotect": confirm, "revision": revision}
	}
	var verdict struct {
		Protected *bool `json:"protected"`
	}
	testResponse := func(client *sessionClient, input map[string]any, wantStatus int, protection bool) {
		t.Helper()
		code, body := client.request(t, http.MethodPut, path+"/protection", input)
		verdict.Protected = nil
		if code != wantStatus || code == 200 && (json.Unmarshal(body, &verdict) != nil || verdict.Protected == nil || *verdict.Protected != protection) {
			t.Fatalf("protection action HTTP %d: %s", code, body)
		}
	}
	testResponse(writer, arg(false, true, false, initial), http.StatusForbidden, false)
	testResponse(d.owner, arg(false, true, false, strings.Repeat("f", 64)), http.StatusConflict, false)
	if code, body := d.owner.request(t, http.MethodPut, endpoint+"/branches/main/protection", arg(false, true, false, initial)); code != http.StatusUnprocessableEntity {
		t.Fatalf("branch name accepted instead of an ID: HTTP %d %s", code, body)
	}
	testResponse(d.owner, arg(false, true, false, initial), http.StatusOK, true)
	testResponse(d.owner, arg(false, true, false, initial), http.StatusConflict, false)
	code, body := writer.request(t, http.MethodGet, path+"/actions?revision="+initial, nil)
	if code != http.StatusOK || json.Unmarshal(body, &verdict) != nil || verdict.Protected == nil || !*verdict.Protected {
		t.Fatalf("confirmed policy wasn't visible to a reader: HTTP %d %s", code, body)
	}
	if raw, err := e2eLoreRunErr(binary, clone, writerHome, d.ca, "--remote", "branch", "unprotect", branch); err == nil || !loreAuthorizationDenied(raw) {
		t.Fatalf("native writer permission unexpectedly bypassed protection: %v %s", err, raw)
	}
	mirrorWrite(t, filepath.Join(clone, "writer.txt"), []byte("only pushed after unprotect"))
	mirrorCLI(t, binary, clone, writerHome, d.ca, "stage", "writer.txt")
	mirrorCLI(t, binary, clone, writerHome, d.ca, "commit", "write to guarded branch")
	if _, err := e2eLoreRunErr(binary, clone, writerHome, d.ca, "push"); err == nil {
		t.Fatal("ordinary native writer bypassed protected branch")
	}
	remoteTip := func() string {
		return mirrorField(t, mirrorCLI(t, binary, clone, writerHome, d.ca, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	}
	if tip := remoteTip(); tip != initial {
		t.Fatal("protected branch tip unexpectedly changed")
	}
	testResponse(d.owner, arg(true, false, false, initial), http.StatusUnprocessableEntity, false)
	testResponse(writer, arg(true, false, true, initial), http.StatusForbidden, false)
	testResponse(d.owner, arg(true, false, true, initial), http.StatusOK, false)
	mirrorCLI(t, binary, clone, writerHome, d.ca, "push")
	if tip := remoteTip(); tip == initial {
		t.Fatal("native writer didn't advance the branch after unprotect")
	}
}
