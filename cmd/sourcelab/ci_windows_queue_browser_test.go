package main

import (
	"context"
	"os"
	"os/exec"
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
	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			slug := "windows-queue-" + width
			repo := d.create(t, slug)
			revision := d.seed(t, repo, pipeline.Filename, []byte("version: 1\nsteps: [[build], [verify]]\n"))
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, "node", script, d.webURL, repo.ID, slug, revision, width).CombinedOutput()
			if err != nil {
				t.Fatalf("Windows runner settings: %v\n%s", err, output)
			}
			t.Log(string(output))
		})
	}
}
