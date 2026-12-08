package repoapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConcurrentFileReadCancellationCleansOnlyItsPrivateDirectory(t *testing.T) {
	workspace := t.TempDir()
	sidecar := make(chan string, 1)
	s := &Server{lore: &fakeCLI{run: func(ctx context.Context, _ string, _ bool, args []string) (string, error) {
		name := argValue(args, "--output")
		if argValue(args, "--path") == "cancelled.txt" {
			if err := os.WriteFile(name+".~loretemp", []byte("interrupted native write"), 0o600); err != nil {
				return "", err
			}
			sidecar <- name + ".~loretemp"
			<-ctx.Done()
			return "", ctx.Err()
		}
		return "", os.WriteFile(name, []byte("unrelated stream"), 0o600)
	}}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	aborted := make(chan error, 1)
	go func() {
		temp, err := s.fetchFileTemp(ctx, workspace, "", "cancelled.txt", "")
		if temp != nil {
			temp.cleanup()
		}
		aborted <- err
	}()
	var stale string
	select {
	case stale = <-sidecar:
	case err := <-aborted:
		t.Fatalf("native write never staged sidecar: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("native write did not start")
	}
	active, err := s.fetchFileTemp(t.Context(), workspace, "", "active.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	defer active.cleanup()
	if active.root == filepath.Dir(stale) {
		t.Fatal("parallel file hydrations shared the same directory")
	}
	if st, err := os.Stat(active.root); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("active stream directory not private: %v, %v", st, err)
	}
	cancel()
	if err := <-aborted; !errors.Is(err, context.Canceled) {
		t.Fatalf("unexpected interrupted Lore command result: %v", err)
	}
	if _, err := os.Lstat(filepath.Dir(stale)); !os.IsNotExist(err) {
		t.Fatalf("interrupted command left staging behind: %v", err)
	}
	if data, err := os.ReadFile(active.path); err != nil || string(data) != "unrelated stream" {
		t.Fatalf("one request cleaned another request's file: %q, %v", data, err)
	}
	active.cleanup()
	if _, err := os.Lstat(active.root); !os.IsNotExist(err) {
		t.Fatalf("caller did not clean after consuming result: %v", err)
	}
}
