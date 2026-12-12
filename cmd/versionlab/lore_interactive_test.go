package main

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func e2eInteractiveLogin(t *testing.T, binary, dir, home, caFile, webOrigin, remote, mode string, browser *sessionClient, approve bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, binary, "--json", "auth", "login", remote, "--no-browser", "--non-interactive")
	command.Dir = dir
	command.Env = append(append(os.Environ(), e2eCLIEnv(home, caFile)...), "LORE_AUTH_MODE="+mode)
	events, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waited := false
	defer func() {
		if !waited {
			cancel()
			_ = command.Wait()
		}
	}()

	var sawLink, sawDecision bool
	expectedClient := "Lore Desktop / CLI"
	if mode == "oidc" {
		expectedClient = "versionlab"
	}
	var failureReason string
	scanner := bufio.NewScanner(events)
	for scanner.Scan() {
		var event struct {
			TagName string `json:"tagName"`
			Data    struct {
				URL     string `json:"url"`
				Message string `json:"message"`
				Error   struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"data"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}
		if event.TagName == "complete" && event.Data.Error.Message != "" {
			failureReason = event.Data.Error.Message
		}
		if event.TagName != "authUrl" || sawLink {
			continue
		}
		sawLink = true
		link, err := url.Parse(event.Data.URL)
		if err != nil || link.Path != "/device" || link.Scheme+"://"+link.Host != webOrigin || link.Query().Get("user_code") == "" {
			t.Fatal("stock interactive login did not open the expected web approval URL")
		}
		code := link.Query().Get("user_code")
		status, body := browser.request(t, http.MethodGet, "/api/v1/auth/device?user_code="+url.QueryEscape(code), nil)
		if status != http.StatusOK || !strings.Contains(string(body), `"client_id":"`+expectedClient+`"`) || !strings.Contains(string(body), `"pending"`) {
			t.Fatalf("native browser approval was not pending: HTTP %d", status)
		}
		action := "/api/v1/auth/device/deny"
		if approve {
			action = "/api/v1/auth/device/approve"
		}
		status, _ = browser.request(t, http.MethodPost, action, map[string]string{"user_code": code})
		if status != http.StatusOK {
			t.Fatalf("could not record the browser's decision: HTTP %d", status)
		}
		sawDecision = true
	}
	waitErr := command.Wait()
	waited = true
	if !sawLink || !sawDecision {
		t.Fatalf("stock client did not complete browser approval: %v (%s)", waitErr, failureReason)
	}
	if approve && waitErr != nil {
		t.Fatalf("stock client rejected approved login: %v (%s)", waitErr, failureReason)
	}
	if !approve && (waitErr == nil || !strings.Contains(failureReason, "Not authorized to access repository")) {
		t.Fatalf("stock client did not report the browser denial: %v (%s)", waitErr, failureReason)
	}
}

func e2eProveInteractiveLogin(t *testing.T, binary, root, caFile, webOrigin, remote, remoteName string, owner *sessionClient) {
	t.Helper()
	remoteServer := strings.TrimSuffix(remote, "/"+remoteName)
	variant := strings.NewReplacer("/", "-", " ", "-").Replace(t.Name())
	home := filepath.Join(root, variant+"-interactive-home")
	e2eInteractiveLogin(t, binary, root, home, caFile, webOrigin, remoteServer, "auto", owner, true)
	output, err := e2eLoreRunErr(binary, root, home, caFile, "--json", "repository", "list", remoteServer)
	if err != nil || !strings.Contains(output, remoteName) {
		t.Fatalf("approved identity could not list the private repository: %v\n%s", err, output)
	}
	clone := filepath.Join(root, variant+"-interactive-clone")
	e2eLoreRun(t, binary, root, home, caFile, "clone", remote, clone)
	e2eReadFile(t, filepath.Join(clone, "README.md"))
	e2eWriteFile(t, filepath.Join(clone, "interactive.txt"), variant+"\n")
	e2eLoreRun(t, binary, clone, home, caFile, "--repository", clone, "stage", "interactive.txt")
	e2eLoreRun(t, binary, clone, home, caFile, "--repository", clone, "commit", "interactive login native write")
	e2eLoreRun(t, binary, clone, home, caFile, "--repository", clone, "push")
	verification := filepath.Join(root, variant+"-interactive-verify")
	e2eLoreRun(t, binary, root, home, caFile, "clone", remote, verification)
	if content := e2eReadFile(t, filepath.Join(verification, "interactive.txt")); content != variant+"\n" {
		t.Fatalf("second native clone could not read the browser-approved push: %q", content)
	}

	deniedHome := filepath.Join(root, variant+"-interactive-denied")
	e2eInteractiveLogin(t, binary, root, deniedHome, caFile, webOrigin, remoteServer, "auto", owner, false)
	if output, err := e2eLoreRunErr(binary, root, deniedHome, caFile, "clone", remote, filepath.Join(root, variant+"-denied-clone")); err == nil {
		t.Fatalf("denied identity unexpectedly cloned a private repository:\n%s", output)
	}
}

// The source advertises both supported flows but leaves the gRPC key preferred
// for backward compatibility. Exercise explicitly selected OIDC as a separate
// client, including the default read-only grant.
func e2eProveOIDCDeviceLogin(t *testing.T, binary, root, caFile, webOrigin, remote, remoteName string, owner *sessionClient) {
	t.Helper()
	remoteServer := strings.TrimSuffix(remote, "/"+remoteName)
	home := filepath.Join(root, "oidc-home")
	e2eInteractiveLogin(t, binary, root, home, caFile, webOrigin, remoteServer, "oidc", owner, true)
	t.Setenv("LORE_AUTH_MODE", "oidc")
	output, err := e2eLoreRunErr(binary, root, home, caFile, "--json", "repository", "list", remoteServer)
	if err != nil || !strings.Contains(output, remoteName) {
		t.Fatalf("OIDC device identity could not list the private repository: %v\n%s", err, output)
	}
	clone := filepath.Join(root, "oidc-clone")
	e2eLoreRun(t, binary, root, home, caFile, "clone", remote, clone)
	e2eReadFile(t, filepath.Join(clone, "README.md"))
	e2eWriteFile(t, filepath.Join(clone, "oidc.txt"), "restricted OIDC read grant\n")
	e2eLoreRun(t, binary, clone, home, caFile, "--repository", clone, "stage", "oidc.txt")
	e2eLoreRun(t, binary, clone, home, caFile, "--repository", clone, "commit", "local checkout change")
	output, err = e2eLoreRunErr(binary, clone, home, caFile, "--repository", clone, "push")
	if err == nil || !loreAuthorizationDenied(output) {
		t.Fatalf("OIDC read-only push must be denied: %v\n%s", err, output)
	}
}
