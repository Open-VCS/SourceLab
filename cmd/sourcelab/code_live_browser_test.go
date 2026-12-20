package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestOfficialLoreCodeLiveBrowser(t *testing.T) {
	testOfficialLoreCodeLiveBrowser(t, false)
}

func TestOfficialLoreNativePushCodeLiveBrowser(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the managed official Lore push bridge is only tested on Linux")
	}
	testOfficialLoreCodeLiveBrowser(t, true)
}

func testOfficialLoreCodeLiveBrowser(t *testing.T, requireBridge bool) {
	t.Helper()
	bin, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_CODE_LIVE_WEB"), os.Getenv("SOURCELAB_TEST_CODE_LIVE_BROWSER")
	if bin == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled SourceLab frontend and Chromium script required")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, bin, daemon, false, web)
	t.Cleanup(d.stop)
	repo := d.create(t, "live-code")
	if err := os.MkdirAll(filepath.Join(workspaceFor(t, d.dbPath, d.workspaces, repo.ID), "src"), 0700); err != nil {
		t.Fatal(err)
	}
	d.seed(t, repo, "src/before.txt", []byte("Initial content\n"))

	native := d.loreURL + "/" + repo.Native
	root := t.TempDir()
	home, dir := filepath.Join(root, "owner"), filepath.Join(root, "checkout")
	mirrorLogin(t, bin, root, home, d.ca, d.webURL, native, d.owner.createManagedToken(t, "live-code-fixture"))
	mirrorCLI(t, bin, root, home, d.ca, "clone", native, dir)
	main := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "repository", "info", native), "repositoryData", "defaultBranch")
	mirrorCLI(t, bin, dir, home, d.ca, "branch", "create", "feature", "--scope", "default")

	prepare := func(work, branch, filename, message string) {
		t.Helper()
		mirrorCLI(t, bin, work, home, d.ca, "branch", "switch", branch)
		mirrorWrite(t, filepath.Join(work, "src", filename), []byte(message+"\n"))
		mirrorCLI(t, bin, work, home, d.ca, "stage", "src/"+filename)
		mirrorCLI(t, bin, work, home, d.ca, "commit", message)
	}
	prepare(dir, "feature", "feature-base.txt", "Initial feature work")
	mirrorCLI(t, bin, dir, home, d.ca, "push")
	feature := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", "feature"), "branchInfo", "id")

	// Prepare both independent committed checkouts before the browser subscribes.
	// Only the real pushes happen during the response-vs-poll timing window.
	defaultWork, featureWork := filepath.Join(root, "default-work"), filepath.Join(root, "feature-work")
	mirrorCLI(t, bin, root, home, d.ca, "clone", native, defaultWork)
	mirrorCLI(t, bin, root, home, d.ca, "clone", native, featureWork)
	prepare(defaultWork, main, "after-main.txt", "Native main push")
	prepare(featureWork, feature, "after-feature.txt", "Native feature push")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ready := filepath.Join(root, "client-ready")
	cmd := exec.CommandContext(ctx, "node", script, d.webURL, repo.Native, feature, ready)
	if requireBridge {
		cmd.Args = append(cmd.Args, "push")
	}
	var output lockedBuffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		_, err := os.Stat(ready)
		if err == nil {
			break
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		select {
		case <-ticker.C:
		case err := <-done:
			t.Fatalf("browser exited before native pushes: %v\n%s", err, output.String())
		case <-ctx.Done():
			t.Fatalf("browser did not reach the initial directory: %v\n%s", ctx.Err(), output.String())
		}
	}
	mirrorCLI(t, bin, defaultWork, home, d.ca, "push")
	mirrorCLI(t, bin, featureWork, home, d.ca, "push")
	if err := <-done; err != nil {
		t.Fatalf("browser did not apply native pushes: %v\n%s", err, output.String())
	}
	t.Log(output.String())
}
