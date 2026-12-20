package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

type requiredCheckPublishProbe struct {
	lore.CLI
	beforePushAuthorization func()
}

func (probe *requiredCheckPublishProbe) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	result, err := probe.CLI.Run(ctx, dir, offline, args...)
	if err == nil && probe.beforePushAuthorization != nil && !offline && len(args) >= 4 &&
		strings.Join(args[len(args)-4:len(args)-1], " ") == "--remote branch info" {
		probe.beforePushAuthorization()
	}
	return result, err
}

type nativeMergeTrial struct {
	t                          *testing.T
	bin, home, root, remoteURL string
}

func newNativeMergeTrial(t *testing.T) nativeMergeTrial {
	t.Helper()
	cli, daemon := officialLoreBinary(t), officialLoreServerBinary(t)
	publicPort, healthPort := testfixture.LoreLoopbackPorts(t)
	supervisor, err := loreserver.New(loreserver.Config{
		Binary: daemon, DataRoot: t.TempDir(), BindHost: "127.0.0.1",
		PublicPort: publicPort, HealthPort: healthPort, LogWriter: io.Discard,
		StartTimeout: 30 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	if err := supervisor.Start(ctx); err != nil {
		t.Fatalf("start official Lore: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), supervisor.ShutdownTimeout())
		defer cancel()
		_ = supervisor.Stop(ctx)
	})
	return nativeMergeTrial{t, cli, t.TempDir(), t.TempDir(), "lore://" + supervisor.GRPCAddress() + "/owner/native-merge"}
}

func (f nativeMergeTrial) cli(dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(f.t.Context(), f.bin, append([]string{"--non-interactive", "--json"}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "HOME="+f.home, "XDG_CONFIG_HOME="+filepath.Join(f.home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(f.home, ".local", "share"))
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func (f nativeMergeTrial) run(dir string, args ...string) string {
	f.t.Helper()
	output, err := f.cli(dir, args...)
	if err != nil {
		f.t.Fatalf("Lore %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return output
}

func (f nativeMergeTrial) commit(dir, name, contents string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.run(dir, "stage", name)
	f.run(dir, "commit", "change "+name)
	f.run(dir, "push")
}

func (f nativeMergeTrial) get(dir, name string, remote bool) pullBranch {
	f.t.Helper()
	mode := "--offline"
	if remote {
		mode = "--remote"
	}
	raw := f.run(dir, mode, "branch", "list")
	for _, row := range pullBranches(parseLoreEvents(raw)) {
		if row.label() == name || row.Name == name {
			return row
		}
	}
	f.t.Fatalf("no branch %s: %s", name, raw)
	return pullBranch{}
}

func (f nativeMergeTrial) clone(name, branch string) string {
	f.t.Helper()
	dir := filepath.Join(f.root, name)
	f.run(f.root, "clone", "--branch", branch, f.remoteURL, dir)
	return dir
}

func TestOfficialRemotePlainPushRejectsMovedMergeTarget(t *testing.T) {
	f := newNativeMergeTrial(t)
	work := filepath.Join(f.root, "seed")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	f.commit(work, "base.txt", "base")
	branches := pullBranches(parseLoreEvents(f.run(work, "--remote", "branch", "list")))
	if len(branches) != 1 {
		t.Fatalf("initial branches = %+v", branches)
	}
	target := branches[0].label()
	f.run(work, "branch", "create", "feature", "--scope", "default")
	f.run(work, "branch", "switch", "feature")
	f.commit(work, "source.txt", "from feature")
	feature := f.get(work, "feature", false)
	f.run(work, "branch", "switch", target)
	f.commit(work, "target.txt", "target branch")
	base := f.get(work, target, true)
	merger := f.clone("merger", base.ID)
	f.run(merger, "--cache", "branch", "merge", "start", "--ignore-links", feature.ID, "--message", "merge feature")
	candidate := f.get(merger, target, false)
	if candidate.Latest == base.Latest || candidate.Latest == feature.Latest {
		t.Fatalf("local merge did not create a distinct revision: %+v", candidate)
	}
	// Concurrent native client advances the target after merge preparation.
	writer := f.clone("native-writer", target)
	f.commit(writer, "other.txt", "concurrent native commit")
	advanced := f.get(writer, target, false)
	_, err := f.cli(merger, "push", base.ID)
	if err == nil || advanced.Latest == base.Latest || !strings.Contains(f.run(merger, "--remote", "branch", "info", base.ID), `"latestRemote":"`+advanced.Latest+`"`) {
		t.Fatalf("plain push did not reject changed target: %v", err)
	}
}

func TestOfficialRemoteWebMergeRecordsNativeResult(t *testing.T) {
	t.Setenv("SOURCELAB_REQUIRE_RESOLVED_MERGE_THREADS", "")
	t.Setenv("SOURCELAB_REQUIRE_REFRESHED_SOURCE_APPROVAL", "")
	t.Setenv("SOURCELAB_REQUIRED_WEB_MERGE_CHECKS", "")
	t.Setenv("SOURCELAB_REQUIRE_CODE_OWNER_APPROVAL", "")
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "merge.db"))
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
	mux := http.NewServeMux()
	probe := &requiredCheckPublishProbe{CLI: cli}
	t.Setenv("SOURCELAB_MINIMUM_WEB_MERGE_APPROVALS", "1")
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	srv := RegisterWithOptions(mux, db, testUserID, probe, Options{Configuration: manager, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	projectapi.Register(mux, db, testUserID, manager)
	instanceOwnerPolicy := func() bool { return instanceconfig.RequireCodeOwnerApproval(manager) }
	var transientOwnerRead atomic.Bool
	workqueue.RegisterManagedWithMergeActions(mux, db, testUserID, true, instanceOwnerPolicy, nil, func(ctx context.Context, actor, repo, base, head, source, target string) ([]string, bool, error) {
		if transientOwnerRead.Swap(false) {
			return nil, false, errors.New("simulated transient read failure for prepared owner display")
		}
		return srv.PreparedCodeOwnerUsernames(ctx, actor, repo, base, head, source, target)
	})
	workqueue.RegisterReviewThreads(mux, db, testUserID, nil, nil)
	var afterOwnerEvidence func()
	workqueue.RegisterCodeOwnerSuggestionsWithConfiguration(mux, db, testUserID, srv.CodeOwnerUsernames, nil, instanceOwnerPolicy,
		func(ctx context.Context, actor, repo, base, head, source, target string) ([]string, bool, error) {
			names, present, err := srv.PreparedCodeOwnerUsernames(ctx, actor, repo, base, head, source, target)
			if afterOwnerEvidence != nil {
				afterOwnerEvidence()
			}
			return names, present, err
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
	repoIdentity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(repoIdentity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	codeOwner := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,username,email,password_hash,created_at) VALUES(?,'docs-owner','docs@fixture.test','hash',?)", codeOwner, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'write',?)", uuid.NewString(), repoID, codeOwner, nowTimestamp()); err != nil {
		t.Fatal(err)
	}

	f.commit(workspace, "base.txt", "base")
	f.commit(workspace, "CODEOWNERS", "/src.txt @docs-owner\n")
	target := f.get(workspace, "main", false)
	f.run(workspace, "branch", "create", "feature", "--scope", "default")
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "src.txt", "source content")
	source := f.get(workspace, "feature", false)
	f.run(workspace, "branch", "switch", target.Name)
	f.commit(workspace, "target.txt", "target content")
	target = f.get(workspace, "main", false)
	id := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_requests
		(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
			source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Web merge','','open','feature','main',?,?,?,?,?,?)`,
		id, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), source.ID, target.ID, target.Latest, source.Latest); err != nil {
		t.Fatal(err)
	}
	endpoint := "/api/v1/repos/" + repoID + "/pulls/" + id + "/merge"
	settingsPath := "/api/v1/repos/" + repoID + "/pull-settings"
	template := pullSettings{PullsEnabled: true, MinimumApprovals: 0, InvalidateApprovalsOnSourceRefresh: true, MergeMessageTemplate: "-Merge %{title} [%{source_branch} → %{target_branch}]\n\nSourceLab pull %{id}"}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, template); rec.Code != http.StatusOK {
		t.Fatalf("configure repository merge policy: %d %s", rec.Code, rec.Body)
	}
	check := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil)
	if check.Code != http.StatusOK || decode[pullMergeResponse](t, check).Reason != "Independent approvals required: 0 of 1 received." {
		t.Fatalf("approval readiness: %d %s", check.Code, check.Body)
	}
	if rec := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, nil); rec.Code != http.StatusConflict ||
		decode[pullMergeResponse](t, rec).Reason != "Independent approvals required: 0 of 1 received." {
		t.Fatalf("unapproved merge: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES (?,?,?,'read',?)`, uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	review := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_request_discussion (id,pull_request_id,author_id,body,kind,verdict,occurred_at)
		VALUES (?,?,?,'Address this before merging','review','request_changes',?)`, review, id, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	blocked := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, nil)
	if blocked.Code != http.StatusConflict || !strings.Contains(blocked.Body.String(), "requested changes") {
		t.Fatalf("blocking review did not prevent merge: %d %s", blocked.Code, blocked.Body)
	}
	if _, err := db.Exec("DELETE FROM repository_collaborators WHERE repository_id = ? AND user_id = ?", repoID, seed.OutsiderID); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodGet, endpoint, seed.OutsiderID, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("outside viewer: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec(`INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at)
		VALUES (?,?,?,'read',?)`, uuid.NewString(), repoID, seed.OutsiderID, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE pull_request_discussion SET verdict = 'approve' WHERE id = ?`, review); err != nil {
		t.Fatal(err)
	}
	if check := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); check.Code != http.StatusOK || decode[pullMergeResponse](t, check).State != "ready" {
		t.Fatalf("approved readiness: %d %s", check.Code, check.Body)
	}
	earlyThread := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_review_threads (id,pull_id,author_id,body,base,head,file_path,side,start_line,end_line,occurred_at)
VALUES (?,?,?,'Please resolve before merging',?,?,'src.txt','head',1,1,?)`, earlyThread, id, seed.OwnerID, target.Latest, source.Latest, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE teams SET require_resolved_merge_threads=TRUE WHERE id=?", seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	reset := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]bool{"require_resolved_merge_threads": false})
	settings := decode[pullSettings](t, reset)
	if reset.Code != http.StatusOK || settings.RequireResolvedMergeThreads || settings.MergeDiscussionPolicy == nil ||
		*settings.MergeDiscussionPolicy != (mergeRequirementPolicy{TeamNamespace: true, Effective: true}) {
		t.Fatalf("repository reset bypassed inherited discussion policy: %d %s", reset.Code, reset.Body)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := request(t, mux, method, endpoint, seed.OwnerID, nil)
		want := http.StatusOK
		if method == http.MethodPost {
			want = http.StatusConflict
		}
		if rec.Code != want || decode[pullMergeResponse](t, rec).Reason != unresolvedMergeDiscussionDetail {
			t.Fatalf("%s bypassed unresolved discussion: %d %s", method, rec.Code, rec.Body)
		}
	}
	if rec := request(t, mux, http.MethodPatch, "/api/v1/user/work/pulls/"+id+"/review-threads/"+earlyThread, seed.OwnerID, map[string]bool{"resolved": true}); rec.Code != http.StatusOK {
		t.Fatalf("resolve discussion before reservation: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec("UPDATE teams SET require_resolved_merge_threads=FALSE WHERE id=?", seed.TeamNamespaceID); err != nil {
		t.Fatal(err)
	}
	draftEndpoint := "/api/v1/user/work/pulls/" + id + "/draft"
	if rec := request(t, mux, http.MethodPatch, draftEndpoint, seed.OwnerID, map[string]bool{"draft": true}); rec.Code != http.StatusNoContent {
		t.Fatalf("convert to draft: %d %s", rec.Code, rec.Body)
	}
	if check := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); check.Code != http.StatusOK ||
		!strings.Contains(decode[pullMergeResponse](t, check).Reason, "Mark this draft") {
		t.Fatalf("draft merge readiness: %d %s", check.Code, check.Body)
	}
	if attempt := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, nil); attempt.Code != http.StatusConflict ||
		!strings.Contains(decode[pullMergeResponse](t, attempt).Reason, "Mark this draft") {
		t.Fatalf("draft merge was not blocked: %d %s", attempt.Code, attempt.Body)
	}
	if got := f.get(workspace, "main", true).Latest; got != target.Latest {
		t.Fatal("draft merge changed the native target")
	}
	if rec := request(t, mux, http.MethodPatch, draftEndpoint, seed.OwnerID, map[string]bool{"draft": false}); rec.Code != http.StatusNoContent {
		t.Fatalf("mark ready: %d %s", rec.Code, rec.Body)
	}
	if check := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); check.Code != http.StatusOK || decode[pullMergeResponse](t, check).State != "ready" {
		t.Fatalf("ready pull request lost earlier approval: %d %s", check.Code, check.Body)
	}
	// An ordinary native push can be reviewed on the existing PR. Refresh
	// updates only the source pin, and default policy drops stale approvals.
	refresh := strings.TrimSuffix(endpoint, "/merge") + "/refresh-source"
	prior := source.Latest
	body := map[string]string{"head_revision": prior}
	f.run(workspace, "branch", "switch", "feature")
	f.commit(workspace, "source-followup.txt", "new source content")
	source = f.get(workspace, "feature", false)
	if rec := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); rec.Code != http.StatusOK ||
		!decode[pullMergeResponse](t, rec).CanRefreshSource || decode[pullMergeResponse](t, rec).CanRefreshMirror {
		t.Fatalf("ordinary refresh not offered: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPost, refresh, seed.OutsiderID, body); rec.Code != http.StatusForbidden {
		t.Fatalf("reader unexpectedly refreshed source: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPost, refresh, seed.OwnerID, body); rec.Code != http.StatusOK ||
		decode[map[string]string](t, rec)["head_revision"] != source.Latest {
		t.Fatalf("ordinary refresh failed: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPost, refresh, seed.OwnerID, body); rec.Code != http.StatusConflict {
		t.Fatalf("stale refresh was accepted: %d %s", rec.Code, rec.Body)
	}
	if rev := f.get(workspace, "main", true).Latest; rev != target.Latest {
		t.Fatal("refresh unexpectedly advanced the native target")
	}
	if rec := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); rec.Code != http.StatusOK ||
		decode[pullMergeResponse](t, rec).Reason != "Independent approvals required: 0 of 1 received." {
		t.Fatalf("old approval counted: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]bool{"invalidate_approvals_on_source_refresh": false}); rec.Code != http.StatusOK {
		t.Fatalf("configure retained approvals: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); rec.Code != http.StatusOK ||
		decode[pullMergeResponse](t, rec).State != "ready" {
		t.Fatalf("opt-out did not keep older approval: %d %s", rec.Code, rec.Body)
	}

	teamPolicy := "/api/v1/teams/" + seed.TeamNamespaceID + "/merge-governance"
	setTeamFresh := func(enabled bool) {
		t.Helper()
		rec := request(t, mux, http.MethodPut, teamPolicy, seed.OwnerID, map[string]bool{"require_refreshed_source_approval": enabled})
		if rec.Code != http.StatusOK {
			t.Fatalf("set Team fresh-approval requirement: %d %s", rec.Code, rec.Body)
		}
	}
	verifyStaleBlocked := func() {
		t.Helper()
		get := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil)
		if get.Code != http.StatusOK || decode[pullMergeResponse](t, get).Reason != "Independent approvals required: 0 of 1 received." {
			t.Fatalf("inherited fresh approval rule was not enforced: %d %s", get.Code, get.Body)
		}
		rec := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]string{"head_revision": source.Latest})
		if rec.Code != http.StatusConflict {
			t.Fatalf("direct merge accepted the old approval: %d %s", rec.Code, rec.Body)
		}
		if f.get(workspace, "main", true).Latest != target.Latest {
			t.Fatal("inherited fresh approval check unexpectedly changed the native target")
		}
	}
	setTeamFresh(true)
	verifyStaleBlocked()
	setTeamFresh(false)
	setInstanceFresh := func(enabled string) {
		t.Helper()
		if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireRefreshedSourceApprovalKey: json.RawMessage(enabled)}); err != nil {
			t.Fatal(err)
		}
	}
	setInstanceFresh("true")
	verifyStaleBlocked()
	// The separate Code Owner checks below must remain independently observable.
	setInstanceFresh("false")

	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]bool{"require_code_owner_approval": true}); rec.Code != http.StatusOK {
		t.Fatalf("enable Code Owner approval: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "must approve this source revision") {
		t.Fatalf("old Code Owner approval passed: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]bool{"require_code_owner_approval": false}); rec.Code != http.StatusOK {
		t.Fatalf("reset Code Owner approval for existing workflow checks: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]bool{"invalidate_approvals_on_source_refresh": true}); rec.Code != http.StatusOK {
		t.Fatalf("restore fresh approvals: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec(`INSERT INTO pull_request_discussion (id,pull_request_id,author_id,body,kind,verdict,occurred_at,head_revision)
		VALUES (?,?,?,'Approved updated source','review','approve',?,?)`, uuid.NewString(), id, seed.OutsiderID, nowTimestamp(), source.Latest); err != nil {
		t.Fatal(err)
	}

	setInstanceFresh("true") // A new exact-head approval satisfies the inherited rule.

	checks := map[string]any{"required_check_contexts": []string{"ci/build"}}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OutsiderID, checks); rec.Code != http.StatusForbidden {
		t.Fatalf("read participant changed status requirements: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, checks); rec.Code != http.StatusOK {
		t.Fatalf("configure status requirements: %d %s", rec.Code, rec.Body)
	}
	report := func(revision, state string) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO revision_status_reports
		 (repository_id,revision,status_context,state,description,target_url,credential_id,updated_at)
		 VALUES (?,?,'ci/build',?,'','',?,1)
		 ON CONFLICT (repository_id,revision,status_context) DO UPDATE SET state=excluded.state`,
			repoID, revision, state, uuid.NewString()); err != nil {
			t.Fatal(err)
		}
	}
	assertBlocked := func(reason string) {
		t.Helper()
		if rec := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, nil); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), reason) {
			t.Fatalf("expected web merge blocked for %s: %d %s", reason, rec.Code, rec.Body)
		}
		if got := f.get(workspace, "main", true).Latest; got != target.Latest {
			t.Fatal("blocked web merge changed native target")
		}
	}
	report(prior, "success")
	assertBlocked("not reported")
	for state, reason := range map[string]string{"pending": "pending", "running": "running", "failure": "failed", "cancelled": "cancelled"} {
		report(source.Latest, state)
		assertBlocked(reason)
	}
	report(source.Latest, "success")
	probe.beforePushAuthorization = func() {
		var prepared string
		if err := db.QueryRow("SELECT COALESCE(merge_revision,'') FROM pull_requests WHERE id=?", id).Scan(&prepared); err != nil {
			t.Fatal(err)
		}
		if prepared != "" {
			probe.beforePushAuthorization = nil
			report(source.Latest, "failure")
		}
	}
	assertBlocked("No push was attempted")
	if probe.beforePushAuthorization != nil {
		t.Fatal("did not simulate late status update after candidate claim")
	}
	report(source.Latest, "success")

	// Start with a prepared candidate. Let both branch reads in inspection
	// finish; then add an unreported requirement during final revalidation.
	remainingBranchReads := 3
	probe.beforePushAuthorization = func() {
		remainingBranchReads--
		if remainingBranchReads == 0 {
			probe.beforePushAuthorization = nil
			if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]any{"required_check_contexts": []string{"ci/build", "ci/new-policy"}}); rec.Code != http.StatusOK {
				t.Fatalf("change policy before final authorization: %d %s", rec.Code, rec.Body)
			}
		}
	}
	assertBlocked("No push was attempted")
	if remainingBranchReads != 0 {
		t.Fatal("did not simulate concurrent policy change before final authorization")
	}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, checks); rec.Code != http.StatusOK {
		t.Fatalf("restore policy: %d %s", rec.Code, rec.Body)
	}

	for _, inherited := range []struct {
		add    func()
		remove func()
	}{
		{
			add: func() {
				if _, err := db.Exec(`INSERT INTO team_required_revision_checks (team_id,status_context) VALUES (?,'ci/team-late')`, seed.TeamNamespaceID); err != nil {
					t.Fatal(err)
				}
			},
			remove: func() {
				if _, err := db.Exec(`DELETE FROM team_required_revision_checks WHERE team_id=?`, seed.TeamNamespaceID); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			add: func() {
				if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequiredWebMergeChecksKey: json.RawMessage(`["ci/instance-late"]`)}); err != nil {
					t.Fatal(err)
				}
			},
			remove: func() {
				if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequiredWebMergeChecksKey: json.RawMessage(`[]`)}); err != nil {
					t.Fatal(err)
				}
			},
		},
	} {
		remainingBranchReads = 3
		probe.beforePushAuthorization = func() {
			remainingBranchReads--
			if remainingBranchReads == 0 {
				probe.beforePushAuthorization = nil
				inherited.add()
			}
		}
		assertBlocked("No push was attempted")
		if remainingBranchReads != 0 {
			t.Fatal("did not simulate late inherited check before final authorization")
		}
		inherited.remove()
	}

	// A thread published while policy was off must block a prepared merge if
	// the team enforces resolution before the final publication check.
	thread := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_review_threads (id,pull_id,author_id,body,base,head,file_path,side,start_line,end_line,occurred_at)
VALUES (?,?,?,'Unresolved discussion',?,?,'src.txt','head',1,1,?)`, thread, id, seed.OwnerID, target.Latest, source.Latest, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	remainingBranchReads = 3
	probe.beforePushAuthorization = func() {
		remainingBranchReads--
		if remainingBranchReads == 0 {
			probe.beforePushAuthorization = nil
			if _, err := db.Exec("UPDATE teams SET require_resolved_merge_threads=TRUE WHERE id=?", seed.TeamNamespaceID); err != nil {
				t.Fatal(err)
			}
		}
	}
	assertBlocked(unresolvedMergeDiscussionDetail)
	if remainingBranchReads != 0 {
		t.Fatal("did not simulate late discussion policy")
	}
	threadURL := "/api/v1/user/work/pulls/" + id + "/review-threads/" + thread
	if rec := request(t, mux, http.MethodPatch, threadURL, seed.OwnerID, map[string]bool{"resolved": true}); rec.Code != http.StatusOK {
		t.Fatalf("resolve discussion on prepared candidate: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodPatch, threadURL, seed.OwnerID, map[string]bool{"resolved": false}); rec.Code != http.StatusConflict {
		t.Fatalf("reopen during reservation: %d %s", rec.Code, rec.Body)
	}

	// Each scope can tighten the rule after preflight and before native
	// publication. None of these checks may move the native target.
	updateOwnerRule := func(table, id string, required bool) {
		t.Helper()
		if _, err := db.Exec("UPDATE "+table+" SET require_code_owner_approval=? WHERE id=?", required, id); err != nil {
			t.Fatal(err)
		}
	}
	for _, policy := range []struct {
		enable func()
		reset  func()
	}{
		{func() { updateOwnerRule("repositories", repoID, true) }, func() { updateOwnerRule("repositories", repoID, false) }},
		{func() { updateOwnerRule("teams", seed.TeamNamespaceID, true) }, func() { updateOwnerRule("teams", seed.TeamNamespaceID, false) }},
		{func() {
			if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireCodeOwnerApprovalKey: json.RawMessage("true")}); err != nil {
				t.Fatal(err)
			}
		}, nil},
	} {
		remainingBranchReads = 3
		probe.beforePushAuthorization = func() {
			remainingBranchReads--
			if remainingBranchReads == 0 {
				probe.beforePushAuthorization = nil
				policy.enable()
			}
		}
		assertBlocked("Code Owner policy or approvals changed")
		if remainingBranchReads != 0 {
			t.Fatal("late owner policy probe did not run")
		}
		if policy.reset != nil {
			policy.reset()
		}
	}
	var candidate string
	if err := db.QueryRow("SELECT merge_revision FROM pull_requests WHERE id=?", id).Scan(&candidate); err != nil {
		t.Fatal(err)
	}
	recoverURL := "/api/v1/user/work/pulls/" + id + "/prepared-code-owner-approval"
	approval := map[string]string{"base_revision": target.Latest, "head_revision": source.Latest, "merge_revision": candidate}
	wrong := map[string]string{"base_revision": target.Latest, "head_revision": target.Latest, "merge_revision": candidate}
	if rec := request(t, mux, http.MethodPost, recoverURL, codeOwner, wrong); rec.Code != http.StatusConflict {
		t.Fatalf("stale recovery: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec("UPDATE users SET suspended=TRUE WHERE id=?", codeOwner); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPost, recoverURL, codeOwner, approval); rec.Code != http.StatusNotFound {
		t.Fatalf("suspended recovery: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec("UPDATE users SET suspended=FALSE WHERE id=?", codeOwner); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec("UPDATE pull_requests SET state='closed' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPost, recoverURL, codeOwner, approval); rec.Code != http.StatusNotFound {
		t.Fatalf("closed recovery: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.Exec("UPDATE pull_requests SET state='open' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPost, "/api/v1/user/work/pulls/"+id+"/discussion", codeOwner,
		map[string]string{"kind": "review", "verdict": "request_changes", "head_revision": source.Latest}); rec.Code != http.StatusForbidden {
		t.Fatalf("ordinary review reopened after reservation: %d %s", rec.Code, rec.Body)
	}

	afterOwnerEvidence = func() {
		if _, err := db.Exec("DELETE FROM repository_collaborators WHERE repository_id=? AND user_id=?", repoID, codeOwner); err != nil {
			t.Fatal(err)
		}
	}
	if rec := request(t, mux, http.MethodPost, recoverURL, codeOwner, approval); rec.Code != http.StatusConflict {
		t.Fatalf("revoked after native evidence: %d %s", rec.Code, rec.Body)
	}
	afterOwnerEvidence = nil
	if _, err := db.Exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'write',?)", uuid.NewString(), repoID, codeOwner, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	otherReviewer := uuid.NewString()
	if _, err := db.Exec("INSERT INTO users(id,username,email,password_hash,created_at) VALUES(?,'other-reviewer','other@fixture.test','hash',?)", otherReviewer, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,'write',?)", uuid.NewString(), repoID, otherReviewer, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []string{otherReviewer, codeOwner} {
		rec := request(t, mux, http.MethodGet, "/api/v1/user/work/pulls/"+id+"/discussion", actor, nil)
		view := decode[struct {
			Offer       map[string]string `json:"prepared_owner_approval"`
			Unavailable bool              `json:"prepared_owner_unavailable"`
		}](t, rec)
		if rec.Code != http.StatusOK || view.Unavailable || (view.Offer != nil) != (actor == codeOwner) {
			t.Fatalf("prepared owner action offered to wrong reviewer: %d %s", rec.Code, rec.Body)
		}
		if actor == codeOwner && (view.Offer["head_revision"] != source.Latest || view.Offer["base_revision"] != target.Latest || view.Offer["merge_revision"] != candidate) {
			t.Fatal("prepared action returned mismatched revision pins")
		}
	}
	if rec := request(t, mux, http.MethodPost, recoverURL, otherReviewer, approval); rec.Code != http.StatusForbidden {
		t.Fatalf("non-owner approval: %d %s", rec.Code, rec.Body)
	}
	runOwnerBrowser(t, mux, otherReviewer, "other-reviewer", id, os.Getenv("SOURCELAB_TEST_PREPARED_OWNER_BROWSER"), "non-owner")
	transientOwnerRead.Store(true)
	if !runOwnerBrowser(t, mux, codeOwner, "docs-owner", id, os.Getenv("SOURCELAB_TEST_PREPARED_OWNER_BROWSER")) {
		if rec := request(t, mux, http.MethodPost, recoverURL, codeOwner, approval); rec.Code != http.StatusNoContent {
			t.Fatalf("pinned recovery: %d %s", rec.Code, rec.Body)
		}
	}
	if rec := request(t, mux, http.MethodPost, recoverURL, codeOwner, approval); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate recovery: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, mux, http.MethodGet, endpoint, seed.OwnerID, nil); rec.Code != http.StatusOK || decode[pullMergeResponse](t, rec).State != "pending" {
		t.Fatalf("exact recovery could not resume: %d %s", rec.Code, rec.Body)
	}

	// The old reviewed pin is rejected even with the policy off. Switching
	// it on live also rejects pinless callers, including an otherwise valid
	// retry of the already prepared candidate.
	if got := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, body); got.Code != http.StatusConflict ||
		!strings.Contains(got.Body.String(), "reviewed source revision changed") {
		t.Fatalf("stale source was accepted: %d %s", got.Code, got.Body)
	}
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireMergeHeadRevisionKey: json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	for _, input := range []any{nil, map[string]string{}} {
		if got := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, input); got.Code != http.StatusPreconditionRequired ||
			!strings.Contains(got.Body.String(), "requires head_revision") {
			t.Fatalf("missing source was accepted: %d %s", got.Code, got.Body)
		}
	}
	if got := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]string{"head_revision": "abc"}); got.Code != http.StatusBadRequest {
		t.Fatalf("malformed source accepted: %d %s", got.Code, got.Body)
	}
	if got := f.get(workspace, "main", true).Latest; got != target.Latest {
		t.Fatal("rejected requests changed the native target")
	}
	// The source refresh left the managed workspace on feature. Even a
	// remote archive cannot be issued from Lore's current branch.
	assertWorkspace := func() {
		t.Helper()
		if !hasMergeBranch(parseLoreEvents(f.run(workspace, "--offline", "branch", "list")), source.ID, source.Latest) {
			t.Fatal("the managed workspace must stay on the reviewed source")
		}
		if data, err := os.ReadFile(filepath.Join(workspace, "source-followup.txt")); err != nil || string(data) != "new source content" {
			t.Fatalf("managed workspace contents changed: %q (%v)", data, err)
		}
	}
	assertWorkspace()
	for _, test := range []struct {
		method, user string
		code         int
	}{
		{http.MethodGet, "", http.StatusUnauthorized},
		{http.MethodGet, seed.OwnerID, http.StatusOK}, {http.MethodPost, seed.OwnerID, http.StatusOK},
	} {
		rec := request(t, mux, test.method, endpoint, test.user, map[string]any{"head_revision": source.Latest, "delete_source_branch": true})
		if rec.Code != test.code {
			t.Fatalf("%s merge = %d %s", test.method, rec.Code, rec.Body)
		}
		if test.method == http.MethodPost {
			result := decode[pullMergeResponse](t, rec)
			if result.State != "merged" || !result.SourceBranchDeleted || result.SourceBranchDeleteError != "" {
				t.Fatalf("merge did not confirm the requested archive: %s", rec.Body)
			}
		}
	}
	assertWorkspace()
	archivedSource := f.run(workspace, "--remote", "branch", "info", source.ID)
	if !strings.Contains(archivedSource, `"archived":true`) || !strings.Contains(archivedSource, source.Latest) {
		t.Fatalf("merge did not archive the source branch while keeping its history: %s", archivedSource)
	}
	var state, revision string
	if err := db.QueryRow("SELECT state, merged_revision FROM pull_requests WHERE id = ?", id).Scan(&state, &revision); err != nil {
		t.Fatal(err)
	}
	if state != "merged" || !fullMergeHash(revision, 64) || revision == target.Latest || revision == source.Latest {
		t.Fatalf("stored pull state, revision = %q %q", state, revision)
	}
	for range 2 {
		rec := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]string{"head_revision": source.Latest})
		if rec.Code != http.StatusOK || decode[pullMergeResponse](t, rec).Revision != revision {
			t.Fatalf("retry = %d %s", rec.Code, rec.Body)
		}
	}
	clone := f.clone("verify", target.ID)
	history := f.run(clone, "--remote", "history", "--revision", target.ID+"@"+revision, "1")
	if !strings.Contains(history, "-Merge Web merge [feature → main]\\n\\nSourceLab pull "+id) {
		t.Fatalf("official Lore history missing the configured native message: %s", history)
	}
	for name, want := range map[string]string{"src.txt": "source content", "target.txt": "target content"} {
		got, err := os.ReadFile(filepath.Join(clone, name))
		if err != nil || string(got) != want {
			t.Fatalf("native clone %s = %s (%v)", name, got, err)
		}
	}
	if _, err := os.Stat(safeTestMergePath(f.root, id, revision)); !os.IsNotExist(err) {
		t.Fatalf("confirmed temporary workspace not removed: %v", err)
	}
	// Model a crash after native acceptance but before the SQL result was
	// finalized, followed by an ordinary native advance. The accepted merge
	// must be recognized from the target's exact history, without any replay.
	if _, err := db.Exec("UPDATE pull_requests SET state = 'open', merge_revision = merged_revision, merged_revision = NULL WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, map[string]any{"minimum_approvals": 2, "required_check_contexts": []string{"ci/recovery-not-reported"}}); rec.Code != http.StatusOK {
		t.Fatalf("update merge policy after native acceptance: %d %s", rec.Code, rec.Body)
	}
	f.commit(clone, "later.txt", "native work after merge")
	later := f.get(clone, "main", false)
	rec := request(t, mux, http.MethodPost, endpoint, seed.OwnerID, map[string]string{"head_revision": source.Latest})
	if rec.Code != http.StatusOK || decode[pullMergeResponse](t, rec).Revision != revision {
		t.Fatalf("reconcile accepted native merge after advance = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(f.run(clone, "--remote", "branch", "info", target.ID), `"latestRemote":"`+later.Latest+`"`) {
		t.Fatal("recovery rewrote the newer native target")
	}

	f.run(workspace, "branch", "switch", target.Name)
	if rec := request(t, mux, http.MethodPatch, settingsPath, seed.OwnerID, pullSettings{PullsEnabled: true, InvalidateApprovalsOnSourceRefresh: true, RequiredCheckContexts: []string{}}); rec.Code != http.StatusOK {
		t.Fatalf("reset merge policy: %d %s", rec.Code, rec.Body)
	}

	// Both branches replace the same file with different binary payloads. The
	// stock client cannot auto-resolve the conflict, and that's a no-push path.
	f.run(clone, "branch", "create", "conflict", "--scope", "default")
	f.run(clone, "branch", "switch", "conflict")
	f.commit(clone, "target.txt", "\x00conflicting source")
	conflictSource := f.get(clone, "conflict", false)
	f.run(clone, "branch", "switch", "main")
	f.commit(clone, "target.txt", "\x00conflicting target")
	conflictTarget := f.get(clone, "main", false)
	conflictID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO pull_requests
		(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
			source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Conflicting pull','','open','conflict','main',?,?,?,?,?,?)`,
		conflictID, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), conflictSource.ID, conflictTarget.ID, conflictTarget.Latest, conflictSource.Latest); err != nil {
		t.Fatal(err)
	}
	conflict := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/pulls/"+conflictID+"/merge", seed.OwnerID, map[string]string{"head_revision": conflictSource.Latest})
	if conflict.Code != http.StatusConflict || decode[pullMergeResponse](t, conflict).State != "blocked" {
		t.Fatalf("conflict merge = %d %s", conflict.Code, conflict.Body)
	}
	if !strings.Contains(f.run(clone, "--remote", "branch", "info", target.ID), `"latestRemote":"`+conflictTarget.Latest+`"`) {
		t.Fatal("conflicting merge changed native target")
	}
	var pending string
	if err := db.QueryRow("SELECT state, COALESCE(merge_revision,'') FROM pull_requests WHERE id = ?", conflictID).Scan(&state, &pending); err != nil || state != "open" || pending != "" {
		t.Fatalf("conflict mutated PR: state=%q prepared=%q (%v)", state, pending, err)
	}

}

func safeTestMergePath(root, id, revision string) string {
	return filepath.Join(root, ".sourcelab-merges", id+"-"+revision)
}
