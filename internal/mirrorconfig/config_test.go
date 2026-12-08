package mirrorconfig

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const gitPeer = `
[[peers]]
id = "engineering"
label = "Engineering mirror"
kind = "git"
repository_id = "c0ae38d9-92ac-4fce-98a4-dc106b98f256"
url = "https://git.example.test/team/engine.git"
allowed_origin = "https://GIT.example.test:443"
branch = "releases/main"
`
const lorePeer = `
[[peers]]
id = "remote-lore"
label = "Secondary Lore mirror"
kind = "lore"
repository_id = "df722314-be5b-4e9c-b647-df8b1c3db20b"
url = "lores://lore.example.test:41337"
allowed_origin = "lores://lore.example.test:41337"
branch = "675934f156eb4740b174ace58b4362b1"
native_id = "44b5b9118a554e81b9e54e0f2392b8aa"
secret_file = "/run/secrets/lore-mirror-pat"
ca_file = "/etc/source-mirrors/internal-ca.pem"
`

func manifest(t *testing.T, peers string) (string, string) {
	t.Helper()
	base := t.TempDir()
	workspace := filepath.Join(base, "scratch")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "manifest.toml")
	write(t, path, fmt.Sprintf("workspace_root = %q\n%s", workspace, peers))
	return path, workspace
}

func write(t *testing.T, path, raw string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadApprovedPeersWithoutPeerConnectionsOrReadingSecrets(t *testing.T) {
	path, root := manifest(t, gitPeer+lorePeer)
	got, err := Load(path)
	if err != nil || len(got.Peers) != 2 || got.WorkspaceRoot != root {
		t.Fatalf("failed to load operator allowlist: %v", err)
	}
	if got.Peers[0].Branch != "releases/main" || got.Peers[1].NativeID != "44b5b9118a554e81b9e54e0f2392b8aa" {
		t.Fatal("peer identifiers lost")
	}
	if secret, err := got.Peers[0].ReadSecret(); secret != "" || err != nil {
		t.Fatal("anonymous Git required a credential")
	}
	b, err := json.Marshal(got.Peers[1])
	if err != nil || string(b) != `{"id":"remote-lore","label":"Secondary Lore mirror","kind":"lore"}` {
		t.Fatalf("operator config was not redacted: %s", b)
	}
}

func TestRejectUnsupportedPeersAndRedactDecoderErrors(t *testing.T) {
	cases := map[string][2]string{
		"unknown secret": {`branch = "releases/main"`, `branch = "releases/main"
password = "fixture-should-not-leak"`},
		"url credentials":     {"https://git.example.test/", "https://user:fixture-should-not-leak@git.example.test/"},
		"plaintext Git":       {"https://git.example.test/", "http://git.example.test/"},
		"cross host":          {"https://git.example.test/", "https://not-git.example.test/"},
		"cross port":          {"https://git.example.test/", "https://git.example.test:444/"},
		"prefix boundary":     {"https://git.example.test/", "https://git.example.test.evil.test/"},
		"escaped path":        {"team/engine.git", "%2e%2e/engine.git"},
		"dot segment":         {"team/engine.git", "team/../engine.git"},
		"origin path":         {"https://GIT.example.test:443", "https://GIT.example.test:443/team"},
		"query":               {"team/engine.git", "team/engine.git?fixture-should-not-leak"},
		"revision expression": {"releases/main", "releases/main~1"},
		"branch head syntax":  {"releases/main", "refs/heads/main"},
		"branch lock":         {"releases/main", "release.lock/main"},
		"repository UUID":     {"c0ae38d9-92ac-4fce-98a4-dc106b98f256", "c0ae38d992ac4fce98a4dc106b98f256"},
	}
	for name, pair := range cases {
		t.Run(name, func(t *testing.T) {
			path, _ := manifest(t, strings.Replace(gitPeer, pair[0], pair[1], 1))
			got, err := Load(path)
			if got != nil || !errors.Is(err, ErrManifest) || strings.Contains(err.Error(), "fixture-should-not-leak") {
				t.Fatalf("allowlist did not reject unsafe input safely: %v", err)
			}
		})
	}
	for _, peers := range []string{
		gitPeer + gitPeer,
		gitPeer + "\nusername = \"a\"",
		strings.ReplaceAll(lorePeer, "lores://", "lore://"),
		strings.ReplaceAll(lorePeer, ":41337", ""),
		lorePeer + "\nauth_url = \"https://ignored.example.test\"",
		strings.Replace(lorePeer, "675934f156eb4740b174ace58b4362b1", "main", 1),
		strings.Replace(lorePeer, "/run/secrets/lore-mirror-pat", "relative", 1),
		strings.Replace(lorePeer, "44b5b9118a554e81b9e54e0f2392b8aa", strings.Repeat("0", 32), 1),
	} {
		path, _ := manifest(t, peers)
		if _, err := Load(path); !errors.Is(err, ErrManifest) {
			t.Fatalf("invalid peer accepted: %v", err)
		}
	}
}

func TestWorkspaceIsDedicatedAndPrivate(t *testing.T) {
	path, root := manifest(t, gitPeer)
	badPath := filepath.Join(root, "peers.toml")
	write(t, badPath, fmt.Sprintf("workspace_root = %q\n%s", root, gitPeer))
	if _, err := Load(badPath); !errors.Is(err, ErrManifest) {
		t.Fatal("allowed manifest in scratch directory")
	}
	link := filepath.Join(filepath.Dir(root), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skip(err)
	}
	write(t, path, fmt.Sprintf("workspace_root = %q\n%s", link, gitPeer))
	if _, err := Load(path); !errors.Is(err, ErrManifest) {
		t.Fatal("allowed symlink as scratch directory")
	}
	write(t, path, fmt.Sprintf("workspace_root = %q\n%s", root, gitPeer))
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); !errors.Is(err, ErrManifest) {
		t.Fatal("allowed shared workspace")
	}
}

func TestReadRotatedMountedSecretAndRejectInvalidContent(t *testing.T) {
	dir := t.TempDir()
	secret := filepath.Join(dir, "token-file")
	link := filepath.Join(dir, "mount")
	write(t, secret, "a:t0ken\r\n")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip(err)
	}
	p := Peer{Kind: "lore", SecretFile: link}
	if got, err := p.ReadSecret(); got != "a:t0ken" || err != nil {
		t.Fatalf("failed to read mounted secret: %v", err)
	}
	write(t, secret, "rotated")
	if got, err := p.ReadSecret(); got != "rotated" || err != nil {
		t.Fatalf("failed to read rotated credential: %v", err)
	}
	for _, invalid := range []string{"", "\n", "a\nb", "a\x00", "a\xff", strings.Repeat("a", maxSecret+1)} {
		write(t, secret, invalid)
		if got, err := p.ReadSecret(); got != "" || err != ErrSecret {
			t.Fatalf("invalid credential was not rejected safely: %v", err)
		}
	}
	if err := os.Remove(secret); err != nil {
		t.Fatal(err)
	}
	if got, err := p.ReadSecret(); got != "" || err != ErrSecret {
		t.Fatalf("missing credential was not rejected safely: %v", err)
	}
	p.SecretFile = dir
	if _, err := p.ReadSecret(); err != ErrSecret {
		t.Fatalf("accepted a directory as credential: %v", err)
	}
}
