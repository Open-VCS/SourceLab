package repoapi

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestOfficialRemoteBulkWebCommitStagesOnlySelectedFiles(t *testing.T) {
	f := newNativeMergeTrial(t)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "web-commit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	id, storageID := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storageID)
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	nativeID, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		id, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(nativeID), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	write := func(t *testing.T, name, value string) {
		t.Helper()
		dest := filepath.Join(work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(t *testing.T, message string, files []string) string {
		t.Helper()
		rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+id+"/commit", seed.OwnerID,
			map[string]any{"message": message, "files": files})
		if rec.Code != http.StatusOK {
			t.Fatalf("web commit: %d %s", rec.Code, rec.Body)
		}
		revision := decode[commitResponse](t, rec).Revision
		if !fullMergeHash(revision, 64) {
			t.Fatalf("web commit returned no complete native revision: %q", revision)
		}
		return revision
	}
	clone := func(t *testing.T, revision string) string {
		t.Helper()
		dest := filepath.Join(f.root, filepath.Base(t.Name())+"-verified")
		f.run(f.root, "clone", "--revision", revision, f.remoteURL, dest)
		return dest
	}
	check := func(t *testing.T, dir, name, want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil || string(data) != want {
			t.Fatalf("%s = %q (%v), want %q", name, data, err, want)
		}
	}
	missing := func(t *testing.T, dir, name string) {
		t.Helper()
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(name))); !os.IsNotExist(err) {
			t.Fatalf("expected %s absent from pinned clone, got %v", name, err)
		}
	}

	t.Run("bulk", func(t *testing.T) {
		write(t, "Content/keep.txt", "original content\n")
		write(t, "Content/delete.txt", "remove me\n")
		commit(t, "seed tracked paths", []string{"Content/keep.txt", "Content/delete.txt"})
		write(t, "Content/keep.txt", "unselected local edit\n")
		write(t, "Content/unselected.txt", "unselected local addition\n")
		// Dirty-path and path-selection semantics are deliberately different.
		f.run(work, "dirty", "--", "Content/keep.txt", "Content/unselected.txt")
		if err := os.Remove(filepath.Join(work, "Content/delete.txt")); err != nil {
			t.Fatal(err)
		}
		paths := []string{"Content/delete.txt"}
		for i := 0; i < 256; i++ {
			name := fmt.Sprintf("Content/asset %03d.txt", i)
			write(t, name, name+"\n")
			paths = append(paths, name)
		}
		start := time.Now()
		revision := commit(t, "commit the selected additions and deletion", paths)
		t.Logf("web commit with %d selected paths completed in %s", len(paths), time.Since(start).Round(time.Millisecond))
		pinned := clone(t, revision)
		for _, name := range paths[1:] {
			check(t, pinned, name, name+"\n")
		}
		check(t, pinned, "Content/keep.txt", "original content\n")
		missing(t, pinned, "Content/unselected.txt")
		missing(t, pinned, "Content/delete.txt")
	})

	t.Run("literal-paths", func(t *testing.T) {
		paths := []string{"--scan", "move", "space and ü.txt"}
		for _, name := range paths {
			write(t, name, name+"\n")
		}
		// A duplicate UI selection should not alter which paths are staged.
		revision := commit(t, "commit literal paths", append(paths, paths[0]))
		pinned := clone(t, revision)
		for _, name := range paths {
			check(t, pinned, name, name+"\n")
		}
	})
}
