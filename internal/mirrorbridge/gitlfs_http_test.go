package mirrorbridge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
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

type lfsRoundTripFunc func(*http.Request) (*http.Response, error)

func (f lfsRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHostedProviderLFSDefaultsAreBoundToExactGitBatchOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, gitURL, batch, storage string
		allowed                      bool
	}{
		{"github download", "https://github.com", "", "https://github-cloud.githubusercontent.com", true},
		{"github storage", "https://github.com", "", "https://github-cloud.s3.amazonaws.com", true},
		{"bitbucket media", "https://bitbucket.org", "", "https://media-api.atlassian.io", true},
		{"ordinary same-origin", "https://gitlab.com", "", "https://gitlab.com", true},
		{"unrelated Git host", "https://git.example.test", "", "https://github-cloud.githubusercontent.com", false},
		{"nonstandard Git port", "https://github.com:8443", "", "https://github-cloud.githubusercontent.com", false},
		{"custom batch endpoint", "https://github.com", "https://github.com/custom-lfs", "https://github-cloud.githubusercontent.com", false},
		{"unrelated storage", "https://github.com", "", "https://other-bucket.s3.amazonaws.com", false},
		{"provider isolation", "https://bitbucket.org", "", "https://github-cloud.githubusercontent.com", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			remote := GitHTTPSRemote{Username: "test-user", Password: "test-token", LFSURL: tc.batch, GuardOutbound: true}
			client, err := newLFSHTTP(remote, gitEndpoint{url: tc.gitURL + "/owner/repo.git", ref: "refs/heads/main"})
			if err != nil {
				t.Fatal(err)
			}
			defer client.close()
			data := "verified LFS object bytes"
			sum := sha256.Sum256([]byte(data))
			p := LFSPointer{OID: hex.EncodeToString(sum[:]), Size: int64(len(data))}
			objectsFetched := 0
			client.client.Transport = lfsRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				var body string
				switch req.Method {
				case http.MethodPost:
					if user, token, ok := req.BasicAuth(); !ok || user != "test-user" || token != "test-token" {
						t.Fatal("Git credentials did not reach the Git Batch endpoint")
					}
					reply := map[string]any{"objects": []any{map[string]any{
						"oid": p.OID, "size": p.Size, "actions": map[string]any{"download": map[string]any{
							"href": tc.storage + "/object?fixture-signature=test",
						}},
					}}}
					raw, _ := json.Marshal(reply)
					body = string(raw)
				case http.MethodGet:
					objectsFetched++
					if req.Header.Get("Authorization") != "" || req.URL.Query().Get("fixture-signature") != "test" {
						t.Fatal("Git credentials reached object storage, or signed query was lost")
					}
					body = data
				default:
					t.Fatalf("unexpected LFS request: %s", req.Method)
				}
				return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			var downloaded bytes.Buffer
			err = client.download(t.Context(), p, &downloaded)
			if tc.allowed {
				if err != nil || objectsFetched != 1 || downloaded.String() != data {
					t.Fatalf("failed to fetch verified object: %v, %d object requests", err, objectsFetched)
				}
			} else if !errors.Is(err, ErrLFSOrigin) || objectsFetched != 0 {
				t.Fatalf("an unapproved storage action was not blocked: %v, %d object requests", err, objectsFetched)
			}
		})
	}
}

func TestLFSReportsDNSWithoutLeakingResolverError(t *testing.T) {
	for _, failure := range []error{ErrGitDNS, &net.DNSError{Name: "private-resolver-detail.test", Err: "resolver fixture"}} {
		tr := &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, failure
		}}
		h := lfsHTTP{client: &http.Client{Transport: tr}}
		t.Cleanup(h.close)
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "https://storage.example.test/file?signature=fixture", nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.do(req); err != ErrLFSDNS {
			t.Fatalf("wrong or unsafe LFS diagnostic: %v", err)
		}
	}
}

func TestLFSOriginDiagnosticsIdentifyPhaseWithoutLeakingActionURL(t *testing.T) {
	const data = "verified fixture"
	sum := sha256.Sum256([]byte(data))
	p := LFSPointer{OID: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	ep := gitEndpoint{url: "https://git.example.test/repo.git", ref: "refs/heads/main"}
	if _, err := newLFSHTTP(GitHTTPSRemote{LFSURL: "https://unlisted.example.test/batch?secret=value"}, ep); !errors.Is(err, LFSEndpointOrigin) || !errors.Is(err, ErrLFSOrigin) {
		t.Fatalf("endpoint rejection was not categorized: %v", err)
	}
	for _, tc := range []struct {
		operation string
		expected  LFSOriginPhase
		puts      int
	}{
		{"download", LFSDownloadOrigin, 0},
		{"upload", LFSUploadOrigin, 0},
		{"verify", LFSVerifyOrigin, 1},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			h, err := newLFSHTTP(GitHTTPSRemote{}, ep)
			if err != nil {
				t.Fatal(err)
			}
			defer h.close()
			puts := 0
			h.client.Transport = lfsRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				body := ""
				switch {
				case strings.HasSuffix(req.URL.Path, "/objects/batch"):
					actions := map[string]lfsAction{
						tc.operation: {Href: "https://unlisted.example.test/object?signature=private-fixture"},
					}
					if tc.operation == "verify" {
						actions["upload"] = lfsAction{Href: "https://git.example.test/approved-object"}
					}
					reply := map[string]any{"objects": []lfsObject{{OID: p.OID, Size: &p.Size, Actions: actions}}}
					raw, err := json.Marshal(reply)
					if err != nil {
						t.Fatal(err)
					}
					body = string(raw)
				case req.Method == http.MethodPut && req.URL.Host == "git.example.test":
					puts++
					if _, err := io.Copy(io.Discard, req.Body); err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatal("request to unapproved object origin was attempted")
				}
				return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			if tc.operation == "download" {
				err = h.download(t.Context(), p, io.Discard)
			} else {
				err = h.upload(t.Context(), p, File{Data: []byte(data)})
			}
			if !errors.Is(err, tc.expected) || !errors.Is(err, ErrLFSOrigin) || err.Error() != ErrLFSOrigin.Error() || puts != tc.puts {
				t.Fatalf("unexpected diagnostic or writes: %v, %d writes", err, puts)
			}
		})
	}
}

func TestGitHubLFSVerificationOnlyForTheUploadedObject(t *testing.T) {
	const data = "README image bytes"
	sum := sha256.Sum256([]byte(data))
	p := LFSPointer{OID: hex.EncodeToString(sum[:]), Size: int64(len(data))}
	const verifyOrigin = "https://lfs.github.com"
	expectedPath := "/Open-VCS/SourceLab/objects/" + p.OID + "/verify"
	for _, tc := range []struct {
		name, endpoint, storage, verify, authorization string
		want                                           bool
	}{
		{"GitHub signed verification", "https://github.com/Open-VCS/SourceLab.git", "https://github-cloud.s3.amazonaws.com/object", verifyOrigin + expectedPath, "RemoteAuth fixture", true},
		{"no signed action credential", "https://github.com/Open-VCS/SourceLab.git", "https://github-cloud.s3.amazonaws.com/object", verifyOrigin + expectedPath, "", false},
		{"different repository", "https://github.com/Open-VCS/SourceLab.git", "https://github-cloud.s3.amazonaws.com/object", verifyOrigin + strings.Replace(expectedPath, "SourceLab", "other", 1), "RemoteAuth fixture", false},
		{"different object", "https://github.com/Open-VCS/SourceLab.git", "https://github-cloud.s3.amazonaws.com/object", verifyOrigin + strings.Replace(expectedPath, p.OID, strings.Repeat("a", 64), 1), "RemoteAuth fixture", false},
		{"unrelated Git host", "https://git.example.test/Open-VCS/SourceLab.git", "https://git.example.test/object", verifyOrigin + expectedPath, "RemoteAuth fixture", false},
		{"verification hostname used for upload", "https://github.com/Open-VCS/SourceLab.git", verifyOrigin + expectedPath, verifyOrigin + expectedPath, "RemoteAuth fixture", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, err := newLFSHTTP(GitHTTPSRemote{Username: "git-user", Password: "git-secret"}, gitEndpoint{url: tc.endpoint})
			if err != nil {
				t.Fatal(err)
			}
			defer h.close()
			verifies := 0
			h.client.Transport = lfsRoundTripFunc(func(req *http.Request) (*http.Response, error) {
				response := ""
				switch {
				case req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/objects/batch"):
					if user, pass, ok := req.BasicAuth(); !ok || user != "git-user" || pass != "git-secret" {
						t.Fatal("missing Git Batch authentication")
					}
					reply := map[string]any{"objects": []lfsObject{{OID: p.OID, Size: &p.Size, Actions: map[string]lfsAction{
						"upload": {Href: tc.storage},
						"verify": {Href: tc.verify, Header: map[string]string{"authorization": tc.authorization}},
					}}}}
					raw, err := json.Marshal(reply)
					if err != nil {
						t.Fatal(err)
					}
					response = string(raw)
				case req.Method == http.MethodPut && req.URL.Host != "lfs.github.com":
					if _, err := io.Copy(io.Discard, req.Body); err != nil {
						t.Fatal(err)
					}
				case req.Method == http.MethodPost && req.URL.Host == "lfs.github.com":
					verifies++
					if req.Header.Get("Authorization") != "RemoteAuth fixture" {
						t.Fatal("Git Basic leaked or action authentication was absent")
					}
					var data map[string]any
					if err := json.NewDecoder(req.Body).Decode(&data); err != nil || data["oid"] != p.OID {
						t.Fatalf("unexpected verification payload: %v", err)
					}
				default:
					t.Fatal("unexpected LFS object request")
				}
				return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(response)), Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
			})
			err = h.upload(t.Context(), p, File{Data: []byte(data)})
			if tc.want && (err != nil || verifies != 1) {
				t.Fatalf("signed GitHub verification failed: %v, %d request(s)", err, verifies)
			}
			if !tc.want && (!errors.Is(err, ErrLFSOrigin) || verifies != 0) {
				t.Fatalf("unapproved verification or upload not blocked: %v, %d request(s)", err, verifies)
			}
		})
	}
}
