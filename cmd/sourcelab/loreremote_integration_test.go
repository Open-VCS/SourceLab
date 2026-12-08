package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
)

// Run with SOURCELAB_TEST_LORE and SOURCELAB_TEST_LORESERVER set to the
// official 0.15.0 binaries. Every HTTP and Lore endpoint is disposable loopback.
func TestProductionLoreRemoteAdapter(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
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
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	src, dst := startMirrorInstance(t, binary, server), startMirrorInstance(t, binary, server)
	from, to := src.create(t, "mirror-adapter-source"), dst.create(t, "mirror-adapter-target")
	want := []byte("native\x00source\xffbytes")
	pin := src.seed(t, from, "payload.dat", want)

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
	code, body := dst.owner.request(t, http.MethodPost, "/api/v1/repos/"+to.ID+"/access-tokens",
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
	if err != nil || source == nil || source.Revision != pin || len(source.Files) != 1 ||
		source.Files[0].Path != "payload.dat" || !bytes.Equal(source.Files[0].Data, want) {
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
	if err != nil || got == nil || got.Revision != published || len(got.Files) != 1 ||
		got.Files[0].Path != "payload.dat" || !bytes.Equal(got.Files[0].Data, want) {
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
