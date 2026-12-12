package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
	"github.com/Open-VCS/VersionLab/internal/mirrorjob"
)

// Run with VERSIONLAB_TEST_LORE and VERSIONLAB_TEST_LORESERVER set to the
// official 0.15.0 binaries. Every HTTP and Lore endpoint is disposable loopback.
func TestProductionLoreRemoteAdapter(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official stock 0.15.0 binaries not supplied")
	}
	for _, bin := range []string{binary, server} {
		out, err := exec.Command(bin, "--version").CombinedOutput()
		if err != nil || !strings.Contains(string(out), "0.15.0") {
			t.Fatal("test requires official 0.15.0 binaries")
		}
	}
	local := t.TempDir()
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	src, dst := startMirrorInstance(t, binary, server), startMirrorInstance(t, binary, server)
	from, to := src.create(t, "mirror-adapter-source"), dst.create(t, "mirror-adapter-target")
	// Incompressible, above the previous 64 MiB ceiling, and generated
	// directly into the native checkout without allocating a giant slice.
	const wantSize = 72 << 20
	sourceCheckout := workspaceFor(t, src.dbPath, src.workspaces, from.ID)
	payload, err := os.Create(filepath.Join(sourceCheckout, "payload.dat"))
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(payload, hash), rand.NewChaCha8([32]byte{1}), wantSize); err != nil {
		_ = payload.Close()
		t.Fatal(err)
	}
	if err := payload.Close(); err != nil {
		t.Fatal(err)
	}
	wantHash := string(hash.Sum(nil))
	code, body := src.owner.request(t, http.MethodPost, "/api/v1/repos/"+from.ID+"/commit",
		map[string]any{"message": "Stream a large native payload", "files": []string{"payload.dat"}})
	var seed struct{ Revision string }
	if code != http.StatusOK || json.Unmarshal(body, &seed) != nil || len(seed.Revision) != 64 {
		t.Fatalf("seed large native payload: HTTP %d", code)
	}
	pin := seed.Revision
	fileMatches := func(s *mirrorbridge.Snapshot) bool {
		if s == nil || len(s.Files) != 1 {
			return false
		}
		f := s.Files[0]
		if f.Path != "payload.dat" || f.ByteSize() != wantSize || f.DiskPath == "" || f.Data != nil {
			return false
		}
		r, err := f.Open()
		if err != nil {
			return false
		}
		h := sha256.New()
		_, err = io.Copy(h, r)
		return errors.Join(err, r.Close()) == nil && string(h.Sum(nil)) == wantHash
	}

	config := func(d mirrorInstance, repo mirrorRepo, token, home string) mirrorjob.LoreRemote {
		t.Helper()
		remote := d.loreURL + "/" + repo.Native
		mirrorLogin(t, binary, local, home, d.ca, d.webURL, remote, token)
		info := mirrorCLI(t, binary, local, home, d.ca, "repository", "info", remote)
		return mirrorjob.LoreRemote{
			URL: d.loreURL, Branch: mirrorField(t, info, "repositoryData", "defaultBranch"),
			RepositoryID: mirrorField(t, info, "repositoryData", "id"),
			Token:        token, CAFile: d.ca, AllowedOrigin: d.loreURL,
		}
	}
	srcConfig := config(src, from, src.scoped(t, from, ""), filepath.Join(local, "source-setup-home"))
	code, body = dst.owner.request(t, http.MethodPost, "/api/v1/repos/"+to.ID+"/access-tokens",
		map[string]any{"name": "mirror adapter scoped write", "expires_in_days": 1, "mode": "mirror_write"})
	var writer struct{ ID, Token string }
	if code != http.StatusCreated || json.Unmarshal(body, &writer) != nil || writer.ID == "" || writer.Token == "" {
		t.Fatalf("failed to issue disposable mirror credential: HTTP %d", code)
	}
	dstConfig := config(dst, to, writer.Token, filepath.Join(local, "target-setup-home"))

	// The adapter must ignore any process credentials (even a bad value)
	// rather than use a shared auth store or exchange the provided token.
	t.Setenv("LORE_TOKEN", "valid-only-in-another-context")
	t.Setenv("LORE_ACCESS_TOKEN", "unrelated")
	t.Setenv("LORE_IDENTITY_TOKEN", "unrelated")
	t.Setenv("LORE_TLS_INSECURE", "1")

	a, cleanupA, err := mirrorjob.OpenLoreEndpoint(ctx, local, binary, srcConfig)
	if err != nil {
		t.Fatalf("open authenticated source: %v", err)
	}
	defer cleanupA()
	b, cleanupB, err := mirrorjob.OpenLoreEndpoint(ctx, local, binary, dstConfig)
	if err != nil {
		t.Fatalf("open authenticated target: %v", err)
	}
	defer cleanupB()
	source, err := a.Read(ctx)
	if err != nil || !fileMatches(source) || source.Revision != pin {
		t.Fatalf("source did not return the exact native revision and bytes: %v", err)
	}
	blank, err := b.Read(ctx)
	if blank != nil || err != nil {
		t.Fatalf("existing empty branch was not recognized: %v", err)
	}
	if _, err := b.Publish(ctx, "", *source); !errors.Is(err, mirrorjob.ErrLoreRemoteNeedsSeed) {
		t.Fatalf("empty branch cannot be written without an exact pin: %v", err)
	}
	base := dst.seed(t, to, "old.txt", []byte("must disappear from the mirrored tree"))
	published, err := b.Publish(ctx, base, *source)
	if err != nil || len(published) != 64 || published == base || published == pin {
		t.Fatalf("native pin publication failed: %v", err)
	}
	got, err := b.Read(ctx)
	if err != nil || !fileMatches(got) || got.Revision != published {
		t.Fatalf("target did not preserve pinned content and deletion: %v", err)
	}
	if _, err := b.Publish(ctx, base, *source); !errors.Is(err, mirrorjob.ErrLoreRemoteConflict) {
		t.Fatalf("adapter must reject changed target: %v", err)
	}
	same, err := b.Publish(ctx, published, *source)
	if err != nil || same != published {
		t.Fatalf("unchanged candidate should be a no-op: %v", err)
	}
	code, _ = dst.owner.request(t, http.MethodDelete, "/api/v1/repos/"+to.ID+"/access-tokens/"+writer.ID, nil)
	if code != http.StatusNoContent {
		t.Fatalf("revoke fixture token: HTTP %d", code)
	}
	if _, err := b.Read(ctx); err == nil {
		t.Fatal("revoked target credential could read the cached snapshot")
	}
}
