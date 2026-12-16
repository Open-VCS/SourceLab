package repoapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// argValue returns the value following name in args, or an empty string.
func argValue(args []string, name string) string {
	for i, arg := range args {
		if arg == name && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

const (
	latestRevision = "cafebabe1234"
	olderRevision  = "deadbeef9999"
)

// revisionFake serves history and file content keyed by path and revision.
// Content is written to the --output path exactly as the official CLI does.
type revisionFake struct {
	fakeCLI
	byPath    map[string]map[string][]byte
	latest    string
	histCalls int
	fileCalls []string
}

func (f *revisionFake) Run(_ context.Context, _ string, _ bool, args ...string) (string, error) {
	joined := strings.Join(args, " ")
	switch {
	case strings.Contains(joined, "repository dump"):
		lines := make([]string, 0, len(f.byPath)+1)
		for name := range f.byPath {
			lines = append(lines, fmt.Sprintf(
				`{"tagName":"repositoryStateDumpNode","data":{"name":%q,"mode":0,"flags":89,"typeData":"addr abc"}}`,
				name,
			))
		}
		lines = append(lines, `{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`)
		return strings.Join(lines, "\n"), nil
	case strings.Contains(joined, "history"):
		f.histCalls++
		return strings.Join([]string{
			`{"tagName":"revisionHistoryEntry","data":{"revision":"` + f.latest + `","revisionNumber":7}}`,
			`{"tagName":"metadata","data":{"key":"message","value":{"tagName":"string","data":"latest commit"}}}`,
			`{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`,
		}, "\n"), nil
	case strings.Contains(joined, "file write"):
		filePath := argValue(args, "--path")
		revision := argValue(args, "--revision")
		output := argValue(args, "--output")
		if output == "" {
			return "", errors.New("missing --output")
		}
		f.fileCalls = append(f.fileCalls, filePath+"@"+revision)
		if revision == "" {
			revision = f.latest
		}
		content, ok := f.byPath[filePath][revision]
		if !ok {
			return "", errors.New("unknown file revision")
		}
		if err := os.WriteFile(output, content, 0o600); err != nil {
			return "", err
		}
		return `{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`, nil
	case strings.Contains(joined, "diff"):
		return `{"tagName":"complete","data":{"status":0,"error":{"errorCode":0,"message":""}}}`, nil
	default:
		return "", errors.New("unexpected lore args: " + joined)
	}
}

func newBrowseFixture(t *testing.T, visibility string, files map[string]map[string][]byte) (*revisionFake, string, string, *http.ServeMux) {
	t.Helper()
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertActiveRepository(t, db, seed, visibility)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &revisionFake{byPath: files, latest: latestRevision}
	mux := newTestMux(t, db, fake, root)
	return fake, seed.OwnerID, repoID, mux
}

func TestFileViewResolvesRevisionAndSupportsHistory(t *testing.T) {
	latest := []byte("package main\n\nfunc main() {}\n")
	older := []byte("old contents\n")
	fake, owner, repoID, mux := newBrowseFixture(t, "public", map[string]map[string][]byte{
		"main.go": {latestRevision: latest, olderRevision: older},
	})

	// Omitting a revision resolves the latest immutable hash.
	rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/file?path=main.go", owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("file status = %d, body = %s", rec.Code, rec.Body)
	}
	file := decode[fileResponse](t, rec)
	if file.Revision != latestRevision {
		t.Fatalf("revision = %q, want %q", file.Revision, latestRevision)
	}
	if file.Content != string(latest) || file.Size != int64(len(latest)) || file.Truncated {
		t.Fatalf("file = %+v", file)
	}
	if file.MIME != "text/plain; charset=utf-8" {
		t.Fatalf("mime = %q", file.MIME)
	}
	if len(fake.fileCalls) == 0 || fake.fileCalls[0] != "main.go@"+latestRevision {
		t.Fatalf("file calls = %v", fake.fileCalls)
	}

	// An explicit historical revision stays readable after later pushes.
	rec = request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/file?path=main.go&revision="+olderRevision, owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("historical file status = %d, body = %s", rec.Code, rec.Body)
	}
	historical := decode[fileResponse](t, rec)
	if historical.Content != string(older) || historical.Revision != olderRevision {
		t.Fatalf("historical file = %+v", historical)
	}
	if fake.histCalls != 1 {
		t.Fatalf("history should only be resolved when no revision is given, calls = %d", fake.histCalls)
	}

	// An invalid revision is ignored rather than forwarded to Lore.
	rec = request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/file?path=main.go&revision=not-a-hash", owner, nil)
	invalid := decode[fileResponse](t, rec)
	if invalid.Revision != latestRevision || invalid.Content != string(latest) {
		t.Fatalf("invalid revision fallback = %+v", invalid)
	}
}

func TestFileViewHandlesBinaryEmptyAndLargeFiles(t *testing.T) {
	binary := append([]byte{0x89, 'P', 'N', 'G', 0x00, 0x1a}, []byte("payload")...)
	large := []byte(strings.Repeat("a", maxFilePreviewBytes+4096))

	_, owner, repoID, mux := newBrowseFixture(t, "public", map[string]map[string][]byte{
		"logo.png":  {latestRevision: binary},
		"data.bin":  {latestRevision: []byte{0x00, 0x01, 0x02}},
		"empty.txt": {latestRevision: []byte{}},
		"large.txt": {latestRevision: large},
	})

	t.Run("binary image", func(t *testing.T) {
		file := decode[fileResponse](t, request(t, mux, http.MethodGet,
			"/api/v1/repos/"+repoID+"/file?path=logo.png", owner, nil))
		if !file.IsBinary || file.Content != "[binary file]" {
			t.Fatalf("binary image = %+v", file)
		}
		if file.MIME != "image/png" || file.Size != int64(len(binary)) {
			t.Fatalf("binary image metadata = %+v", file)
		}
	})

	t.Run("non-previewable binary", func(t *testing.T) {
		file := decode[fileResponse](t, request(t, mux, http.MethodGet,
			"/api/v1/repos/"+repoID+"/file?path=data.bin", owner, nil))
		if !file.IsBinary || file.MIME != "application/octet-stream" {
			t.Fatalf("binary file = %+v", file)
		}
	})

	t.Run("empty", func(t *testing.T) {
		file := decode[fileResponse](t, request(t, mux, http.MethodGet,
			"/api/v1/repos/"+repoID+"/file?path=empty.txt", owner, nil))
		if file.IsBinary || file.Content != "" || file.Size != 0 || file.Truncated {
			t.Fatalf("empty file = %+v", file)
		}
	})

	t.Run("large", func(t *testing.T) {
		file := decode[fileResponse](t, request(t, mux, http.MethodGet,
			"/api/v1/repos/"+repoID+"/file?path=large.txt", owner, nil))
		if !file.Truncated || file.Size != int64(len(large)) {
			t.Fatalf("large file metadata = %+v", file)
		}
		// The preview is bounded: 1 MiB of content plus the truncation marker.
		if len(file.Content) > maxFilePreviewBytes+64 {
			t.Fatalf("preview length = %d, want bounded", len(file.Content))
		}
		if !strings.HasSuffix(file.Content, "[truncated at 1 MiB]") {
			t.Fatalf("preview missing truncation marker: %q", file.Content[len(file.Content)-40:])
		}
	})
}

func TestRawFileStreamsSafeContent(t *testing.T) {
	text := []byte("<script>alert(1)</script>\n")
	image := append([]byte{0x89, 'P', 'N', 'G', 0x00}, []byte("body")...)
	binary := []byte{0x00, 0x01, 0x02, 0x03}
	large := []byte(strings.Repeat("line\n", (maxFilePreviewBytes/5)+1000))
	_, owner, repoID, mux := newBrowseFixture(t, "public", map[string]map[string][]byte{
		"index.html": {latestRevision: text},
		"logo.png":   {latestRevision: image},
		"data.bin":   {latestRevision: binary},
		"large.txt":  {latestRevision: large},
	})

	assertHeaders := func(t *testing.T, rec *httptest.ResponseRecorder, contentType, disposition string) {
		t.Helper()
		if got := rec.Header().Get("Content-Type"); got != contentType {
			t.Fatalf("content type = %q, want %q", got, contentType)
		}
		if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
			t.Fatalf("nosniff = %q", got)
		}
		if got := rec.Header().Get("Content-Disposition"); !strings.HasPrefix(got, disposition) {
			t.Fatalf("disposition = %q, want prefix %q", got, disposition)
		}
	}

	t.Run("text is inline and never markup", func(t *testing.T) {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/raw?path=index.html", owner, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("raw text = %d, body = %s", rec.Code, rec.Body)
		}
		assertHeaders(t, rec, "text/plain; charset=utf-8", "inline")
		if rec.Body.String() != string(text) {
			t.Fatalf("raw text body = %q", rec.Body.String())
		}
	})

	t.Run("explicit download", func(t *testing.T) {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/raw?path=index.html&download=1", owner, nil)
		assertHeaders(t, rec, "text/plain; charset=utf-8", "attachment")
		if !strings.Contains(rec.Header().Get("Content-Disposition"), "filename=index.html") {
			t.Fatalf("download filename = %q", rec.Header().Get("Content-Disposition"))
		}
	})

	t.Run("image preview", func(t *testing.T) {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/raw?path=logo.png", owner, nil)
		assertHeaders(t, rec, "image/png", "inline")
		if rec.Body.String() != string(image) {
			t.Fatalf("raw image body mismatch")
		}
	})

	t.Run("opaque binary is an attachment", func(t *testing.T) {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/raw?path=data.bin", owner, nil)
		assertHeaders(t, rec, "application/octet-stream", "attachment")
		if rec.Body.String() != string(binary) {
			t.Fatalf("raw binary body mismatch")
		}
	})

	t.Run("large raw is complete", func(t *testing.T) {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/raw?path=large.txt", owner, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("raw large = %d, body = %s", rec.Code, rec.Body)
		}
		if rec.Body.Len() != len(large) {
			t.Fatalf("raw large length = %d, want %d", rec.Body.Len(), len(large))
		}
		if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(large)) {
			t.Fatalf("content length = %q", got)
		}
	})
}

func TestRawFileSupportsHistoricalRevisions(t *testing.T) {
	_, owner, repoID, mux := newBrowseFixture(t, "public", map[string]map[string][]byte{
		"notes.txt": {latestRevision: []byte("new\n"), olderRevision: []byte("old\n")},
	})
	rec := request(t, mux, http.MethodGet,
		"/api/v1/repos/"+repoID+"/raw?path=notes.txt&revision="+olderRevision, owner, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("historical raw = %d, body = %s", rec.Code, rec.Body)
	}
	if rec.Body.String() != "old\n" {
		t.Fatalf("historical raw body = %q", rec.Body.String())
	}
}

func TestFileEndpointsEnforceReadPermissions(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertActiveRepository(t, db, seed, "private")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &revisionFake{byPath: map[string]map[string][]byte{
		"secret.txt": {latestRevision: []byte("classified\n")},
	}, latest: latestRevision}
	mux := newTestMux(t, db, fake, root)

	for _, endpoint := range []string{"/file?path=secret.txt", "/raw?path=secret.txt"} {
		if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, "", nil); rec.Code != http.StatusNotFound {
			t.Fatalf("anonymous %s = %d", endpoint, rec.Code)
		}
		if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
			t.Fatalf("outsider %s = %d", endpoint, rec.Code)
		}
		if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, seed.OwnerID, nil); rec.Code != http.StatusOK {
			t.Fatalf("owner %s = %d", endpoint, rec.Code)
		}
	}
}

func TestPublicRepositoryBrowsingAllowsAnonymous(t *testing.T) {
	_, _, repoID, mux := newBrowseFixture(t, "public", map[string]map[string][]byte{
		"README.md": {latestRevision: []byte("# Public\n")},
		"main.go":   {latestRevision: []byte("package main\n")},
	})

	endpoints := []string{
		"/tree",
		"/file?path=main.go",
		"/raw?path=README.md",
		"/history",
		"/readme",
		"/compare?base=" + olderRevision + "&head=" + latestRevision,
	}
	for _, endpoint := range endpoints {
		rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("anonymous public %s = %d: %s", endpoint, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
			t.Fatalf("public %s Cache-Control = %q", endpoint, got)
		}
	}
}

func TestPrivateRepositoryBrowsingRequiresReadAccess(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, storageID := insertActiveRepository(t, db, seed, "private")
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, storageID), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := &revisionFake{
		byPath: map[string]map[string][]byte{
			"README.md": {latestRevision: []byte("# Private\n")},
			"main.go":   {latestRevision: []byte("package main\n")},
		},
		latest: latestRevision,
	}
	mux := newTestMux(t, db, fake, root)

	endpoints := []string{
		"/tree",
		"/file?path=main.go",
		"/raw?path=README.md",
		"/history",
		"/readme",
		"/compare?base=" + olderRevision + "&head=" + latestRevision,
	}
	for _, endpoint := range endpoints {
		t.Run(endpoint, func(t *testing.T) {
			if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, "", nil); rec.Code != http.StatusNotFound {
				t.Fatalf("anonymous %s = %d", endpoint, rec.Code)
			}
			if rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
				t.Fatalf("outsider %s = %d", endpoint, rec.Code)
			}
			rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+endpoint, seed.OwnerID, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("owner %s = %d: %s", endpoint, rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("Cache-Control"); got != "private, no-store" {
				t.Fatalf("owner %s Cache-Control = %q", endpoint, got)
			}
		})
	}
}

func TestBrowseTreeFullPinReadsWithoutWorkspaceSync(t *testing.T) {
	pin := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, revision, firstLocalRevision, remoteRevision string
		miss                                               bool
		steps                                              []string
		status                                             int
	}{
		{"exact hit", pin, pin, pin, false, []string{"offline"}, http.StatusOK},
		{"exact uppercase hit", strings.ToUpper(pin), pin, pin, false, []string{"offline"}, http.StatusOK},
		{"mismatched local pin", pin, strings.Repeat("b", 64), pin, false, []string{"offline", "remote"}, http.StatusOK},
		{"missing local proof", pin, "", pin, false, []string{"offline", "remote"}, http.StatusOK},
		{"cold pin", pin, "", pin, true, []string{"offline", "remote"}, http.StatusOK},
		{"unverified remote pin", pin, "", strings.Repeat("b", 64), true, []string{"offline", "remote"}, http.StatusInternalServerError},
		{"missing remote end", pin, "", "", true, []string{"offline", "remote"}, http.StatusInternalServerError},
		{"ambiguous prefix", pin[:8], pin, pin, false, []string{"sync", "offline"}, http.StatusOK},
		{"moving tip", "", pin, pin, false, []string{"sync", "offline"}, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			seed := seedBase(t, db)
			repoID, storageID := insertActiveRepository(t, db, seed, "private")
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, storageID), 0o700); err != nil {
				t.Fatal(err)
			}
			var steps []string
			fake := &fakeCLI{run: func(_ context.Context, _ string, offline bool, args []string) (string, error) {
				if strings.Contains(strings.Join(args, " "), "--cache sync") {
					steps = append(steps, "sync")
					return "", nil
				}
				selected := tc.remoteRevision
				if offline {
					steps = append(steps, "offline")
					if tc.miss {
						return "", errors.New("missing local revision")
					}
					selected = tc.firstLocalRevision
				} else {
					steps = append(steps, "remote")
					if got := argValue(args, "--access-token"); got != "caller-token" {
						t.Errorf("native fallback token = %q", got)
					}
					if !slices.Contains(args, "--remote") {
						t.Error("exact revision fallback did not select the remote read source")
					}
				}
				begin := fmt.Sprintf(`{"tagName":"repositoryDumpBegin","data":{"revision":%q}}`, selected)
				if selected == "" {
					return begin, nil // A successful process without a completed dump is not proof.
				}
				return begin + "\n" + `{"tagName":"repositoryDumpEnd","data":{}}`, nil
			}}
			mux := http.NewServeMux()
			RegisterWithOptions(mux, db, testUserID, fake, Options{Root: root, RemoteBaseURL: "lore://loopback", Tokens: TokenProviderFunc(func(_ context.Context, userID string) (string, error) {
				if userID != seed.OwnerID {
					t.Errorf("asked for native token of %s", userID)
				}
				return "caller-token", nil
			})})
			path := "/api/v1/repos/" + repoID + "/tree?revision=" + tc.revision
			if rec := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil); rec.Code != http.StatusNotFound || len(steps) != 0 {
				t.Fatalf("outsider status %d, commands %v", rec.Code, steps)
			}
			rec := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
			if rec.Code != tc.status || !slices.Equal(steps, tc.steps) {
				t.Fatalf("tree HTTP %d, commands %v (want %d, %v): %s", rec.Code, steps, tc.status, tc.steps, rec.Body.String())
			}
			if rec.Code == http.StatusOK {
				result := decode[treeResponse](t, rec)
				if result.VerifiedRevision != pin {
					t.Fatalf("verified %q, want %q", result.VerifiedRevision, pin)
				}
			}
		})
	}
}

func TestBrowseReadmeFullPinAvoidsWorkspaceSync(t *testing.T) {
	pin := strings.Repeat("a", 64)
	for _, tc := range []struct {
		name, revision string
		cold           bool
		steps          []string
	}{
		{"warm exact pin", pin, false, []string{"offline"}},
		{"cold exact pin", pin, true, []string{"offline", "remote"}},
		{"short revision", pin[:8], false, []string{"sync", "offline"}},
		{"moving tip", "", false, []string{"sync", "history", "offline"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := newTestDB(t)
			seed := seedBase(t, db)
			repoID, storageID := insertActiveRepository(t, db, seed, "private")
			root := t.TempDir()
			if err := os.MkdirAll(filepath.Join(root, storageID), 0o700); err != nil {
				t.Fatal(err)
			}
			var steps []string
			fake := &fakeCLI{run: func(_ context.Context, _ string, offline bool, args []string) (string, error) {
				joined := strings.Join(args, " ")
				if strings.Contains(joined, "--cache sync") {
					steps = append(steps, "sync")
					return "", nil
				}
				if strings.Contains(joined, "history") {
					steps = append(steps, "history")
					return fmt.Sprintf(`{"tagName":"revisionHistoryEntry","data":{"revision":%q}}`, pin), nil
				}
				if offline {
					steps = append(steps, "offline")
					if tc.cold {
						return "", errors.New("file not cached")
					}
				} else {
					steps = append(steps, "remote")
					if got := argValue(args, "--access-token"); got != "caller-token" {
						t.Errorf("remote README token = %q", got)
					}
				}
				wantRevision := tc.revision
				if wantRevision == "" {
					wantRevision = pin
				}
				if got := argValue(args, "--revision"); got != wantRevision {
					t.Errorf("Lore read uses %q, want %q", got, wantRevision)
				}
				if got := argValue(args, "--path"); got != "docs/README.md" {
					t.Errorf("Lore read path = %q", got)
				}
				return "", os.WriteFile(argValue(args, "--output"), []byte("pinned folder readme\n"), 0o600)
			}}
			mux := http.NewServeMux()
			RegisterWithOptions(mux, db, testUserID, fake, Options{
				Root: root, RemoteBaseURL: "lore://loopback",
				Tokens: TokenProviderFunc(func(_ context.Context, _ string) (string, error) { return "caller-token", nil }),
			})
			rec := request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/readme?path=docs&revision="+tc.revision, seed.OwnerID, nil)
			if rec.Code != http.StatusOK || !slices.Equal(steps, tc.steps) {
				t.Fatalf("README HTTP %d, commands %v (want %v): %s", rec.Code, steps, tc.steps, rec.Body.String())
			}
		})
	}
}
