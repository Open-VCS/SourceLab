package repoapi

import (
	"context"
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

type suggestionRaceCLI struct {
	lore.CLI
	beforePush func()
}

func (c *suggestionRaceCLI) RunMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	if c.beforePush != nil && slices.Contains(args, "push") {
		before := c.beforePush
		c.beforePush = nil
		before()
	}
	return c.CLI.RunMirrorTransfer(ctx, dir, token, args...)
}

func TestOfficialRemoteReviewSuggestion(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "review-suggestion.db"))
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
	native := &suggestionRaceCLI{CLI: cli}
	seed := seedBase(t, db)
	mux := http.NewServeMux()
	workqueue.Register(mux, db, testUserID)
	service := RegisterWithOptions(mux, db, testUserID, native, Options{
		Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	repoID, storageID := uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp())
	exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES (?,?,?,'read',?)`, uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp())
	f.commit(workspace, "other.txt", "KEEP")
	f.commit(workspace, "file.txt", "unchanged\nbase\nstay\n")
	target := f.get(workspace, "main", false)
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "file.txt", "unchanged\nsource\nstay\n")
	source := f.get(workspace, "feature", false)
	pullID := uuid.NewString()
	exec(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,
		created_at,updated_at,source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Suggestion','','open','feature','main',?,?,?,?,?,?)`,
		pullID, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), source.ID, target.ID, target.Latest, source.Latest)
	anchor := func(head, side string) string {
		id := uuid.NewString()
		exec(`INSERT INTO pull_review_threads (id,pull_id,author_id,body,base,head,file_path,side,start_line,end_line,occurred_at)
			VALUES (?,?,?,'Suggest a change',?,?,'file.txt',?,2,2,?)`, id, pullID, seed.OutsiderID, target.Latest, head, side, nowTimestamp())
		return "/api/v1/user/work/pulls/" + pullID + "/review-threads/" + id + "/suggestion"
	}
	create := func(path, replacement, actor string, status int) {
		t.Helper()
		rec := request(t, mux, http.MethodPost, path, actor, map[string]string{"replacement": replacement})
		if rec.Code != status {
			t.Fatalf("suggestion creation = %d %s", rec.Code, rec.Body)
		}
	}
	apply := func(path, actor string, status int) *suggestionView {
		t.Helper()
		rec := request(t, mux, http.MethodPost, path+"/apply", actor, nil)
		if rec.Code != status {
			t.Fatalf("apply = %d %s", rec.Code, rec.Body)
		}
		if status != 200 {
			return nil
		}
		result := decode[suggestionView](t, rec)
		return &result
	}
	first := anchor(source.Latest, "head")
	stale := anchor(source.Latest, "head")
	create(anchor(source.Latest, "base"), "bad", seed.OutsiderID, 409)
	create(first, "blocked", seed.OwnerID, 403)
	create(first, "replacement\nnew line", seed.OutsiderID, 201)
	create(stale, "stale proposal", seed.OutsiderID, 201)
	apply(first, seed.OutsiderID, 403)
	native.beforePush = func() {
		deleted := request(t, mux, http.MethodDelete, "/api/v1/user/work/pulls/"+pullID, seed.OwnerID, nil)
		if deleted.Code != http.StatusConflict || !strings.Contains(deleted.Body.String(), "unconfirmed native update") {
			t.Fatalf("destructive operation bypassed the admitted suggestion: %d %s", deleted.Code, deleted.Body)
		}
		var events int
		if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE action='delete_pull_request'").Scan(&events); err != nil || events != 0 {
			t.Fatalf("denied deletion wrote audit data: %d %v", events, err)
		}
	}
	applied := apply(first, seed.OwnerID, 200).AppliedRevision
	if !fullMergeHash(applied, 64) || apply(first, seed.OwnerID, 200).AppliedRevision != applied {
		t.Fatalf("invalid applied revision %q", applied)
	}
	apply(stale, seed.OwnerID, 409)
	var storedHead string
	if err := db.QueryRow("SELECT head_revision FROM pull_requests WHERE id=?", pullID).Scan(&storedHead); err != nil || storedHead != source.Latest {
		t.Fatal("apply unexpectedly refreshed the review pin", storedHead, err)
	}
	clone := f.clone("verify-suggestion", source.ID)
	for name, want := range map[string]string{"file.txt": "unchanged\nreplacement\nnew line\nstay\n", "other.txt": "KEEP"} {
		data, err := os.ReadFile(filepath.Join(clone, name))
		if err != nil || string(data) != want {
			t.Fatalf("native checkout %s = %q %v", name, data, err)
		}
	}
	refreshed := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/pulls/"+pullID+"/refresh-source",
		seed.OwnerID, map[string]string{"head_revision": source.Latest})
	if refreshed.Code != 200 {
		t.Fatalf("explicit refresh = %d %s", refreshed.Code, refreshed.Body)
	}
	race := anchor(applied, "head")
	create(race, "must not apply", seed.OutsiderID, 201)
	var winner string
	native.beforePush = func() {
		f.commit(clone, "race.txt", "native concurrent push")
		winner = f.get(clone, "feature", false).Latest
	}
	apply(race, seed.OwnerID, 409)
	tip, err := service.actualMergeBranch(t.Context(), workspace, "", source.ID)
	if err != nil || tip != winner || winner == "" || winner == applied {
		t.Fatalf("racing native advance lost: %q wanted %q (%v)", tip, winner, err)
	}
}
