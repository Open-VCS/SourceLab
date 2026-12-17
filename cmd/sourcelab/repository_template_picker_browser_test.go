package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOfficialRepositoryTemplatePickerBrowser(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_TEMPLATE_PICKER_WEB"), os.Getenv("SOURCELAB_TEST_TEMPLATE_PICKER_BROWSER")
	if cli == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled SourceLab frontend, and template picker browser script required")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, cli, daemon, false, web)
	t.Cleanup(d.stop)
	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			slug := "shared-starter-" + width
			var source mirrorRepo
			drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos",
				map[string]string{"slug": slug, "visibility": "public"}, &source, http.StatusCreated)
			initial := d.seed(t, source, "README.md", []byte("The pinned starter contents.\n"))
			drillJSON(t, d.owner, http.MethodPut, "/api/v1/repos/"+source.ID+"/template-sharing",
				map[string]any{"enabled": true, "generation": ""}, nil, http.StatusOK)

			ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
			defer cancel()
			root := t.TempDir()
			ready, advanced := filepath.Join(root, "ready"), filepath.Join(root, "advanced")
			cmd := exec.CommandContext(ctx, "node", script, d.webURL, width, source.ID, slug, initial, ready, advanced)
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
				if _, err := os.Stat(ready); err == nil {
					break
				} else if !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				select {
				case <-ticker.C:
				case err := <-done:
					t.Fatalf("browser did not reach the verified selection: %v\n%s", err, output.String())
				case <-ctx.Done():
					t.Fatalf("browser did not reach the verified selection: %v\n%s", ctx.Err(), output.String())
				}
			}
			if newer := d.seed(t, source, "README.md", []byte("A newer revision must not enter the copy.\n")); initial == newer {
				t.Fatal("fixture did not advance the exact native branch")
			}
			mirrorWrite(t, advanced, []byte("advanced"))
			if err := <-done; err != nil {
				t.Fatalf("template picker browser: %v\n%s", err, output.String())
			}
			t.Log(output.String())
		})
	}
}
