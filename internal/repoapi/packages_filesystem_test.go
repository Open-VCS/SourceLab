//go:build linux

package repoapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
)

type repeatingPackageByte byte

func (fill repeatingPackageByte) Read(out []byte) (int, error) {
	for i := range out {
		out[i] = byte(fill)
	}
	return len(out), nil
}

func filesystemUploadBody(version string, source io.Reader, beforeClose func()) (io.ReadCloser, string) {
	body, writer := io.Pipe()
	multipartWriter := multipart.NewWriter(writer)
	go func() {
		err := multipartWriter.WriteField("name", "artifact")
		if err == nil {
			err = multipartWriter.WriteField("version", version)
		}
		if err == nil {
			var file io.Writer
			file, err = multipartWriter.CreateFormFile("file", "artifact.bin")
			if err == nil {
				_, err = io.Copy(file, source)
			}
		}
		if err == nil && beforeClose != nil {
			beforeClose()
		}
		if err == nil {
			err = multipartWriter.Close()
		}
		_ = writer.CloseWithError(err)
	}()
	return body, multipartWriter.FormDataContentType()
}

func realPackageUpload(client *http.Client, target, actor, version string, source io.Reader, beforeClose func()) (int, packageView, string, error) {
	body, contentType := filesystemUploadBody(version, source, beforeClose)
	defer body.Close()
	request, err := http.NewRequest(http.MethodPost, target, body)
	if err != nil {
		return 0, packageView{}, "", err
	}
	request.Header.Set("Content-Type", contentType)
	request.Header.Set("X-Test-User", actor)
	response, err := client.Do(request)
	if err != nil {
		return 0, packageView{}, "", err
	}
	defer response.Body.Close()
	var result packageView
	data, err := io.ReadAll(io.LimitReader(response.Body, 4096))
	if err == nil && response.StatusCode == http.StatusCreated {
		err = json.Unmarshal(data, &result)
	}
	return response.StatusCode, result, string(data), err
}

func TestFilesystemPackagesStreamLargeRowsAndKeepLegacyBlobsReadable(t *testing.T) {
	const size = 129 << 20
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "mount", "private")
	path := "/api/v1/repos/" + repoID + "/packages"
	legacyMux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	old := []byte("existing SQL package remains intact")
	created := packagePost(t, legacyMux, path, seed.OwnerID, "legacy", "v1", "old.txt", old)
	if created.Code != 201 {
		t.Fatalf("legacy fixture: %d %s", created.Code, created.Body)
	}
	legacy := decode[packageView](t, created)
	blobs, err := packageblob.Open(filepath.Join(t.TempDir(), "packages"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, &fakeCLI{}, Options{Root: t.TempDir(),
		PackageBlobs: blobs, PackageMaxFile: 160 << 20, PackageMaxRepo: 256 << 20, PackageTimeout: time.Minute})
	server := httptest.NewServer(mux)
	defer server.Close()
	h := sha256.New()
	const fill = repeatingPackageByte(0x78)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	status, uploaded, response, err := realPackageUpload(server.Client(), server.URL+path, seed.OwnerID, "large",
		io.TeeReader(io.LimitReader(fill, size), h), nil)
	if status != 201 || err != nil || uploaded.SizeBytes != size || uploaded.SHA256 != hex.EncodeToString(h.Sum(nil)) {
		t.Fatalf("large upload status=%d response=%s err=%v meta=%+v", status, response, err, uploaded)
	}
	var backend string
	var blobsInDB int
	if err := db.QueryRow("SELECT storage_backend FROM repository_packages WHERE id = ?", uploaded.ID).Scan(&backend); err != nil || backend != "filesystem" {
		t.Fatalf("package backend %q : %v", backend, err)
	}
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_package_blobs WHERE package_id = ?", uploaded.ID).Scan(&blobsInDB); err != nil || blobsInDB != 0 {
		t.Fatalf("filesystem package duplicated into SQL: %d %v", blobsInDB, err)
	}
	fetch := func(actor, path, rangeHeader string) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Test-User", actor)
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		resp, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	full := fetch(seed.OwnerID, uploaded.DownloadURL, "")
	sink := sha256.New()
	n, err := io.Copy(sink, full.Body)
	full.Body.Close()
	if err != nil || full.StatusCode != 200 || n != size || hex.EncodeToString(sink.Sum(nil)) != uploaded.SHA256 {
		t.Fatalf("large download status=%d bytes=%d err=%v", full.StatusCode, n, err)
	}
	runtime.ReadMemStats(&after)
	allocated := after.TotalAlloc - before.TotalAlloc
	t.Logf("streamed %d upload + %d download bytes with %d total allocated Go heap bytes", size, n, allocated)
	if allocated > 64<<20 {
		t.Fatalf("unexpected payload-sized heap allocation: %d", allocated)
	}
	ranged := fetch(seed.OwnerID, uploaded.DownloadURL, fmt.Sprintf("bytes=%d-%d", size-5, size-1))
	chunk, err := io.ReadAll(io.LimitReader(ranged.Body, 6))
	ranged.Body.Close()
	if err != nil || ranged.StatusCode != 206 || !bytes.Equal(chunk, []byte("xxxxx")) {
		t.Fatalf("range status=%d data=%q err=%v", ranged.StatusCode, chunk, err)
	}
	invalid := fetch(seed.OwnerID, uploaded.DownloadURL, "bytes=0-1,3-4")
	invalid.Body.Close()
	if invalid.StatusCode != 416 {
		t.Fatalf("multi-range status=%d", invalid.StatusCode)
	}
	private := fetch(seed.OutsiderID, uploaded.DownloadURL, "")
	private.Body.Close()
	if private.StatusCode != 404 {
		t.Fatalf("private package status=%d", private.StatusCode)
	}
	legacyDownload := fetch(seed.OwnerID, legacy.DownloadURL, "")
	legacyBytes, err := io.ReadAll(io.LimitReader(legacyDownload.Body, 4096))
	legacyDownload.Body.Close()
	if err != nil || legacyDownload.StatusCode != 200 || !bytes.Equal(legacyBytes, old) {
		t.Fatalf("legacy bytes=%q status=%d err=%v", legacyBytes, legacyDownload.StatusCode, err)
	}
	if err := os.Truncate(filepath.Join(blobs.ObjectsPath(), uploaded.ID), 1); err != nil {
		t.Fatal(err)
	}
	corrupt := fetch(seed.OwnerID, uploaded.DownloadURL, "")
	corrupt.Body.Close()
	if corrupt.StatusCode != 503 {
		t.Fatalf("corrupt package status=%d", corrupt.StatusCode)
	}
}

func TestFilesystemPackageFinalizationRechecksSessionAndQuota(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "limits", "private")
	root := filepath.Join(t.TempDir(), "packages")
	blobs, err := packageblob.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var sessionLive atomic.Bool
	sessionLive.Store(true)
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, func(r *http.Request) (string, error) {
		if !sessionLive.Load() {
			return "", errors.New("revoked")
		}
		return testUserID(r)
	}, &fakeCLI{}, Options{Root: t.TempDir(), PackageBlobs: blobs,
		PackageMaxFile: 1 << 20, PackageMaxRepo: 1 << 20, PackageTimeout: 15 * time.Second})
	server := httptest.NewServer(mux)
	defer server.Close()
	path := server.URL + "/api/v1/repos/" + repoID + "/packages"

	status, _, _, err := realPackageUpload(server.Client(), path, seed.OwnerID, "revoked",
		io.LimitReader(repeatingPackageByte('a'), 128<<10), func() { sessionLive.Store(false) })
	if status != 401 || err != nil {
		t.Fatalf("revoked during streaming status=%d err=%v", status, err)
	}
	sessionLive.Store(true)
	status, _, _, err = realPackageUpload(server.Client(), path, seed.OwnerID, "archived",
		io.LimitReader(repeatingPackageByte('a'), 128<<10), func() {
			if _, err := db.Exec("UPDATE repositories SET archived = ? WHERE id = ?", true, repoID); err != nil {
				t.Error(err)
			}
		})
	if status != 409 || err != nil {
		t.Fatalf("archived during streaming status=%d err=%v", status, err)
	}
	if _, err := db.Exec("UPDATE repositories SET archived = ? WHERE id = ?", false, repoID); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(blobs.ObjectsPath(), 0o500); err != nil {
		t.Fatal(err)
	}
	status, _, _, err = realPackageUpload(server.Client(), path, seed.OwnerID, "diskfailure",
		io.LimitReader(repeatingPackageByte('a'), 128<<10), nil)
	if status != 507 || err != nil {
		t.Fatalf("disk failure status=%d err=%v", status, err)
	}
	if err := os.Chmod(blobs.ObjectsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(blobs.ObjectsPath()); err != nil || len(entries) != 0 {
		t.Fatalf("uncommitted objects unexpectedly visible: %v %v", entries, err)
	}
	if entries, err := os.ReadDir(filepath.Join(root, "staging")); err != nil || len(entries) != 0 {
		t.Fatalf("staging not cleaned: %v %v", entries, err)
	}
	var wg sync.WaitGroup
	statuses := make(chan int, 2)
	for _, version := range []string{"one", "two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			status, _, response, err := realPackageUpload(server.Client(), path, seed.OwnerID, version,
				io.LimitReader(repeatingPackageByte('a'), 768<<10), nil)
			if err != nil {
				t.Errorf("upload %s: %q %v", version, response, err)
			}
			statuses <- status
		}()
	}
	wg.Wait()
	close(statuses)
	got := map[int]int{}
	for status := range statuses {
		got[status]++
	}
	if got[201] != 1 || got[409] != 1 {
		t.Fatalf("atomic quota admission: %v", got)
	}
	if count := decode[packageTestList](t, request(t, mux, http.MethodGet, "/api/v1/repos/"+repoID+"/packages", seed.OwnerID, nil)).Total; count != 1 {
		t.Fatalf("unexpected visible packages: %d", count)
	}
}

func TestFilesystemPackageSQLFailureLeavesOnlyReclaimableOrphan(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "rollback", "private")
	blobs, err := packageblob.Open(filepath.Join(t.TempDir(), "packages"))
	if err != nil {
		t.Fatal(err)
	}
	defer blobs.Close()
	if _, err := db.Exec(`CREATE TRIGGER reject_package BEFORE INSERT ON repository_packages
		WHEN NEW.version_key = 'fail' BEGIN SELECT RAISE(ABORT, 'intentional'); END`); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, &fakeCLI{}, Options{Root: t.TempDir(), PackageBlobs: blobs,
		PackageMaxFile: 1 << 20, PackageMaxRepo: 1 << 20, PackageTimeout: time.Minute})
	route := "/api/v1/repos/" + repoID + "/packages"
	got := packagePost(t, mux, route, seed.OwnerID, "output", "fail", "file.bin", []byte("reclaim me"))
	if got.Code != 500 {
		t.Fatalf("SQL rejection status=%d body=%s", got.Code, got.Body)
	}
	if count := decode[packageTestList](t, request(t, mux, http.MethodGet, route, seed.OwnerID, nil)).Total; count != 0 {
		t.Fatalf("SQL rejection published %d packages", count)
	}
	entries, err := os.ReadDir(blobs.ObjectsPath())
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one unreferenced finalized object: %v %v", entries, err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(blobs.ObjectsPath(), entries[0].Name()), old, old); err != nil {
		t.Fatal(err)
	}
	if err := server.cleanPackageObjects(t.Context()); err != nil {
		t.Fatal(err)
	}
	if entries, err = os.ReadDir(blobs.ObjectsPath()); err != nil || len(entries) != 0 {
		t.Fatalf("unreferenced object was not reclaimed: %v %v", entries, err)
	}
}
