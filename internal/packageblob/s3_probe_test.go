package packageblob

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestS3ProbeChecksActualProviderBehavior(t *testing.T) {
	for _, tc := range []struct{ behavior, want string }{
		{"compatible", ""},
		{"ignores precondition", "create-only condition"},
		{"ignores checksum", "incorrect SHA-256"},
		{"rejects checksum feature", "required checksummed"},
		{"corrupt readback", "original package S3 probe bytes"},
		{"cleanup denied", "could not confirm cleanup"},
	} {
		t.Run(tc.behavior, func(t *testing.T) {
			type stored struct {
				bytes  []byte
				digest string
			}
			var mu sync.Mutex
			objects := map[string]stored{"unrelated": {bytes: []byte("keep")}}
			var nonce string
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				w.Header().Set("Content-Type", "application/xml")
				s3err := func(status int, code string) {
					w.WriteHeader(status)
					_, _ = fmt.Fprintf(w, "<Error><Code>%s</Code><Message>hidden-test-detail</Message></Error>", code)
				}
				if r.URL.Path == "/bucket" && r.URL.Query().Get("prefix") == "source/packages/" {
					_, _ = io.WriteString(w, "<ListBucketResult><IsTruncated>false</IsTruncated></ListBucketResult>")
					return
				}
				p, valid := strings.CutPrefix(r.URL.Path, "/bucket/source/packages/_probe/")
				prefix, key, joined := strings.Cut(p, "/")
				if !valid || !joined || len(prefix) != 36 || (key != "create-only" && key != "bad-checksum") {
					t.Errorf("probe escaped disposable namespace: %s", r.URL.Path)
					s3err(403, "AccessDenied")
					return
				}
				if nonce == "" {
					nonce = prefix
				}
				if nonce != prefix {
					t.Error("probe namespace changed")
				}
				current, exists := objects[key]
				switch r.Method {
				case http.MethodPut:
					if r.Header.Get("If-None-Match") != "*" {
						t.Error("write lacks create-only guard")
					}
					if tc.behavior == "rejects checksum feature" {
						s3err(400, "NotImplemented")
						return
					}
					data, err := io.ReadAll(r.Body)
					if err != nil {
						t.Error(err)
						return
					}
					sum := sha256.Sum256(data)
					if tc.behavior != "ignores checksum" && r.Header.Get("X-Amz-Checksum-Sha256") != base64.StdEncoding.EncodeToString(sum[:]) {
						s3err(400, "BadDigest")
						return
					}
					if exists && tc.behavior != "ignores precondition" {
						s3err(412, "PreconditionFailed")
						return
					}
					objects[key] = stored{data, r.Header.Get("X-Amz-Meta-Sourcelab-Sha256")}
					w.Header().Set("X-Amz-Version-Id", "test-version")
					w.WriteHeader(http.StatusOK)
				case http.MethodGet, http.MethodHead:
					if !exists {
						s3err(404, "NoSuchKey")
						return
					}
					w.Header().Set("Content-Length", fmt.Sprint(len(current.bytes)))
					w.Header().Set("X-Amz-Meta-Sourcelab-Sha256", current.digest)
					if r.Method == http.MethodGet {
						data := current.bytes
						if tc.behavior == "corrupt readback" {
							data = make([]byte, len(data))
						}
						_, _ = w.Write(data)
					}
				case http.MethodDelete:
					if tc.behavior == "cleanup denied" {
						s3err(403, "AccessDenied")
						return
					}
					if exists && r.URL.Query().Get("versionId") != "test-version" {
						t.Error("cleanup omitted the returned version identity")
					}
					delete(objects, key)
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected request %s", r.Method)
				}
			}))
			defer server.Close()
			store, err := newS3(S3Config{Bucket: "bucket", Region: "us-west-004", Endpoint: server.URL, Prefix: "source/packages",
				AccessKey: "test-access", SecretKey: "test-secret", PathStyle: true}, server.Client())
			if err != nil {
				t.Fatal(err)
			}
			err = store.ProbeCapabilities(t.Context())
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if err != nil && strings.Contains(err.Error(), "hidden-test-detail") {
				t.Fatal("raw upstream error escaped")
			}
			mu.Lock()
			defer mu.Unlock()
			if string(objects["unrelated"].bytes) != "keep" || (tc.behavior != "cleanup denied" && len(objects) != 1) {
				t.Fatalf("unexpected object state: %v", objects)
			}
		})
	}
}
