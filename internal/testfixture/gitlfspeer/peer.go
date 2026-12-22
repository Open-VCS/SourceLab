// Package gitlfspeer provides a disposable real git-http-backend and a minimal
// in-memory LFS Batch endpoint for integration tests. It binds only loopback.
package gitlfspeer

import (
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
	"strings"
	"sync"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
)

type Peer struct {
	Git, Root, Bare, SecretFile string
	Remote                      mirrorbridge.GitHTTPSRemote
	Objects                     *sync.Map
}

func Start(t *testing.T) Peer {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal("Git is required for the isolated Git/LFS peer")
	}
	ctx := t.Context()
	root := t.TempDir()
	bare := filepath.Join(root, "mirror.git")
	if err := os.Mkdir(bare, 0700); err != nil {
		t.Fatal(err)
	}
	if err := mirrorbridge.InitGitWorkspace(ctx, bare); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, git, "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Fatal(err)
	}
	delegate := &cgi.Handler{Path: backend, Root: "/", Dir: root, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.receivepack", "GIT_CONFIG_VALUE_0=true"}}
	var srv *httptest.Server
	var objects sync.Map
	const lfsPrefix = "/mirror.git/info/lfs"

	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, token, ok := r.BasicAuth()
		if !ok || user != "mirror" || token != "disposable-test-credential" {
			w.Header().Set("WWW-Authenticate", `Basic realm="mirror fixture"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == lfsPrefix+"/objects/batch" {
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
			_, exists := objects.Load(p.OID)
			actions := map[string]any{}
			switch in.Operation {
			case "download":
				if !exists {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				actions["download"] = map[string]string{"href": srv.URL + lfsPrefix + "/data/" + p.OID}
			case "upload":
				if !exists {
					actions["upload"] = map[string]string{"href": srv.URL + lfsPrefix + "/data/" + p.OID}
				}
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"objects": []any{
				map[string]any{"oid": p.OID, "size": p.Size, "actions": actions},
			}})
			return
		}
		if oid, ok := strings.CutPrefix(r.URL.Path, lfsPrefix+"/data/"); ok {
			if r.Method == http.MethodPut {
				data, err := io.ReadAll(io.LimitReader(r.Body, 65536)) // fixture only; tiny text objects
				sum := sha256.Sum256(data)
				if err != nil || hex.EncodeToString(sum[:]) != oid {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				objects.Store(oid, data)
				return
			}
			data, ok := objects.Load(oid)
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data.([]byte))
			return
		}

		delegate.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(root, "trusted.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := mirrorbridge.GitHTTPSRemote{URL: srv.URL + "/mirror.git", AllowedOrigin: srv.URL, Branch: "main", Username: "mirror", Password: "disposable-test-credential", CAFile: ca}
	secretPath := filepath.Join(root, "git.token")
	if err := os.WriteFile(secretPath, []byte(cfg.Password), 0600); err != nil {
		t.Fatal(err)
	}
	return Peer{Git: git, Root: root, Bare: bare, SecretFile: secretPath, Remote: cfg, Objects: &objects}
}
