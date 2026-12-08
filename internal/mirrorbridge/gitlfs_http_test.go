package mirrorbridge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestLFSStorageOriginsAndBasicCredentialIsolation(t *testing.T) {
	data := []byte("remote binary\x00\xff")
	sum := sha256.Sum256(data)
	p := LFSPointer{OID: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	var called atomic.Int32
	var corrupt atomic.Bool
	storage := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Storage-Token") != "ephemeral" || r.URL.Query().Get("sig") != "test" {
			t.Error("Git credential was forwarded, or scoped action headers were not honoured")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		body := data
		if corrupt.Load() {
			body = []byte("bad")
		}
		_, _ = w.Write(body)
	}))
	defer storage.Close()
	var mode atomic.Int32
	control := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, password, ok := r.BasicAuth()
		if !ok || user != "git-user" || password != "test-token" || r.URL.Path != "/test.git/info/lfs/objects/batch" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if mode.Load() == 1 {
			http.Redirect(w, r, storage.URL+"/asset?sig=test", http.StatusTemporaryRedirect)
			return
		}
		verify := map[string]any{"oid": p.OID, "size": p.Size, "actions": map[string]any{
			"download": map[string]any{"href": storage.URL + "/asset?sig=test", "header": map[string]string{"X-Storage-Token": "ephemeral"}},
		}}
		_ = json.NewEncoder(w).Encode(map[string]any{"objects": []any{verify}})
	}))
	defer control.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	pems := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: control.Certificate().Raw}),
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: storage.Certificate().Raw})...)
	if err := os.WriteFile(ca, pems, 0600); err != nil {
		t.Fatal(err)
	}
	r := GitHTTPSRemote{URL: control.URL + "/test.git", AllowedOrigin: control.URL, Username: "git-user", Password: "test-token", CAFile: ca}
	ep := gitEndpoint{url: r.URL, ref: "refs/heads/main"}
	client, err := newLFSHTTP(r, ep)
	if err != nil {
		t.Fatal(err)
	}
	defer client.close()
	if err := client.download(context.Background(), p, io.Discard); !errors.Is(err, ErrLFSOrigin) || called.Load() != 0 {
		t.Fatal(err, called.Load())
	}
	r.LFSAllowedOrigins = []string{storage.URL}
	client, err = newLFSHTTP(r, ep)
	if err != nil {
		t.Fatal(err)
	}
	defer client.close()
	if err := client.download(context.Background(), p, io.Discard); err != nil || called.Load() != 1 {
		t.Fatal(err, called.Load())
	}
	corrupt.Store(true)
	if err := client.download(context.Background(), p, io.Discard); !errors.Is(err, ErrLFSIntegrity) {
		t.Fatal(err)
	}
	mode.Store(1)
	if err := client.download(context.Background(), p, io.Discard); !errors.Is(err, ErrLFSRemote) || called.Load() != 2 {
		t.Fatal(err, called.Load())
	}
}
