//go:build linux

package packageblob

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestS3WireContractAndFailureRedaction(t *testing.T) {
	payload := []byte("bin\x00ary package data")
	hash := sha256.Sum256(payload)
	digest := hex.EncodeToString(hash[:])
	checksum := base64.StdEncoding.EncodeToString(hash[:])
	id := uuid.NewString()
	var mu sync.Mutex
	var secureObject bool
	var damaged, backendFailure bool
	local := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(req.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=fixture-access/") ||
			req.Header.Get("X-Amz-Security-Token") != "fixture-session" {
			t.Error("missing scoped explicit SigV4 configuration")
		}
		if req.URL.Path == "/fixture-bucket" && req.URL.Query().Get("prefix") == "forge/private/" {
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>`)
			return
		}
		if req.URL.Path != "/fixture-bucket/forge/private/"+id {
			t.Errorf("unexpected package route %q", req.URL.Path)
			http.Error(w, "not found", 404)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		if backendFailure {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<Error><Code>AccessDenied</Code><Message>fixture-secret and https://provider.invalid/private</Message></Error>`)
			return
		}
		switch req.Method {
		case http.MethodPut:
			if secureObject {
				w.WriteHeader(http.StatusPreconditionFailed)
				fmt.Fprint(w, `<Error><Code>PreconditionFailed</Code></Error>`)
				return
			}
			wantHeaders := map[string]string{"If-None-Match": "*", "X-Amz-Checksum-Sha256": checksum, "X-Amz-Meta-VersionLab-Sha256": digest}
			for key, want := range wantHeaders {
				if req.Header.Get(key) != want {
					t.Errorf("%s missing for immutable checked write", key)
				}
			}
			if req.Header.Get("X-Amz-Acl") != "" || req.ContentLength != int64(len(payload)) {
				t.Error("unexpected upload ACL or size")
			}
			actual, err := io.ReadAll(req.Body)
			if err != nil || !bytes.Equal(actual, payload) {
				t.Errorf("wrong wire payload: %v", err)
			}
			secureObject = true
			w.WriteHeader(http.StatusOK)
		case http.MethodHead, http.MethodGet:
			w.Header().Set("X-Amz-Meta-VersionLab-Sha256", digest)
			w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
			if req.Method == http.MethodHead {
				return
			}
			if damaged {
				_, _ = w.Write(bytes.Repeat([]byte("X"), len(payload)))
			} else {
				_, _ = w.Write(payload)
			}
		default:
			t.Errorf("unexpected method %q", req.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	defer local.Close()
	cfg := S3Config{Bucket: "fixture-bucket", Region: "us-east-1", Endpoint: local.URL, Prefix: "forge/private",
		AccessKey: "fixture-access", SecretKey: "fixture-secret", SessionToken: "fixture-session", PathStyle: true}
	remote, err := newS3(cfg, local.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	spool, err := Open(filepath.Join(t.TempDir(), "spool"))
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	stage, err := spool.Stage(t.Context(), bytes.NewReader(payload), int64(len(payload)))
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	if err := remote.Publish(t.Context(), stage, id); err != nil {
		t.Fatal(err)
	}
	if err := remote.Publish(t.Context(), stage, id); !errors.Is(err, ErrExists) {
		t.Fatalf("immutable write result: %v", err)
	}
	file, err := remote.OpenVerified(t.Context(), spool, id, stage.Size, stage.SHA256)
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	file.Close()
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("verified wire payload: %v", err)
	}
	mu.Lock()
	damaged = true
	mu.Unlock()
	if file, err := remote.OpenVerified(t.Context(), spool, id, stage.Size, stage.SHA256); file != nil || !errors.Is(err, ErrCorrupt) {
		t.Fatalf("accepted object with valid metadata but bad bytes: %v", err)
	}
	mu.Lock()
	backendFailure = true
	mu.Unlock()
	if _, err := remote.OpenVerified(t.Context(), spool, id, stage.Size, stage.SHA256); err == nil || strings.Contains(err.Error(), "fixture-secret") || strings.Contains(err.Error(), "provider.invalid") {
		t.Fatalf("provider reply escaped or was not rejected: %v", err)
	}
}
