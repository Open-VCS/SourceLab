package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/google/uuid"
)

// Tighten policy after the native merge has landed and after the optional
// archive's separate bare checkout has been prepared, before its write.
type mergeRetentionArchiveProbe struct {
	lore.CLI
	afterArchiveClone func()
}

func (p *mergeRetentionArchiveProbe) RunMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	err := p.CLI.RunMirrorTransfer(ctx, dir, token, args...)
	if err == nil && p.afterArchiveClone != nil && strings.HasPrefix(filepath.Base(dir), ".sourcelab-archive-") {
		trigger := p.afterArchiveClone
		p.afterArchiveClone = nil
		trigger()
	}
	return err
}

func TestOfficialMergeRetainsSourceAfterLatePolicy(t *testing.T) {
	f := newNativeMergeTrial(t)
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	probe := &mergeRetentionArchiveProbe{CLI: cli}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, probe, Options{
		Root: f.root, Configuration: cfg, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
	})
	repo, storage := uuid.NewString(), uuid.NewString()
	dir := filepath.Join(f.root, storage)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(dir, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(dir, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repo, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(dir, "base.txt", "base")
	f.run(dir, "branch", "create", "feature", "--scope", "default")
	f.run(dir, "branch", "switch", "feature")
	f.commit(dir, "feature.txt", "source")
	source := f.get(dir, "feature", false)
	f.run(dir, "branch", "switch", "main")
	f.commit(dir, "target.txt", "target")
	target := f.get(dir, "main", false)
	// As in the native merge fixture, get the exact commits just written from
	// the local checkout. Remote branch listings can lag behind a push; verify
	// publication via the same exact branch-info read used at merge admission.
	assertRemoteTip := func(branch pullBranch, expected string) {
		t.Helper()
		info := f.run(dir, "--no-block", "--remote", "branch", "info", branch.ID)
		current, active := branchFromInfo(parseLoreEvents(info), branch.ID)
		if !active || !strings.EqualFold(current.Revision, expected) {
			t.Fatalf("expected %s (%s) active at %s; exact branch info returned %s", branch.Name, branch.ID, expected, info)
		}
	}
	assertRemoteTip(source, source.Latest)
	assertRemoteTip(target, target.Latest)
	pull := seedChecklistPull(t, db, seed.OwnerID, repo, target.Latest, source.Latest, source.ID, target.ID)
	probe.afterArchiveClone = func() {
		if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RetainMergeSourceBranchKey: json.RawMessage("true")}); err != nil {
			t.Fatal(err)
		}
	}
	mergePath := "/api/v1/repos/" + repo + "/pulls/" + pull + "/merge"
	rec := request(t, mux, http.MethodPost, mergePath, seed.OwnerID, map[string]any{"head_revision": source.Latest, "delete_source_branch": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("merge response %d: %s", rec.Code, rec.Body)
	}
	result := decode[pullMergeResponse](t, rec)
	if !instanceconfig.RetainMergeSourceBranch(cfg) || result.State != "merged" || result.SourceBranchDeleted ||
		!strings.Contains(result.SourceBranchDeleteError, "merge policy keeps the source branch") {
		t.Fatalf("late policy was not observed after a confirmed merge: %s", rec.Body)
	}
	assertRemoteTip(source, source.Latest)
	if strings.EqualFold(result.Revision, target.Latest) {
		t.Fatalf("merge receipt did not record a new target revision: %s", result.Revision)
	}
	assertRemoteTip(target, result.Revision)
	rec = request(t, mux, http.MethodGet, mergePath, seed.OwnerID, nil)
	if rec.Code != http.StatusOK || decode[pullMergeResponse](t, rec).Revision != result.Revision {
		t.Fatalf("reload lost successful merge receipt: %d %s", rec.Code, rec.Body)
	}
	rec = request(t, mux, http.MethodPost, mergePath, seed.OwnerID, map[string]any{"head_revision": source.Latest, "delete_source_branch": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("retry of recorded merge returned failure: %d %s", rec.Code, rec.Body)
	}
	retry := decode[pullMergeResponse](t, rec)
	if retry.State != "merged" || retry.Revision != result.Revision || retry.SourceBranchDeleted ||
		!strings.Contains(retry.SourceBranchDeleteError, "merge policy keeps the source branch") {
		t.Fatalf("retry changed the confirmed merge or archived its source: %s", rec.Body)
	}
	rec = request(t, mux, http.MethodPost, "/api/v1/repos/"+repo+"/branches/"+source.ID+"/archive", seed.OwnerID,
		map[string]string{"revision": source.Latest})
	if rec.Code != http.StatusNoContent || !strings.Contains(f.run(dir, "--remote", "branch", "info", source.ID), `"archived":true`) {
		t.Fatalf("separate manual archive was blocked: %d %s", rec.Code, rec.Body)
	}
}
