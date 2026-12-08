package repoapi

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type packageTestList struct {
	Packages   []packageView `json:"packages"`
	Total      int           `json:"total"`
	CanPublish bool          `json:"can_publish"`
}

func packagePost(t *testing.T, mux *http.ServeMux, path, actor, name, version, filename string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	if err := m.WriteField("name", name); err != nil {
		t.Fatal(err)
	}
	if err := m.WriteField("version", version); err != nil {
		t.Fatal(err)
	}
	part, err := m.CreateFormFile("file", filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	req.Header.Set("X-Test-User", actor)
	response := httptest.NewRecorder()
	mux.ServeHTTP(response, req)
	return response
}

func TestPackagePublicationDownloadAndRepositoryPermissions(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "private", "private")
	otherID, _ := insertRepositoryWithSlug(t, db, seed, "other", "public")
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES ('reader', ?, ?, 'read', ?)`, repoID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	path := "/api/v1/repos/" + repoID + "/packages"
	artifact := []byte("<p>Artifact example</p>\n")
	publish := func(actor, ver string) *httptest.ResponseRecorder {
		return packagePost(t, mux, path, actor, "Output", ver, "document.html", artifact)
	}
	if denied := publish("", "1.0.0"); denied.Code != http.StatusUnauthorized {
		t.Fatalf(" anonymous upload: %d", denied.Code)
	}
	if denied := publish(seed.OutsiderID, "1.0.0"); denied.Code != http.StatusForbidden {
		t.Fatalf("reader upload: %d", denied.Code)
	}
	if denied := request(t, mux, http.MethodGet, path, "", nil); denied.Code != http.StatusNotFound {
		t.Fatalf("private list: %d", denied.Code)
	}
	created := publish(seed.OwnerID, "1.0.0")
	if created.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", created.Code, created.Body)
	}
	output := decode[packageView](t, created)
	if output.Name != "output" || output.SHA256 != fmt.Sprintf("%x", sha256.Sum256(artifact)) ||
		output.SizeBytes != int64(len(artifact)) {
		t.Fatalf("package: %+v", output)
	}
	list := request(t, mux, http.MethodGet, path, seed.OutsiderID, nil)
	if strings.Contains(list.Body.String(), "Artifact example") {
		t.Fatal("metadata leaked payload")
	}
	summary := decode[packageTestList](t, list)
	if summary.CanPublish || summary.Total != 1 || len(summary.Packages) != 1 {
		t.Fatalf("reader list: %+v", summary)
	}
	missing := "/api/v1/repos/" + otherID + "/package-download?id=" + output.ID
	if rec := request(t, mux, http.MethodGet, missing, seed.OwnerID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("cross-repo download: %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, output.DownloadURL, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("anonymous private download: %d", rec.Code)
	}
	file := request(t, mux, http.MethodGet, output.DownloadURL, seed.OutsiderID, nil)
	disposition, params, err := mime.ParseMediaType(file.Header().Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || params["filename"] != "document.html" ||
		file.Header().Get("Content-Type") != "application/octet-stream" || file.Header().Get("X-Content-Type-Options") != "nosniff" ||
		file.Header().Get("Cache-Control") != "private, no-store" || !bytes.Equal(file.Body.Bytes(), artifact) || file.Code != http.StatusOK {
		t.Fatalf("unsafe or wrong download: %d, %v, %q", file.Code, file.Header(), file.Body)
	}
	ranged := httptest.NewRequest(http.MethodGet, output.DownloadURL, nil)
	ranged.Header.Set("Range", "bytes=0-2")
	ranged.Header.Set("X-Test-User", seed.OutsiderID)
	part := httptest.NewRecorder()
	mux.ServeHTTP(part, ranged)
	if part.Code != http.StatusPartialContent || !bytes.Equal(part.Body.Bytes(), artifact[:3]) {
		t.Fatalf("range: %d %q", part.Code, part.Body)
	}
	deletePath := path + "/" + output.ID
	if rec := request(t, mux, http.MethodDelete, deletePath, seed.OutsiderID, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("reader remove: %d", rec.Code)
	}
	if _, err := db.Exec(`UPDATE repositories SET archived = true, visibility = 'public' WHERE id = ?`, repoID); err != nil {
		t.Fatal(err)
	}
	if rec := publish(seed.OwnerID, "2.0.0"); rec.Code != http.StatusConflict {
		t.Fatalf("archived upload: %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodDelete, deletePath, seed.OwnerID, nil); rec.Code != http.StatusConflict {
		t.Fatalf("archived remove: %d", rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, output.DownloadURL, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("public archived download: %d", rec.Code)
	}
	if _, err := db.Exec(`UPDATE repositories SET archived = false WHERE id = ?`, repoID); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodDelete, deletePath, seed.OwnerID, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("remove: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodGet, output.DownloadURL, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("removed download: %d", rec.Code)
	}
	if rec := publish(seed.OwnerID, "1.0.0"); rec.Code != http.StatusConflict {
		t.Fatalf("version reuse: %d", rec.Code)
	}
	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM repository_package_blobs WHERE package_id = ?`, output.ID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("removed artifact bytes still present: %d (%v)", remaining, err)
	}
}

func TestPackageUploadBoundsAndIntegrity(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertRepositoryWithSlug(t, db, seed, "packages", "public")
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	path := "/api/v1/repos/" + repoID + "/packages"
	for _, invalid := range []struct {
		name, version, filename string
		data                    []byte
		want                    int
	}{
		{"valid", "v1", "empty.txt", nil, http.StatusUnprocessableEntity},
		{"tool/a", "v1", "normal.txt", []byte("file"), http.StatusUnprocessableEntity},
		{"valid", "v1", "path\\normal.txt", []byte("file"), http.StatusUnprocessableEntity},
		{"valid", "v1", "large.bin", make([]byte, packageFileLimit+1), http.StatusRequestEntityTooLarge},
	} {
		if rec := packagePost(t, mux, path, seed.OwnerID, invalid.name, invalid.version, invalid.filename, invalid.data); rec.Code != invalid.want {
			t.Fatalf("invalid %s: got %d want %d", invalid.filename, rec.Code, invalid.want)
		}
	}
	result := packagePost(t, mux, path, seed.OwnerID, "Valid", "V1", "file.txt", []byte("data"))
	if result.Code != http.StatusCreated {
		t.Fatalf("publish: %d %s", result.Code, result.Body)
	}
	created := decode[packageView](t, result)
	if rec := packagePost(t, mux, path, seed.OwnerID, "valid", "v1", "file.txt", []byte("different")); rec.Code != http.StatusConflict {
		t.Fatalf("case-folded publish: %d", rec.Code)
	}
	if _, err := db.Exec(`UPDATE repository_package_blobs SET payload = ? WHERE package_id = ?`, []byte("xxxx"), created.ID); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodGet, created.DownloadURL, "", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("wrong digest allowed: %d", rec.Code)
	}
	if _, err := db.Exec(`UPDATE repository_packages SET size_bytes = ? WHERE id = ?`, packageRepoLimit, created.ID); err != nil {
		t.Fatal(err)
	}
	if rec := packagePost(t, mux, path, seed.OwnerID, "valid", "v2", "file.txt", []byte("data")); rec.Code != http.StatusConflict {
		t.Fatalf("quota overrun: %d", rec.Code)
	}
	limited := decode[packageTestList](t, request(t, mux, http.MethodGet, path+"?limit=0", seed.OwnerID, nil))
	if limited.Total != 1 || !limited.CanPublish || len(limited.Packages) != 0 {
		t.Fatalf("summary: %+v", limited)
	}
}
