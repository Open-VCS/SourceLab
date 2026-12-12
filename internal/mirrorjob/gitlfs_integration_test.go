package mirrorjob

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
)

// A smart-HTTP Git server plus an independent Basic LFS storage endpoint.
// The receive-pack endpoint gives the fixture an observable ordering boundary.
func TestGitMirrorLargeLFSRoundTrip(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git is not installed")
	}
	ctx := t.Context()
	root := t.TempDir()
	repo := filepath.Join(root, "large.git")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	if err := mirrorbridge.InitGitWorkspace(ctx, repo); err != nil {
		t.Fatal(err)
	}
	raw, err := exec.CommandContext(ctx, git, "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(strings.TrimSpace(string(raw)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skip("Git smart HTTP backend is not installed")
	}
	const base = "/large.git/info/lfs"
	storage := t.TempDir()
	var uploads, downloads, receives atomic.Int64
	var refuse atomic.Bool
	var srv *httptest.Server
	delegate := &cgi.Handler{Path: backend, Root: "/", Dir: root, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.receivepack", "GIT_CONFIG_VALUE_0=true"}}
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "fixture" || pass != "test-only" {
			w.Header().Set("WWW-Authenticate", `Basic realm="LFS fixture"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == base+"/objects/batch":
			var in struct {
				Operation string
				Objects   []struct {
					OID  string
					Size int64
				}
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Objects) != 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			p := in.Objects[0]
			if data, err := hex.DecodeString(p.OID); err != nil || len(data) != 32 || p.Size < 0 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			actions := map[string]any{}
			assetPath := base + "/data/" + p.OID
			verifyPath := base + "/verify/" + p.OID
			_, statErr := os.Stat(filepath.Join(storage, p.OID))
			switch in.Operation {
			case "download":
				if statErr != nil {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				actions["download"] = map[string]string{"href": srv.URL + assetPath}
			case "upload":
				if statErr != nil {
					actions["upload"] = map[string]string{"href": srv.URL + assetPath}
					actions["verify"] = map[string]string{"href": srv.URL + verifyPath}
				}
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.git-lfs+json")
			_ = json.NewEncoder(w).Encode(map[string]any{"transfer": "basic", "objects": []any{
				map[string]any{"oid": p.OID, "size": p.Size, "actions": actions},
			}})
		case strings.HasPrefix(r.URL.Path, base+"/data/"):
			oid := strings.TrimPrefix(r.URL.Path, base+"/data/")
			if data, err := hex.DecodeString(oid); err != nil || len(data) != 32 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			dest := filepath.Join(storage, oid)
			if r.Method == http.MethodGet {
				downloads.Add(1)
				http.ServeFile(w, r, dest)
				return
			}
			if r.Method != http.MethodPut || refuse.Load() {
				w.WriteHeader(http.StatusConflict)
				return
			}
			tmp, err := os.CreateTemp(storage, "upload-")
			if err != nil {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			defer os.Remove(tmp.Name())
			hash := sha256.New()
			written, err := io.Copy(io.MultiWriter(tmp, hash), r.Body)
			closeErr := tmp.Close()
			if err != nil || closeErr != nil || written != r.ContentLength || hex.EncodeToString(hash.Sum(nil)) != oid || os.Rename(tmp.Name(), dest) != nil {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			uploads.Add(1)
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, base+"/verify/"):
			var in struct {
				OID  string
				Size int64
			}
			if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&in) != nil || r.URL.Path != base+"/verify/"+in.OID {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if data, err := hex.DecodeString(in.OID); err != nil || len(data) != 32 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			info, err := os.Stat(filepath.Join(storage, in.OID))
			if err != nil || info.Size() != in.Size {
				w.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			w.WriteHeader(http.StatusOK)
		default:
			if strings.HasSuffix(r.URL.Path, "/git-receive-pack") {
				receives.Add(1)
			}
			delegate.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(root, "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := mirrorbridge.GitHTTPSRemote{URL: srv.URL + "/large.git", AllowedOrigin: srv.URL, Branch: "main", Username: "fixture", Password: "test-only", CAFile: ca}
	peer, close, err := OpenGitEndpoint(ctx, root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer close()
	dataPath := filepath.Join(root, "source")
	f, err := os.Create(dataPath)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	const size = 66 << 20
	chunk := bytes.Repeat([]byte{0, 255, 42, 27}, 1024)
	for i := 0; i < size/len(chunk); i++ {
		if _, err := io.MultiWriter(f, hash).Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot := mirrorbridge.Snapshot{VCS: "lore", Revision: strings.Repeat("a", 64), Files: []mirrorbridge.File{
		{Path: ".gitattributes", Data: []byte("*.dat filter=lfs diff=lfs merge=lfs -text\n")},
		{Path: "large.dat", DiskPath: dataPath, Size: size, Executable: true},
	}}
	refuse.Store(true)
	if _, err := peer.Publish(ctx, "", snapshot); err == nil || receives.Load() != 0 {
		t.Fatal("Git ref was published before successful LFS upload")
	}
	refuse.Store(false)
	rev, err := peer.Publish(ctx, "", snapshot)
	if err != nil || rev == "" || uploads.Load() != 1 || receives.Load() != 1 {
		t.Fatalf("publish=%q uploads=%d receives=%d err=%v", rev, uploads.Load(), receives.Load(), err)
	}
	pointer, err := exec.CommandContext(ctx, git, "--git-dir", repo, "show", rev+":large.dat").Output()
	digest := hex.EncodeToString(hash.Sum(nil))
	if err != nil || !strings.Contains(string(pointer), "oid sha256:"+digest) || !strings.Contains(string(pointer), "size "+strconv.Itoa(size)) {
		t.Fatalf("destination does not contain the real Git LFS pointer: %s (%v)", pointer, err)
	}
	probe, release, err := OpenGitEndpoint(ctx, root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	got, err := probe.Read(ctx)
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Revision != rev || got.Files[1].ByteSize() != size || len(got.Files[1].Data) != 0 || !got.Files[1].Executable || downloads.Load() != 1 {
		t.Fatal("large payload/mode not hydrated to scratch")
	}
	a, err := snapshot.DigestContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, err := got.DigestContext(ctx)
	if err != nil || a != b {
		t.Fatal("LFS round-trip differs from original content", err)
	}
	t.Run("official_git_lfs_can_fetch_published_object", func(t *testing.T) {
		if err := exec.CommandContext(ctx, git, "lfs", "version").Run(); err != nil {
			t.Skip("stock git-lfs not installed")
		}
		clone := filepath.Join(root, "stock-git")
		// Keep both protocol credentials and a disposable Git configuration
		// scoped to this fixture; there is no production login.
		gitURL := strings.Replace(srv.URL, "https://", "https://fixture:test-only@", 1) + "/large.git"
		run := func(dir string, args ...string) {
			t.Helper()
			cmd := exec.CommandContext(ctx, git, args...)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "GIT_SSL_CAINFO="+ca, "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("stock Git LFS command: %v (%s)", err, out)
			}
		}
		run(root, "clone", "--quiet", "--branch", "main", "--", gitURL, clone)
		run(clone, "lfs", "install", "--local")
		run(clone, "lfs", "fetch", "origin", "main")
		run(clone, "lfs", "checkout")
		read, err := os.Open(filepath.Join(clone, "large.dat"))
		if err != nil {
			t.Fatal(err)
		}
		defer read.Close()
		sum := sha256.New()
		n, err := io.Copy(sum, read)
		if err != nil || n != size || hex.EncodeToString(sum.Sum(nil)) != digest {
			t.Fatalf("stock Git LFS downloaded a different object: %d bytes (%v)", n, err)
		}
	})
}
