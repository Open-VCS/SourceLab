package main

import (
	"archive/tar"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/sourcelab-runner/pipeline"
)

func TestOfficialWindowsManualQueueBrowser(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_WINDOWS_QUEUE_WEB"), os.Getenv("SOURCELAB_TEST_WINDOWS_QUEUE_BROWSER")
	if cli == "" || daemon == "" || web == "" || script == "" {
		t.Skip("stock Lore, compiled SourceLab and Windows queue browser script required")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, cli, daemon, true, web)
	reader := newSessionClient(t, d.webURL)
	readerID := reader.register(t, "outputviewer", "outputviewer@example.test", "disposable-viewer-password")
	// Fixed, canonical input to the runner HTTP protocol exercised by Chromium.
	// Actual packaged Windows execution is qualified in TestOfficialLoreDedicatedWindowsRunner.
	var buffer bytes.Buffer
	tw := tar.NewWriter(&buffer)
	const payload = "native CI artifact\n"
	if err := tw.WriteHeader(&tar.Header{Name: "report.txt", Mode: 0644, Typeflag: tar.TypeReg, Size: int64(len(payload)), Format: tar.FormatUSTAR}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(t.TempDir(), "expected.tar")
	if err := os.WriteFile(artifact, buffer.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			slug := "windows-queue-" + width
			repo := d.create(t, slug)
			drillJSON(t, d.owner, "POST", "/api/v1/repos/"+repo.ID+"/collaborators", map[string]string{"user_id": readerID, "role": "read"}, nil, 201)
			revision := d.seed(t, repo, pipeline.Filename, []byte("version: 1\nsteps: [[build], [verify]]\n"))
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, "node", script, d.webURL, repo.ID, slug, revision, width, artifact).CombinedOutput()
			if err != nil {
				t.Fatalf("Windows runner settings: %v\n%s", err, output)
			}
			t.Log(string(output))
		})
	}
}
