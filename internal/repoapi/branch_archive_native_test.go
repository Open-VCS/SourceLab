package repoapi

import (
	"context"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

// Only the list is stale in this integration test. All exact reads and
// the archive itself still go through the stock Lore executable/server.
type staleArchiveCatalog struct {
	lore.CLI
	branchID, revision string
	afterClone         func()
}

func (c *staleArchiveCatalog) RunMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	err := c.CLI.RunMirrorTransfer(ctx, dir, token, args...)
	if err == nil && c.afterClone != nil {
		c.afterClone()
		c.afterClone = nil
	}
	return err
}

func (c staleArchiveCatalog) RunLimited(ctx context.Context, dir string, offline bool, limit int, args ...string) (string, error) {
	out, err := c.CLI.RunLimited(ctx, dir, offline, limit, args...)
	if err == nil && len(args) >= 3 && strings.Join(args[len(args)-3:], " ") == "--remote branch list" {
		out += "\n" + `{"tagName":"branchListEntry","data":{"name":"feature","id":"` + c.branchID +
			`","latest":"` + c.revision + `","archived":false}}`
	}
	return out, err
}

func TestReconcileCatalogBranchSuppressesUnverifiedRows(t *testing.T) {
	id, other := strings.Repeat("0", 31)+"1", strings.Repeat("0", 31)+"2"
	stale, unchanged := workbenchBranch{ID: id, Name: "old"}, workbenchBranch{ID: other, Name: "main"}
	pin := strings.Repeat("a", 64)
	empty := reconcileCatalogBranch([]workbenchBranch{stale, unchanged}, id, nil)
	if len(empty) != 1 || empty[0] != unchanged {
		t.Fatalf("unverified branch retained: %+v", empty)
	}
	active := parseLoreEvents(`{"tagName":"branchInfo","data":{"name":"live","id":"` + id + `","latestRemote":"` + pin + `","archived":false}}`)
	refreshed := reconcileCatalogBranch([]workbenchBranch{stale, unchanged}, id, active)
	if len(refreshed) != 2 || refreshed[0].Name != "live" || refreshed[0].Revision != pin || refreshed[1] != unchanged {
		t.Fatalf("exact live read did not replace stale row: %+v", refreshed)
	}
}

func TestArchiveDefaultVerificationRejectsAmbiguousAndForeignRepositories(t *testing.T) {
	repo, branch := strings.Repeat("1", 32), strings.Repeat("2", 32)
	raw := `{"tagName":"repositoryData","data":{"id":"` + repo + `","defaultBranch":"` + branch + `"}}`
	if verifiedArchiveDefault(parseLoreEvents(raw), repo) != branch ||
		verifiedArchiveDefault(parseLoreEvents(raw), strings.Repeat("3", 32)) != "" ||
		verifiedArchiveDefault(parseLoreEvents(raw+"\n"+raw), repo) != "" {
		t.Fatal("wrong or ambiguous native repository data was accepted for archive")
	}
}

func TestOfficialBranchArchiveGuardsAndNativeHistory(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "archive.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	id, storage := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storage)
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	nativeID := hex.EncodeToString(identity)
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		id, seed.ProjectID, storage, seed.OwnerID, nativeID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(work, "main.txt", "initial content")
	main := f.get(work, "main", true)
	f.run(work, "branch", "create", "feature", "--scope", "default")
	f.run(work, "branch", "switch", "feature")
	f.commit(work, "feature.txt", "keep this branch history")
	feature := f.get(work, "feature", false)
	f.run(work, "push", feature.ID)

	// Pin the public native contract independently of the SourceLab HTTP guard:
	// main is not checked out here, so this is default rejection, not current.
	out, err := f.cli(work, "--remote", "branch", "archive", main.ID)
	if err == nil || !strings.Contains(strings.ToLower(out), "default") {
		t.Fatalf("stock Lore should reject default archive: %v %s", err, out)
	}
	for _, set := range [][2]string{{"default-branch", feature.ID}, {"default-branch-name", "feature"}} {
		out, err = f.cli(work, "--remote", "repository", "metadata", "set", set[0], set[1])
		if err == nil || !strings.Contains(strings.ToLower(out), "read-only") {
			t.Fatalf("stock Lore should reject default metadata writes: %v %s", err, out)
		}
	}

	f.run(work, "branch", "switch", "main")
	f.run(work, "--remote", "branch", "protect", feature.ID)
	out, err = f.cli(work, "--remote", "branch", "archive", feature.ID)
	if err == nil || !strings.Contains(strings.ToLower(out), "protected") {
		t.Fatalf("stock Lore should reject protected archive: %v %s", err, out)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	mux := http.NewServeMux()
	probe := &staleArchiveCatalog{CLI: cli, branchID: feature.ID, revision: feature.Latest}
	RegisterWithOptions(mux, db, testUserID, probe, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	archive := func(actor, branch, pin string, status int, reason string) {
		t.Helper()
		rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+id+"/branches/"+branch+"/archive", actor, map[string]string{"revision": pin})
		if rec.Code != status || !strings.Contains(rec.Body.String(), reason) {
			t.Fatalf("archive %s returned %d: %s (wanted %d %q)", branch, rec.Code, rec.Body.String(), status, reason)
		}
	}
	archive("", feature.ID, feature.Latest, 404, "not found")
	archive(seed.OwnerID, main.ID, main.Latest, 409, "default branch")
	archive(seed.OwnerID, feature.ID, feature.Latest, 409, "protected branches")
	f.run(work, "--remote", "branch", "unprotect", feature.ID)
	archive(seed.OwnerID, feature.ID, main.Latest, 409, "branch tip changed")
	locked := id + ":" + feature.ID
	branchProtectionWrites.Store(locked, true)
	t.Cleanup(func() { branchProtectionWrites.Delete(locked) })
	archive(seed.OwnerID, feature.ID, feature.Latest, 409, "another change is in progress")
	branchProtectionWrites.Delete(locked)

	// Lose admin access and then advance the native source while the
	// operation is preparing its private checkout. Neither may be archived.
	if _, err := db.Exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'admin',?)", uuid.NewString(), id, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	probe.afterClone = func() {
		if _, err := db.Exec("UPDATE repository_collaborators SET role='write' WHERE repository_id=? AND user_id=?", id, seed.OutsiderID); err != nil {
			t.Fatal(err)
		}
	}
	archive(seed.OutsiderID, feature.ID, feature.Latest, 403, "administration permission")
	prior := feature.Latest
	writer := f.clone("native-writer", feature.ID)
	probe.afterClone = func() {
		f.commit(writer, "later.txt", "concurrent native commit")
	}
	archive(seed.OwnerID, feature.ID, prior, 409, "branch tip changed")
	feature = f.get(writer, "feature", false)
	if feature.Latest == prior || !strings.Contains(f.run(work, "--remote", "branch", "info", feature.ID), `"archived":false`) {
		t.Fatal("concurrent native source must stay active")
	}
	archive(seed.OwnerID, feature.ID, feature.Latest, 204, "")
	archive(seed.OwnerID, feature.ID, feature.Latest, 204, "")
	archive(seed.OwnerID, feature.ID, prior, 409, "branch tip changed")
	if leftovers, err := filepath.Glob(filepath.Join(f.root, ".sourcelab-archive-*")); err != nil || len(leftovers) != 0 {
		t.Fatalf("private archive checkout not cleaned up: %v (%v)", leftovers, err)
	}
	if current := f.get(work, "main", true); current.Latest != main.Latest {
		t.Fatal("archiving feature changed the default branch")
	}
	out = f.run(work, "--remote", "branch", "info", feature.ID)
	if !strings.Contains(out, `"archived":true`) || !strings.Contains(out, feature.Latest) {
		t.Fatalf("native archive did not retain its exact history: %s", out)
	}
	catalog := "/api/v1/repos/" + id + "/branch-catalog"
	list := request(t, mux, http.MethodGet, catalog, seed.OwnerID, nil)
	if list.Code != 200 || !strings.Contains(list.Body.String(), feature.ID) {
		t.Fatalf("stale list fixture failed to reproduce the stale row: %d %s", list.Code, list.Body)
	}
	targeted := request(t, mux, http.MethodGet, catalog+"?include="+feature.ID, seed.OwnerID, nil)
	if targeted.Code != 200 || strings.Contains(targeted.Body.String(), feature.ID) || !strings.Contains(targeted.Body.String(), main.ID) {
		t.Fatalf("exact reload resurrected archived branch or dropped main: %d %s", targeted.Code, targeted.Body)
	}
}
