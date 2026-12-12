package repoapi

import (
	"context"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

type pullSourceReadProbe struct {
	lore.CLI
	queries     [][]string
	afterBranch func()
}

func (p *pullSourceReadProbe) RunWithAccessToken(ctx context.Context, dir, token string, args ...string) (string, error) {
	p.queries = append(p.queries, append([]string(nil), args...))
	output, err := p.CLI.RunWithAccessToken(ctx, dir, token, args...)
	if p.afterBranch != nil {
		callback := p.afterBranch
		p.afterBranch = nil
		callback()
	}
	return output, err
}

func TestOfficialPullSourceObservationDoesNotChangeReviewPins(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "source-status.db"))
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
	probe := &pullSourceReadProbe{CLI: cli}
	mux := http.NewServeMux()
	seed := seedBase(t, db)
	RegisterWithOptions(mux, db, testUserID, probe, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"), Tokens: branchFixtureToken{},
	})
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	repoID, storageID, pullID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Exec(sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp())
	f.commit(workspace, "base.txt", "base")
	target := f.get(workspace, "main", false)
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "src.txt", "original source")
	source := f.get(workspace, "feature", false)
	exec(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
		source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Source observation','','open','feature','main',?,?,?,?,?,?)`,
		pullID, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), source.ID, target.ID, target.Latest, source.Latest)

	root := "/api/v1/repos/" + repoID + "/pulls/" + pullID
	check := func(user string, wantCode int, wantState, head string) {
		t.Helper()
		rec := request(t, mux, http.MethodGet, root+"/source-status", user, nil)
		if rec.Code != wantCode || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body)
		}
		if wantState != "" && decode[pullSourceObservation](t, rec) != (pullSourceObservation{State: wantState, HeadRevision: head}) {
			t.Fatalf("wanted state %s, head %s: %s", wantState, head, rec.Body)
		}
	}
	check("", http.StatusUnauthorized, "", "")
	check(seed.OutsiderID, http.StatusNotFound, "", "")
	if len(probe.queries) != 0 {
		t.Fatal("unauthorized request ran Lore")
	}
	grant := func() {
		exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'read',?)`,
			uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp())
	}
	grant()
	check(seed.OutsiderID, http.StatusOK, "current", source.Latest)

	external := f.clone("native-source-writer", source.ID)
	f.run(external, "branch", "switch", source.ID)
	f.commit(external, "second.txt", "source movement from another checkout")
	newPin := f.get(external, "feature", false).Latest
	if newPin == source.Latest {
		t.Fatal("native push did not advance fixture")
	}
	check(seed.OwnerID, http.StatusOK, "moved", source.Latest)
	check(seed.OutsiderID, http.StatusOK, "moved", source.Latest)
	review := uuid.NewString()
	exec(`INSERT INTO pull_request_discussion (id,pull_request_id,author_id,body,kind,verdict,occurred_at,head_revision)
		VALUES (?,?,?,'Reviewed original source','review','approve',?,?)`, review, pullID, seed.OutsiderID, nowTimestamp(), source.Latest)
	check(seed.OwnerID, http.StatusOK, "moved", source.Latest)
	var pinned string
	var refreshed bool
	if err := db.QueryRow("SELECT head_revision,source_refreshed FROM pull_requests WHERE id=?", pullID).Scan(&pinned, &refreshed); err != nil ||
		pinned != source.Latest || refreshed || f.get(workspace, "feature", false).Latest != source.Latest {
		t.Fatalf("status changed the stored pin or workspace: %s %v %v", pinned, refreshed, err)
	}
	var reviewPin string
	if err := db.QueryRow("SELECT head_revision FROM pull_request_discussion WHERE id=?", review).Scan(&reviewPin); err != nil || reviewPin != source.Latest {
		t.Fatalf("status changed approval evidence: %s %v", reviewPin, err)
	}

	probe.afterBranch = func() {
		exec("DELETE FROM repository_collaborators WHERE repository_id=? AND user_id=?", repoID, seed.OutsiderID)
	}
	check(seed.OutsiderID, http.StatusNotFound, "", "")
	grant()
	probe.afterBranch = func() { exec("UPDATE pull_requests SET head_revision=? WHERE id=?", newPin, pullID) }
	check(seed.OwnerID, http.StatusOK, "unavailable", source.Latest)
	check(seed.OwnerID, http.StatusOK, "current", newPin)

	for _, args := range probe.queries {
		if !reflect.DeepEqual(args, []string{"--json", "--no-block", "--no-gc", "--remote", "branch", "info", source.ID}) {
			t.Fatalf("unexpected native operation: %v", args)
		}
	}
	exec("UPDATE pull_requests SET source_branch_id=? WHERE id=?", strings.Repeat("c", 32), pullID)
	check(seed.OwnerID, http.StatusOK, "unavailable", newPin)
	count := len(probe.queries)
	exec("UPDATE pull_requests SET state='closed' WHERE id=?", pullID)
	check(seed.OwnerID, http.StatusOK, "not_applicable", newPin)
	if len(probe.queries) != count {
		t.Fatal("closed PR checked native branch")
	}
}
