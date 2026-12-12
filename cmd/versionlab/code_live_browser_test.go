package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOfficialLoreCodeLiveBrowser(t *testing.T) {
	bin, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	web, script := os.Getenv("VERSIONLAB_TEST_CODE_LIVE_WEB"), os.Getenv("VERSIONLAB_TEST_CODE_LIVE_BROWSER")
	if bin == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled VersionLab frontend and Chromium script required")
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

	push := func(branch, filename, message string) {
		t.Helper()
		mirrorCLI(t, bin, dir, home, d.ca, "branch", "switch", branch)
		mirrorWrite(t, filepath.Join(dir, "src", filename), []byte(message+"\n"))
		mirrorCLI(t, bin, dir, home, d.ca, "stage", "src/"+filename)
		mirrorCLI(t, bin, dir, home, d.ca, "commit", message)
		mirrorCLI(t, bin, dir, home, d.ca, "push")
	}
	push("feature", "feature-base.txt", "Initial feature work")
	feature := mirrorField(t, mirrorCLI(t, bin, dir, home, d.ca, "--remote", "branch", "info", "feature"), "branchInfo", "id")

	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ready := filepath.Join(root, "client-ready")
	cmd := exec.CommandContext(ctx, "node", script, d.webURL, repo.Native, feature, ready)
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
	push(main, "after-main.txt", "Native main push")
	push(feature, "after-feature.txt", "Native feature push")
	if err := <-done; err != nil {
		t.Fatalf("browser did not apply native pushes: %v\n%s", err, output.String())
	}
	t.Log(output.String())
}
