//go:build linux

package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/testfixture"
	"github.com/google/uuid"
)

func TestS3PackagesAPIStreamsAndCleansKnownObjects(t *testing.T) {
	cfg := testfixture.S3(t, "versionlab-primary")
	remote, err := packageblob.NewS3(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := remote.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	const size = 12 << 20
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "s3", "private")
	path := "/api/v1/repos/" + repoID + "/packages"
	spool, err := packageblob.Open(filepath.Join(t.TempDir(), "packages"))
	if err != nil {
		t.Fatal(err)
	}
	defer spool.Close()
	// Switching the write backend must not hide older database or filesystem
	// versions. Seed one of each through the same public API before enabling S3.
	legacyMux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	oldSQL := packagePost(t, legacyMux, path, seed.OwnerID, "legacy", "sql", "db.txt", []byte("legacy SQL"))
	if oldSQL.Code != http.StatusCreated {
		t.Fatalf("legacy SQL: %d %s", oldSQL.Code, oldSQL.Body)
	}
	fsMux := http.NewServeMux()
	options := Options{Root: t.TempDir(), PackageBlobs: spool, PackageMaxFile: 16 << 20, PackageMaxRepo: 64 << 20, PackageTimeout: time.Minute}
	RegisterWithOptions(fsMux, db, testUserID, &fakeCLI{}, options)
	oldFS := packagePost(t, fsMux, path, seed.OwnerID, "legacy", "fs", "fs.txt", []byte("legacy filesystem"))
	if oldFS.Code != http.StatusCreated {
		t.Fatalf("legacy fs: %d %s", oldFS.Code, oldFS.Body)
	}
	options.PackageS3 = remote
	mux := http.NewServeMux()
	app := RegisterWithOptions(mux, db, testUserID, &fakeCLI{}, options)
	server := httptest.NewServer(mux)
	defer server.Close()
	h := sha256.New()
	status, uploaded, response, err := realPackageUpload(server.Client(), server.URL+path, seed.OwnerID, "s3-v1",
		io.TeeReader(io.LimitReader(repeatingPackageByte('z'), size), h), nil)
	if err != nil || status != http.StatusCreated || uploaded.SizeBytes != size || uploaded.SHA256 != hex.EncodeToString(h.Sum(nil)) {
		t.Fatalf("S3 upload: %d %s %v", status, response, err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = remote.Delete(ctx, uploaded.ID)
	})
	var backend string
	var sqlBLOBs, receipts int
	if err := db.QueryRow("SELECT storage_backend FROM repository_packages WHERE id=?", uploaded.ID).Scan(&backend); err != nil || backend != "s3" {
		t.Fatalf("backend=%q, %v", backend, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM repository_package_blobs WHERE package_id=?", uploaded.ID).Scan(&sqlBLOBs); err != nil || sqlBLOBs != 0 {
		t.Fatalf("unwanted SQL payloads: %d %v", sqlBLOBs, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM repository_package_remote_writes WHERE id=?", uploaded.ID).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatalf("successful upload left cleanup intent: %d %v", receipts, err)
	}
	if _, err := os.Stat(filepath.Join(spool.ObjectsPath(), uploaded.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("S3 package persisted on local disk: %v", err)
	}
	checkDownload := func(actor, route, rangeHeader string, code int, want string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+route, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Test-User", actor)
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		res, err := server.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != code || res.Header.Get("Location") != "" {
			t.Fatalf("download status=%d, redirect=%q", res.StatusCode, res.Header.Get("Location"))
		}
		if want != "" {
			got, err := io.ReadAll(io.LimitReader(res.Body, int64(len(want))+1))
			if err != nil || string(got) != want {
				t.Fatalf("download %q: %v", got, err)
			}
		}
	}
	checkDownload(seed.OwnerID, decode[packageView](t, oldSQL).DownloadURL, "", 200, "legacy SQL")
	checkDownload(seed.OwnerID, decode[packageView](t, oldFS).DownloadURL, "", 200, "legacy filesystem")
	checkDownload(seed.OutsiderID, uploaded.DownloadURL, "", 404, "")
	checkDownload(seed.OwnerID, uploaded.DownloadURL, "bytes=2-6", 206, "zzzzz")
	checkDownload(seed.OwnerID, uploaded.DownloadURL, "bytes=1-2,4-5", 416, "")

	// The same immutable key cannot be rewritten, including by a retry.
	stage, err := spool.Stage(t.Context(), strings.NewReader("replacement"), 11)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	if err := remote.Publish(t.Context(), stage, uploaded.ID); !errors.Is(err, packageblob.ErrExists) {
		t.Fatalf("overwriting an existing object: %v", err)
	}
	if err := remote.CheckObject(t.Context(), uploaded.ID, uploaded.SizeBytes, uploaded.SHA256); err != nil {
		t.Fatal(err)
	}

	// Simulate a commit failure after the successful remote PUT. Its receipt
	// may be reclaimed; an unknown object under the same prefix must survive.
	if _, err := db.Exec(`CREATE TRIGGER reject_s3_package BEFORE INSERT ON repository_packages
		WHEN NEW.version_key = 'reject' BEGIN SELECT RAISE(ABORT, 'intentional'); END`); err != nil {
		t.Fatal(err)
	}
	bad := packagePost(t, mux, path, seed.OwnerID, "artifact", "reject", "reclaim.bin", []byte("reclaim"))
	if bad.Code != 500 {
		t.Fatalf("expected SQL rejection: %d %s", bad.Code, bad.Body)
	}
	var orphan string
	if err := db.QueryRow("SELECT id FROM repository_package_remote_writes").Scan(&orphan); err != nil {
		t.Fatal(err)
	}
	unknown := uuid.NewString()
	if err := remote.Publish(t.Context(), stage, unknown); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = remote.Delete(ctx, unknown)
		_ = remote.Delete(ctx, orphan)
	})
	if _, err := db.Exec("UPDATE repository_package_remote_writes SET collect_after=0 WHERE id=?", orphan); err != nil {
		t.Fatal(err)
	}
	if err := app.cleanPackageObjects(t.Context()); err != nil {
		t.Fatal(err)
	}
	badDigest := sha256.Sum256([]byte("reclaim"))
	if err := remote.CheckObject(t.Context(), orphan, 7, hex.EncodeToString(badDigest[:])); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed object was not collected: %v", err)
	}
	if err := remote.CheckObject(t.Context(), unknown, stage.Size, stage.SHA256); err != nil {
		t.Fatalf("unknown prefix object was modified: %v", err)
	}
	if err := remote.CheckObject(t.Context(), uploaded.ID, uploaded.SizeBytes, uploaded.SHA256); err != nil {
		t.Fatalf("live object was collected: %v", err)
	}

	removed := request(t, mux, http.MethodDelete, path+"/"+uploaded.ID, seed.OwnerID, nil)
	if removed.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", removed.Code, removed.Body)
	}
	checkDownload(seed.OwnerID, uploaded.DownloadURL, "", 404, "")
	if _, err := db.Exec("UPDATE repository_package_remote_writes SET collect_after=0 WHERE id=?", uploaded.ID); err != nil {
		t.Fatal(err)
	}
	if err := app.cleanPackageObjects(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := remote.CheckObject(t.Context(), uploaded.ID, uploaded.SizeBytes, uploaded.SHA256); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("removed payload was not collected: %v", err)
	}
}
