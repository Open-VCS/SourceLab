package repoapi

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
	"github.com/google/uuid"
)

func TestClosedTwoWayReviewBaseline(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repoID, _ := insertActiveRepository(t, db, seed, "private")
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	job := mirrorjob.Job{
		ID: uuid.NewString(), Direction: mirrorpolicy.TwoWay, RepositoryID: repoID, LocalBranch: strings.Repeat("a", 32),
		IntentLocal: strings.Repeat("b", 64), IntentPeer: strings.Repeat("c", 40),
	}
	job.ReviewedPeerRevision = job.IntentPeer
	job.IntentKey = mirrorjob.ReviewIntentKey(job.ID, "", job.IntentLocal, job.IntentPeer, "")
	job.ReviewID = mirrorIdentity("review", job.IntentKey).String()
	if _, err := db.Exec(`INSERT INTO pull_requests
		(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,
		 source_branch_id,target_branch_id,base_revision,head_revision)
		VALUES (?,?,?,'Mirror','','closed','feature','main',?,?,?,?,?,?)`,
		job.ReviewID, repoID, seed.OwnerID, nowTimestamp(), nowTimestamp(), strings.Repeat("d", 32),
		job.LocalBranch, job.IntentLocal, strings.Repeat("e", 64)); err != nil {
		t.Fatal(err)
	}
	reviews := localMirrorReviews{localMirrorEndpoint{server: &Server{orm: orm}, repositoryID: repoID, branch: job.LocalBranch}}
	check := func(current string, replace bool, wantReview, wantSnapshot string) {
		t.Helper()
		closed, previous, snapshot, err := reviews.replacementBaseline(t.Context(), job, current)
		if err != nil || closed != replace || previous != wantReview || snapshot != wantSnapshot {
			t.Fatalf("unexpected replacement baseline: closed=%t review=%q snapshot=%q err=%v", closed, previous, snapshot, err)
		}
	}
	check(job.IntentLocal, false, "", "") // A closed ordinary pull is not a mirror receipt.
	if err := orm.Create(&mirrorjob.ResolutionRecord{PullID: job.ReviewID, PeerRevision: job.IntentPeer}).Error; err != nil {
		t.Fatal(err)
	}
	check(job.IntentLocal, true, "", "") // First divergence; no earlier merge to reuse.
	job.IntentPreviousReview, job.IntentPreviousPeerSnapshot = uuid.NewString(), strings.Repeat("f", 64)
	check(job.IntentLocal, true, job.IntentPreviousReview, job.IntentPreviousPeerSnapshot)
	check(strings.Repeat("0", 64), true, "", "") // A later Lore tip cannot use the old merge receipt.
	job.ReviewedPeerRevision = strings.Repeat("1", 40)
	check(job.IntentLocal, false, "", "") // Never substitute an unrelated peer revision.
}

func TestOfficialMirrorResolveKeepsIndependentChanges(t *testing.T) {
	f := newNativeMergeTrial(t)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "mirror.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	seed := seedBase(t, db)
	cli, err := lore.Open(f.bin)
	if err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	remote := strings.TrimSuffix(f.remoteURL, "/owner/native-merge")
	server := &Server{orm: orm, lore: &cli, root: f.root, remote: remote}
	mux := http.NewServeMux()
	RegisterWithOptions(mux, db, testUserID, &cli, Options{Root: f.root, RemoteBaseURL: remote})
	repoID, storageID := uuid.NewString(), uuid.NewString()
	workspace := filepath.Join(f.root, storageID)
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(workspace, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,
		lore_remote_name,provisioning_state,created_at) VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workspace, "empty", "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "common.txt"), []byte("common"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.run(workspace, "stage", "--scan", ".")
	f.run(workspace, "commit", "seed tracked empty directories")
	f.run(workspace, "push")
	shared := f.get(workspace, "main", true)
	endpoint := localMirrorEndpoint{server: server, repositoryID: repoID, branch: shared.ID, actor: seed.OwnerID, binary: f.bin, workspace: t.TempDir()}
	f.commit(workspace, "local.txt", "local only")
	local, err := endpoint.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	localDigest, err := local.Digest()
	if err != nil {
		t.Fatal(err)
	}
	peer := mirrorbridge.Snapshot{VCS: "git", Revision: strings.Repeat("a", 40), Files: []mirrorbridge.File{
		{Path: "common.txt", Data: []byte("common")}, {Path: "peer.txt", Data: []byte("peer only")},
	}}
	peerDigest, err := peer.Digest()
	if err != nil {
		t.Fatal(err)
	}
	conflict := mirrorjob.Conflict{
		Key: strings.Repeat("b", 64), CommonLocal: shared.Latest,
		Local: mirrorpolicy.Tip{Revision: local.Revision, Snapshot: localDigest},
		Peer:  mirrorpolicy.Tip{Revision: peer.Revision, Snapshot: peerDigest}, Incoming: peer,
	}
	reviews := localMirrorReviews{endpoint}
	denied := reviews
	denied.actor = seed.OutsiderID
	if _, err := denied.Ensure(ctx, conflict); err == nil {
		t.Fatal("unauthorized review succeeded")
	}
	first, err := reviews.Ensure(ctx, conflict)
	if err != nil {
		t.Fatal(err)
	}
	again, err := reviews.Ensure(ctx, conflict)
	if err != nil || first != again || first.ID == "" || first.PeerRevision != peer.Revision {
		t.Fatal(first, again, err)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM pull_requests WHERE repository_id=?", repoID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	var title, description string
	var number, sequence int64
	if err := db.QueryRow("SELECT p.title,p.description,p.work_number,r.last_pull_request_number FROM pull_requests p JOIN repositories r ON r.id=p.repository_id WHERE p.id=?", first.ID).
		Scan(&title, &description, &number, &sequence); err != nil || number != 1 || sequence != number ||
		title != "Review diverged mirror branches" || !strings.Contains(description, "Divergence does not necessarily mean the same files conflict.") {
		t.Fatalf("mirror review copy and retry: %q / %q, number=%d high-water=%d (%v)", title, description, number, sequence, err)
	}
	if rev, err := reviews.MergedRevision(ctx, first.ID); rev != "" || err != nil {
		t.Fatal(rev, err)
	}
	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+repoID+"/pulls/"+first.ID+"/merge", seed.OwnerID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("merge code %d: %s", rec.Code, rec.Body)
	}
	merged, err := reviews.MergedRevision(ctx, first.ID)
	if err != nil || merged == "" {
		t.Fatal(merged, err)
	}
	actual, err := endpoint.Read(ctx)
	if err != nil || actual.Revision != merged {
		t.Fatal(actual, err)
	}
	files := map[string]string{}
	for _, f := range actual.Files {
		blob, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(blob)
		_ = blob.Close()
		if err != nil {
			t.Fatal(err)
		}
		files[f.Path] = string(data)
	}
	if len(files) != 3 || files["local.txt"] != "local only" || files["peer.txt"] != "peer only" || files["common.txt"] != "common" {
		t.Fatalf("changes not preserved: %v", files)
	}
	// A prior expected tip has become stale. Even a caller enabling
	// overwrite at the policy layer cannot clobber the new merge.
	if _, err := endpoint.Publish(ctx, local.Revision, peer); err == nil {
		t.Fatal("stale Lore update published")
	}
	// A transport error before the real push does not move the target. A
	// lost response after the real push is recovered only by its exact tip.
	probe := &mirrorPushReceiptFixture{CLI: cli}
	server.lore = probe
	if _, err := endpoint.Publish(ctx, merged, peer); !errors.Is(err, mirrorjob.ErrLocalPushUnconfirmed) {
		t.Fatalf("unapplied push returned %v", err)
	}
	// A shared checkout retains a local head after a separate merge. Verify
	// the destination from a fresh clone rather than comparing that head.
	untouched := f.clone("verify-unapplied-push", "main")
	if tip := f.get(untouched, "main", false).Latest; tip != merged {
		t.Fatalf("failed push changed the branch: got %s, want %s", tip, merged)
	}
	wrapper := coldMirrorStageBinary(t, f.bin, merged)
	repo, _, token, err := endpoint.access(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	old, err := endpoint.pinnedRead(ctx, repo, merged)
	if err != nil {
		t.Fatal(err)
	}
	dir, cleanup, err := endpoint.pinnedClone(ctx, repo, token, endpoint.branch, merged)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	localEnv := cli.MirrorReadEnvironment(filepath.Dir(dir), "")
	_, err = mirrorbridge.LoreCandidateFromSnapshot(ctx, wrapper, dir, merged, peer, old, mirrorbridge.LoreCandidateEnvironment{Local: localEnv})
	if !errors.Is(err, mirrorbridge.ErrLoreCandidateStage) || mirrorbridge.StageDiagnostic(err).Code != 80 {
		t.Fatalf("cold offline stage did not reproduce native error 80: %v, %+v", err, mirrorbridge.StageDiagnostic(err))
	}
	if tip := f.get(untouched, "main", false).Latest; tip != merged {
		t.Fatalf("stage failure changed the branch: got %s, want %s", tip, merged)
	}
	t.Log("stock Lore reproduced error 80 with the branch unchanged")
	probe.apply = true
	recoveryEndpoint := endpoint
	recoveryEndpoint.binary = wrapper
	published, err := recoveryEndpoint.Publish(ctx, merged, peer)
	server.lore = &cli
	if err != nil || published == merged {
		t.Fatalf("cold checkout did not recover: %s: %v (%+v)", published, err, mirrorbridge.StageDiagnostic(err))
	}
	if probe.attempts != 2 {
		t.Fatalf("expected exactly one push attempt per publication, got %d", probe.attempts)
	}
	verified, err := endpoint.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := verified.Digest()
	if err != nil || digest != peerDigest || verified.Revision != published {
		t.Fatal(digest, verified, err)
	}
	dump := f.run(workspace, "--remote", "repository", "dump", "--revision", published)
	if !strings.Contains(dump, `"name":"empty/nested/"`) {
		t.Fatal("publishing the Git snapshot removed a native empty directory")
	}
	t.Log("stock Lore recovered the stage from the approved remote and published the verified candidate once")
	checkScheduledGitLoreMirror(t, f, endpoint, db, seed.OutsiderID, "")

}

func coldMirrorStageBinary(t *testing.T, native, revision string) string {
	t.Helper()
	// Simulate a checkout whose immutable cache became cold after its
	// working files and pin were verified. The wrapper changes only this
	// test's disposable clone, then runs the actual Epic binary.
	shellQuote := func(value string) string {
		return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
	}
	quotedCommand := func(name string) string {
		t.Helper()
		path, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("cold stage fixture requires %s: %v", name, err)
		}
		return shellQuote(path)
	}
	quotedNative := shellQuote(native)
	grep, mkdir, mv := quotedCommand("grep"), quotedCommand("mkdir"), quotedCommand("mv")
	wrapper := filepath.Join(t.TempDir(), "cold-stage-lore")
	proof := wrapper + ".proof"
	t.Cleanup(func() {
		if t.Failed() {
			if data, err := os.ReadFile(proof); err == nil {
				t.Logf("cold stage fixture: %s", data)
			}
		}
	})
	script := `#!/bin/sh
set -eu
proof=` + shellQuote(proof) + `
offline_stage_lacks_fragment() {
  ` + quotedNative + ` --json --offline --dry-run --no-gc --non-interactive stage --force --case rename . > .lore/cold-test.json 2>&1 || :
  ` + grep + ` -q '"tagName":"complete".*"errorCode":80[,}]' .lore/cold-test.json
}
for arg do
  if [ "$arg" = stage ]; then
    printf '%s\n' 'inspecting stock Lore stage' >> "$proof"
    exec 2>> "$proof"
    # Either clone may already be missing the required fragment. Inspect
    # actual stock Lore output before changing anything, not its cache layout.
    if offline_stage_lacks_fragment; then
      printf '%s\n' 'offline cold checkout confirmed by stock Lore' >> "$proof"
      break
    fi
    ` + mkdir + ` .lore/immutable-cold-test
    # Keep the pinned revision itself and test one shard at a time. Lore
    # can recreate a moved shard during a dry-run, so set that temporary
    # replacement aside before restoring the original after a miss.
    found=no
    for shard in .lore/immutable/index/??; do
      [ -d "$shard" ] || continue
      [ "${shard##*/}" != "` + revision[:2] + `" ] || continue
      ` + mv + ` "$shard" .lore/immutable-cold-test/
      if offline_stage_lacks_fragment; then
        found=yes
        printf '%s\n' 'removed cached shard; stock Lore confirmed missing fragment' >> "$proof"
        break
      fi
      if [ -d "$shard" ]; then
        ` + mv + ` "$shard" ".lore/immutable-cold-test/recreated-${shard##*/}"
      fi
      ` + mv + ` ".lore/immutable-cold-test/${shard##*/}" "$shard"
    done
    if [ "$found" != yes ]; then
      printf '%s\n' 'could not induce a missing fragment without removing the pinned revision shard' >> "$proof"
      exit 1
    fi
    break
  fi
done
exec ` + quotedNative + ` "$@"
`
	if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	return wrapper
}

type mirrorPushReceiptFixture struct {
	lore.CLI
	apply    bool
	attempts int
}

func (f *mirrorPushReceiptFixture) RunMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	if len(args) < 2 || args[len(args)-2] != "push" {
		return f.CLI.RunMirrorTransfer(ctx, dir, token, args...)
	}
	f.attempts++
	if f.apply {
		if err := f.CLI.RunMirrorTransfer(ctx, dir, token, args...); err != nil {
			return err
		}
	}
	return errors.New("simulated lost push response")
}

func TestOfficialMirrorReplaysLoreCommitsToGit(t *testing.T) {
	testOfficialMirrorCommitReplay(t, "push")
}

func TestOfficialMirrorReplaysGitCommitsToLore(t *testing.T) {
	testOfficialMirrorCommitReplay(t, "pull")
}

func testOfficialMirrorCommitReplay(t *testing.T, direction string) {
	t.Helper()
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "replay.db"))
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
	repoID, storage := uuid.NewString(), uuid.NewString()
	work := filepath.Join(f.root, storage)
	if err := os.Mkdir(work, 0700); err != nil {
		t.Fatal(err)
	}
	f.run(work, "repository", "create", f.remoteURL)
	identity, err := os.ReadFile(filepath.Join(work, ".lore", "id"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`,
		repoID, seed.ProjectID, storage, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	f.commit(work, "common.txt", "common")
	main := f.get(work, "main", false)
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(f.home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(f.home, ".local", "share"))
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge")})
	local := localMirrorEndpoint{server: server, repositoryID: repoID, branch: main.ID, actor: seed.OwnerID, binary: f.bin, workspace: t.TempDir()}
	checkScheduledGitLoreMirror(t, f, local, db, seed.OutsiderID, direction)
}

func checkScheduledGitLoreMirror(t *testing.T, f nativeMergeTrial, local localMirrorEndpoint, sqlDB *sql.DB, outsider, replayDirection string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("Git not installed")
	}
	ctx := t.Context()
	root := t.TempDir()
	bare := filepath.Join(root, "mirror.git")
	if err := os.Mkdir(bare, 0700); err != nil {
		t.Fatal(err)
	}
	if err := mirrorbridge.InitGitWorkspace(ctx, bare); err != nil {
		t.Fatal(err)
	}
	out, err := exec.CommandContext(ctx, git, "--exec-path").Output()
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(strings.TrimSpace(string(out)), "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Fatal(err)
	}
	delegate := &cgi.Handler{Path: backend, Root: "/", Dir: root, Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.receivepack", "GIT_CONFIG_VALUE_0=true"}}
	var srv *httptest.Server
	var objects sync.Map
	const lfsPrefix = "/mirror.git/info/lfs"

	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, token, ok := r.BasicAuth()
		if !ok || user != "mirror" || token != "disposable-test-credential" {
			w.Header().Set("WWW-Authenticate", `Basic realm="mirror fixture"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == lfsPrefix+"/objects/batch" {
			var in struct {
				Operation string
				Objects   []struct {
					OID  string
					Size int64
				}
			}
			if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Objects) != 1 {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			p := in.Objects[0]
			_, exists := objects.Load(p.OID)
			actions := map[string]any{}
			switch in.Operation {
			case "download":
				if !exists {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				actions["download"] = map[string]string{"href": srv.URL + lfsPrefix + "/data/" + p.OID}
			case "upload":
				if !exists {
					actions["upload"] = map[string]string{"href": srv.URL + lfsPrefix + "/data/" + p.OID}
				}
			default:
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"objects": []any{
				map[string]any{"oid": p.OID, "size": p.Size, "actions": actions},
			}})
			return
		}
		if oid, ok := strings.CutPrefix(r.URL.Path, lfsPrefix+"/data/"); ok {
			if r.Method == http.MethodPut {
				data, err := io.ReadAll(io.LimitReader(r.Body, 65536)) // fixture only; tiny text objects
				sum := sha256.Sum256(data)
				if err != nil || hex.EncodeToString(sum[:]) != oid {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				objects.Store(oid, data)
				return
			}
			data, ok := objects.Load(oid)
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(data.([]byte))
			return
		}

		delegate.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	ca := filepath.Join(root, "trusted.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := mirrorbridge.GitHTTPSRemote{URL: srv.URL + "/mirror.git", AllowedOrigin: srv.URL, Branch: "main", Username: "mirror", Password: "disposable-test-credential", CAFile: ca}
	secretPath := filepath.Join(root, "git.token")
	if err := os.WriteFile(secretPath, []byte(cfg.Password), 0600); err != nil {
		t.Fatal(err)
	}
	otherPeer := uuid.NewString()
	operator := &mirrorconfig.Config{WorkspaceRoot: root, Peers: []mirrorconfig.Peer{
		{ID: "fixture", Label: "Test Git", Kind: "git", RepositoryID: local.repositoryID,
			URL: cfg.URL, AllowedOrigin: cfg.AllowedOrigin, Branch: cfg.Branch, Username: cfg.Username, SecretFile: secretPath, CAFile: cfg.CAFile},
		{ID: "not-yours", Label: "Other", Kind: "git", RepositoryID: otherPeer, Branch: "other"},
	}}
	if replayDirection == "push" {
		fresh := operator.Peers[0]
		fresh.ID, fresh.Label, fresh.Branch = "fresh-replay", "Empty Git branch", "from-lore"
		operator.Peers = append(operator.Peers, fresh)
	}

	db := local.server.orm
	mux := http.NewServeMux()
	var runner mirrorjob.Runner
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	allowReplay := func(enabled string) {
		t.Helper()
		if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.MirrorCommitReplayKey: json.RawMessage(enabled)}); err != nil {
			t.Fatal(err)
		}
	}
	RegisterWithOptions(mux, sqlDB, testUserID, local.server.lore, Options{
		Root: local.server.root, RemoteBaseURL: local.server.remote, Mirrors: operator, MirrorBinary: local.binary, Configuration: config,
		SetMirrorRunner: func(r mirrorjob.Runner) { runner = r },
	})
	worker, cancelWorker := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); runner.Run(worker, func(err error) { t.Error(err) }) }()
	t.Cleanup(func() { cancelWorker(); <-done })
	workqueue.RegisterManaged(mux, sqlDB, testUserID, true, nil)
	path := "/api/v1/repos/" + local.repositoryID + "/mirrors"
	if rec := request(t, mux, http.MethodGet, path, outsider, nil); rec.Code != http.StatusForbidden {
		t.Fatal(rec.Code)
	}
	if rec := request(t, mux, http.MethodGet, path, local.actor, nil); rec.Code != http.StatusOK ||
		strings.Contains(rec.Body.String(), cfg.URL) || strings.Contains(rec.Body.String(), cfg.Password) || strings.Contains(rec.Body.String(), "not-yours") {
		t.Fatalf("peer settings exposed private operator data: %d %s", rec.Code, rec.Body)
	}
	in := map[string]any{"local_branch": local.branch, "peer_ref": "not-yours", "direction": "two_way",
		"interval_minutes": 60, "enabled": true}
	if rec := request(t, mux, http.MethodPost, path, local.actor, in); rec.Code != http.StatusConflict {
		t.Fatal(rec.Code)
	}
	in["peer_ref"] = "fixture"
	in["overwrite"] = true
	if rec := request(t, mux, http.MethodPost, path, local.actor, in); rec.Code != http.StatusUnprocessableEntity {
		t.Fatal(rec.Code)
	}
	in["overwrite"] = false
	tracked := f.clone("scheduled-git-lfs-seed", "main")
	f.commit(tracked, ".gitattributes", "*.txt filter=lfs diff=lfs merge=lfs -text\n")

	created := request(t, mux, http.MethodPost, path, local.actor, in)
	if created.Code != http.StatusCreated {
		t.Fatalf("create mirror returned %d %s", created.Code, created.Body)
	}
	job := decode[mirrorView](t, created)
	last := int64(0)
	finishWithin := func(status string, queue bool, timeout time.Duration, requireLaterRun bool) mirrorjob.Job {
		t.Helper()
		if queue {
			rec := request(t, mux, http.MethodPost, path+"/"+job.ID+"/run", local.actor, nil)
			if rec.Code != http.StatusAccepted {
				t.Fatalf("run returned %d %s", rec.Code, rec.Body)
			}
		}
		until := time.Now().Add(timeout)
		for time.Now().Before(until) {
			var got mirrorjob.Job
			if err := db.First(&got, "id=?", job.ID).Error; err != nil {
				t.Fatal(err)
			}
			if (got.LastRun > last || !requireLaterRun && got.LastRun == last && got.NextDue > time.Now().Unix()) && got.LeaseUntil == 0 {
				if got.Status != status {
					t.Fatalf("want %s, job=%+v", status, got)
				}
				last = got.LastRun
				return got
			}
			time.Sleep(30 * time.Millisecond)
		}
		t.Fatalf("mirror did not reach %s", status)
		return mirrorjob.Job{}
	}
	finish := func(status string, queue bool) mirrorjob.Job {
		return finishWithin(status, queue, 15*time.Second, false)
	}
	run := func(status string) mirrorjob.Job { return finish(status, true) }
	finish("synced", false) // startup worker creates previously absent Git branch
	if out, err := exec.CommandContext(ctx, git, "--git-dir", bare, "show", "refs/heads/main:common.txt").Output(); err != nil ||
		!strings.HasPrefix(string(out), "version https://git-lfs.github.com/spec/v1\n") {
		t.Fatalf("real SourceLab worker did not publish an LFS pointer: %s %v", out, err)
	}
	if replayDirection == "push" {
		// Turn on Labs and the per-mapping mode through the same APIs used by
		// instance operators and repository admins. The existing synced pair is
		// the anchor; no rewriting of past snapshot commits.
		jobPath := path + "/" + job.ID
		patchReplay := func(direction string, replay, overwrite bool, want int) {
			t.Helper()
			if got := request(t, mux, http.MethodPatch, jobPath, local.actor, map[string]any{"direction": direction, "replay": replay, "overwrite": overwrite}); got.Code != want {
				t.Fatalf("replay mapping %d: %s", got.Code, got.Body)
			}
		}
		patchReplay("push", true, false, 422)
		allowReplay("true")
		patchReplay("two_way", true, false, 422)
		patchReplay("push", true, true, 422)
		patchReplay("push", true, false, 200)
		anchor := finish("replay_baseline_saved", false)
		if anchor.ReplayPeer == "" || !anchor.Replay {
			t.Fatalf("missing replay anchor: %+v", anchor)
		}

		replayWriter := f.clone("replay-writer", "main")
		f.commit(replayWriter, "replay-one.txt", "first replay LFS payload")
		f.commit(replayWriter, "replay-two.md", "second replay ordinary blob")
		f.commit(replayWriter, "replay-one.txt", "third replay LFS payload")
		doneReplay := run("synced")
		if doneReplay.ReplayPeer == anchor.ReplayPeer || doneReplay.ReplayCandidate != "" {
			t.Fatalf("invalid replay completion: %+v", doneReplay)
		}
		replayGit := func(args ...string) string {
			t.Helper()
			out, err := exec.CommandContext(ctx, git, append([]string{"--git-dir", bare}, args...)...).CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		wantTitles := "change replay-one.txt\nchange replay-two.md\nchange replay-one.txt"
		if got := replayGit("log", "--reverse", "--format=%s", anchor.ReplayPeer+".."+doneReplay.ReplayPeer); got != wantTitles {
			t.Fatalf("replayed titles/order: %q", got)
		}
		revs := strings.Fields(replayGit("rev-list", "--reverse", anchor.ReplayPeer+".."+doneReplay.ReplayPeer))
		if len(revs) != 3 || replayGit("show", revs[1]+":replay-two.md") != "second replay ordinary blob" {
			t.Fatalf("wrong sequence: %v", revs)
		}
		for index, value := range map[int]string{0: "first replay LFS payload", 2: "third replay LFS payload"} {
			hash := sha256.Sum256([]byte(value))
			oid := hex.EncodeToString(hash[:])
			got, ok := objects.Load(oid)
			if !ok || string(got.([]byte)) != value || !strings.Contains(replayGit("show", revs[index]+":replay-one.txt"), "oid sha256:"+oid) {
				t.Fatalf("missing LFS object at replay commit %d", index)
			}
		}

		// Emulate a process crash after the target CAS but before DB completion.
		// The existing exact reviewed endpoint must be adopted; not replayed.
		if err := db.Model(&mirrorjob.Job{}).Where("id=?", job.ID).Updates(map[string]any{
			"common_local_revision": anchor.CommonLocalRevision, "common_snapshot": anchor.CommonSnapshot,
			"replay_peer": anchor.ReplayPeer, "replay_candidate": doneReplay.ReplayPeer, "replay_source": doneReplay.CommonLocalRevision, "replay_digest": doneReplay.CommonSnapshot,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if recovered := run("synced"); recovered.ReplayPeer != doneReplay.ReplayPeer || recovered.ReplayCandidate != "" {
			t.Fatalf("publication not recovered: %+v", recovered)
		}
		if unchanged := run("synced"); unchanged.ReplayPeer != doneReplay.ReplayPeer || replayGit("rev-parse", "refs/heads/main") != doneReplay.ReplayPeer {
			t.Fatal("no-op replay changed destination")
		}
		allowReplay("false")
		run("replay_unavailable")
		allowReplay("true")
		patchReplay("push", false, false, 200)
		finish("synced", false)

		if deleted := request(t, mux, http.MethodDelete, jobPath, local.actor, nil); deleted.Code != http.StatusNoContent {
			t.Fatalf("remove verified mapping: %d %s", deleted.Code, deleted.Body)
		}
		freshInput := map[string]any{"local_branch": local.branch, "peer_ref": "fresh-replay",
			"direction": "push", "replay": true, "enabled": true, "interval_minutes": 60}
		fresh := request(t, mux, http.MethodPost, path, local.actor, freshInput)
		if fresh.Code != http.StatusCreated {
			t.Fatalf("create empty-target replay: %d %s", fresh.Code, fresh.Body)
		}
		job = decode[mirrorView](t, fresh)
		last = 0
		firstReplay := finish("synced", false)
		freshTitles := replayGit("log", "--format=%s", "refs/heads/from-lore")
		if firstReplay.ReplayPeer == "" || firstReplay.ReplayCandidate != "" ||
			!strings.HasPrefix(freshTitles, "change replay-one.txt\nchange replay-two.md\nchange replay-one.txt\n") ||
			!strings.Contains(freshTitles, "\nchange common.txt") ||
			replayGit("rev-list", "--count", "--max-parents=0", "refs/heads/from-lore") != "1" {
			t.Fatalf("missing linear history on empty Git destination: titles=%q job=%+v", freshTitles, firstReplay)
		}

		f.run(replayWriter, "branch", "create", "replay-merge-test", "--scope", "default")
		f.run(replayWriter, "branch", "switch", "replay-merge-test")
		f.commit(replayWriter, "replay-side.md", "merged feature side")
		feature := f.get(replayWriter, "replay-merge-test", false)
		f.run(replayWriter, "branch", "switch", "main")
		f.commit(replayWriter, "replay-main.md", "merged main side")
		f.run(replayWriter, "--cache", "branch", "merge", "start", "--ignore-links", feature.ID, "--message", "do not flatten this Lore merge")
		f.run(replayWriter, "push")
		paused := run("replay_ancestry_unavailable")
		if paused.ReplayCandidate != "" || replayGit("rev-parse", "refs/heads/from-lore") != firstReplay.ReplayPeer {
			t.Fatal("unsupported Lore merge changed the Git target")
		}

		return
	}

	if replayDirection == "pull" {
		allowReplay("true")
		jobPath := path + "/" + job.ID
		req := map[string]any{"direction": "pull", "replay": true, "overwrite": false}
		if rec := request(t, mux, http.MethodPatch, jobPath, local.actor, req); rec.Code != http.StatusOK {
			t.Fatalf("enable reverse replay: %d %s", rec.Code, rec.Body)
		}
		anchor := finish("replay_baseline_saved", false)
		runGit := func(args ...string) string {
			t.Helper()
			// This local fixture writes raw Git LFS pointers and seeds the test
			// HTTPS LFS server below. Never let runner-installed Git LFS rewrite
			// the fixture or try to download objects during worktree checkout.
			opts := []string{"-c", "filter.lfs.process=", "-c", "filter.lfs.smudge=", "-c", "filter.lfs.clean=", "-c", "filter.lfs.required=false"}
			cmd := exec.CommandContext(ctx, git, append(opts, args...)...)
			cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
			return strings.TrimSpace(string(out))
		}
		writer := filepath.Join(root, "git-replay-writer")
		runGit("--git-dir", bare, "worktree", "add", writer, "main")
		commitGit := func(file, content, title string) {
			t.Helper()
			if err := os.WriteFile(filepath.Join(writer, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			runGit("-C", writer, "add", "--", file)
			runGit("-C", writer, "-c", "user.name=Git replay fixture", "-c", "user.email=replay@example.test", "commit", "-m", title)
		}
		commitGitLFS := func(payload, title string) {
			t.Helper()
			sum := sha256.Sum256([]byte(payload))
			oid := hex.EncodeToString(sum[:])
			objects.Store(oid, []byte(payload))
			commitGit("reverse-lfs.txt", fmt.Sprintf("version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, len(payload)), title)
		}
		commitGitLFS("intermediate Git LFS payload", "--first Git replay")
		commitGit("reverse.md", "ordinary Git blob", "second Git replay")
		commitGitLFS("final Git LFS payload", "third Git replay")
		published := run("synced")
		if published.CommonLocalRevision == anchor.CommonLocalRevision || published.ReplayPeer == anchor.ReplayPeer || published.ReplayCandidate != "" {
			t.Fatalf("reverse replay did not advance both anchors: %+v", published)
		}
		_, base, token, err := local.access(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		nativeHistory, err := local.server.runMirrorLore(ctx, base, token, false, "--remote", "history", "--revision", local.branch+"@"+published.CommonLocalRevision, "4")
		if err != nil {
			t.Fatal(err)
		}
		replayRange, err := local.replayRange(ctx, anchor.CommonLocalRevision, published.CommonLocalRevision)
		if err != nil || len(replayRange) != 3 || replayRange[0].Message != "--first Git replay" || replayRange[1].Message != "second Git replay" || replayRange[2].Message != "third Git replay" {
			t.Fatalf("wrong reverse replay titles/order: %+v %v (history=%+v)", replayRange, err, nativeHistory)
		}
		// This branch uses the genuine Git HTTP/LFS replay, not the test
		// author's attribution. The published pins must be independently
		// readable by the same parser used for repository Activity.
		var nativeID string
		if err := sqlDB.QueryRow("SELECT lore_repository_id FROM repositories WHERE id=?", local.repositoryID).Scan(&nativeID); err != nil {
			t.Fatal(err)
		}
		activityEvents := replayFixtureActivityEvidence(t, nativeHistory)
		activityRows, err := readActivityHistoryPage(activityEvents, nativeID, published.CommonLocalRevision)
		if err != nil {
			t.Fatalf("actual replay history was not Activity-readable: %v", err)
		}
		for _, revision := range replayRange {
			if nativeRow, ok := activityRows[revision.ID]; !ok || nativeRow.millis <= 0 {
				t.Fatalf("missing native revision fed by genuine Git replay: %s", revision.ID)
			}
		}
		for _, check := range []struct{ pin, file, want string }{
			{replayRange[0].ID, "reverse-lfs.txt", "intermediate Git LFS payload"},
			{replayRange[1].ID, "reverse.md", "ordinary Git blob"},
			{published.CommonLocalRevision, "reverse-lfs.txt", "final Git LFS payload"},
		} {
			snapshot, cleanup, err := local.replaySnapshot(ctx, check.pin)
			if err != nil {
				t.Fatal(err)
			}
			var data string
			for _, file := range snapshot.Files {
				if file.Path != check.file {
					continue
				}
				reader, err := file.Open()
				if err != nil {
					t.Fatal(err)
				}
				raw, err := io.ReadAll(reader)
				_ = reader.Close()
				if err != nil {
					t.Fatal(err)
				}
				data = string(raw)
			}
			cleanup()
			if data != check.want {
				t.Fatalf("native replay content %s = %q", check.file, data)
			}
		}
		if err := db.Model(&mirrorjob.Job{}).Where("id=?", job.ID).Updates(map[string]any{
			"common_local_revision": anchor.CommonLocalRevision, "common_snapshot": anchor.CommonSnapshot, "replay_peer": anchor.ReplayPeer,
			"replay_candidate": published.CommonLocalRevision, "replay_source": published.ReplayPeer, "replay_digest": published.CommonSnapshot,
		}).Error; err != nil {
			t.Fatal(err)
		}
		if after := run("synced"); after.CommonLocalRevision != published.CommonLocalRevision || after.ReplayCandidate != "" {
			t.Fatalf("reverse publication receipt was not adopted: %+v", after)
		}
		if after := run("synced"); after.CommonLocalRevision != published.CommonLocalRevision || after.ReplayPeer != published.ReplayPeer {
			t.Fatalf("reverse replay duplicated native commits: %+v", after)
		}
		// Stock Lore allows meaningful staged changes; never collapse a
		// Git empty commit or pretend its independently pinned title exists.
		commitGit("reverse-stage-only.md", "must remain unpublished", "Git edit before an unsupported commit")
		runGit("-C", writer, "-c", "user.name=Git replay fixture", "-c", "user.email=replay@example.test", "commit", "--allow-empty", "-m", "empty Git commit")
		if after := run("replay_no_file_changes"); after.CommonLocalRevision != published.CommonLocalRevision || after.ReplayCandidate != "" ||
			!strings.Contains(f.run(base, "--remote", "branch", "info", local.branch), `"latestRemote":"`+published.CommonLocalRevision+`"`) {
			t.Fatalf("unsupported empty Git revision moved Lore: %+v", after)
		}
		concurrent := f.clone("reverse-native-writer", local.branch)
		f.commit(concurrent, "local-only.md", "native writer advanced target")
		advanced := f.get(concurrent, "main", false).Latest
		if after := run("replay_target_diverged"); after.CommonLocalRevision != published.CommonLocalRevision || after.ReplayCandidate != "" ||
			!strings.Contains(f.run(base, "--remote", "branch", "info", local.branch), `"latestRemote":"`+advanced+`"`) {
			t.Fatalf("reverse replay altered an independently advanced Lore target: %+v", after)
		}
		return
	}

	gitSide := func(newName string) {
		t.Helper()
		ep, close, err := mirrorjob.OpenGitEndpoint(ctx, root, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer close()
		val, err := ep.Read(ctx)
		if err != nil || val == nil {
			t.Fatal(val, err)
		}
		if newName != "" {
			val.Files = append(val.Files, mirrorbridge.File{Path: newName, Data: []byte(newName)})
			if newName == "git-second.txt" {
				for i := range val.Files {
					if val.Files[i].Path == "common.txt" {
						val.Files[i] = mirrorbridge.File{Path: val.Files[i].Path, Executable: val.Files[i].Executable, Data: []byte("peer conflict")}
					}
				}
			}
			if newName == "peer-after-review.txt" {
				// Only Git changes this file. Lore already has its first
				// version through the previous mirror review.
				for i, file := range val.Files {
					if file.Path == "git-second.txt" {
						val.Files[i] = mirrorbridge.File{Path: file.Path, Executable: file.Executable, Data: []byte("later Git version")}
					}
				}
			}
			if _, err := ep.Publish(ctx, val.Revision, *val); err != nil {
				t.Fatal(err)
			}
		} else {
			got := map[string]string{}
			for _, file := range val.Files {
				blob, err := file.Open()
				if err != nil {
					t.Fatal(err)
				}
				raw, err := io.ReadAll(blob)
				_ = blob.Close()
				if err != nil {
					t.Fatal(err)
				}
				got[file.Path] = string(raw)
			}
			if got["common.txt"] != "local conflict" {
				t.Fatalf("native conflict resolution not propagated: %v", got)
			}
			for _, name := range []string{"git-incoming.md", "local-second.txt", "git-second.txt", "peer-after-review.txt", "peer-after-repair.txt"} {
				want := name
				if name == "git-second.txt" {
					want = "later Git version"
				}
				if got[name] != want {
					t.Fatalf("missing resolved change %s in Git: %v", name, got)
				}
			}
		}
	}
	// Rehearse an existing pull mirror switching to Lore-first without
	// deleting its mapping or resetting its common snapshot.
	editMapping := func(direction string) {
		t.Helper()
		rec := request(t, mux, http.MethodPatch, path+"/"+job.ID, local.actor, map[string]any{
			"direction": direction, "overwrite": false, "interval_minutes": 1, "enabled": true,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("edit mirror returned %d %s", rec.Code, rec.Body)
		}
		edited := decode[mirrorView](t, rec)
		if edited.ID != job.ID || edited.LocalBranch != local.branch || edited.PeerBranch != cfg.Branch ||
			string(edited.Direction) != direction || edited.Overwrite || !edited.Enabled {
			t.Fatalf("mapping changed unexpectedly: %+v", edited)
		}
		finish("synced", false)
	}
	editMapping("pull")
	gitSide("old-pull.md")
	prior := run("synced")
	loreWriter := f.clone("cutover-lore-writer", "main")
	f.commit(loreWriter, "lore-first.md", "authored in Lore")
	// The sides are already different. Without the existing checkpoint,
	// this edit would open a conflict instead of exporting the Lore push.
	editMapping("two_way")
	gitOutput := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, git, append([]string{"-C", dir,
			"-c", "user.name=Mirror fixture", "-c", "user.email=fixture@example.invalid",
			"-c", "commit.gpgSign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_LFS_SKIP_SMUDGE=1",
			"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("Git %v: %v: %s", args, err, out)
		}
		return string(out)
	}
	if got := gitOutput(bare, "show", "refs/heads/main:lore-first.md"); got != "authored in Lore" {
		t.Fatalf("Lore change not exported: %q", got)
	}
	if got := gitOutput(bare, "show", "refs/heads/main:old-pull.md"); got != "old-pull.md" {
		t.Fatalf("existing pull mirror content lost: %q", got)
	}
	// Simulate a contributor branch and real two-parent PR merge on the
	// destination. The mirror itself still fetches through authenticated TLS.
	contributor := filepath.Join(root, "contributor")
	gitOutput(root, "clone", "-b", "main", bare, contributor)
	gitOutput(contributor, "checkout", "-b", "contributor-change")
	if err := os.WriteFile(filepath.Join(contributor, "git-incoming.md"), []byte("git-incoming.md"), 0600); err != nil {
		t.Fatal(err)
	}
	gitOutput(contributor, "add", "--", "git-incoming.md")
	gitOutput(contributor, "commit", "-m", "contributor change")
	gitOutput(contributor, "checkout", "main")
	gitOutput(contributor, "merge", "--no-ff", "-m", "merge contributor PR", "contributor-change")
	if fields := strings.Fields(gitOutput(contributor, "rev-list", "--parents", "-n", "1", "HEAD")); len(fields) != 3 {
		t.Fatalf("expected a two-parent Git merge: %v", fields)
	}
	gitOutput(contributor, "push", "origin", "main")
	// Wait for the configured one-minute schedule rather than Sync now.
	pulled := finishWithin("synced", false, 100*time.Second, true)
	fresh := f.clone("scheduled-local-writer", "main")
	for name, want := range map[string]string{
		"old-pull.md": "old-pull.md", "lore-first.md": "authored in Lore", "git-incoming.md": "git-incoming.md",
	} {
		got, err := os.ReadFile(filepath.Join(fresh, name))
		if err != nil || string(got) != want {
			t.Fatalf("native checkout %s = %q, want %q: %v", name, got, want, err)
		}
	}
	if pulled.CommonLocalRevision == prior.CommonLocalRevision ||
		pulled.CommonLocalRevision != f.get(fresh, "main", false).Latest {
		t.Fatalf("scheduled import did not advance to the verified Lore tip: %+v", pulled)
	}
	t.Log("existing pull mapping switched to two-way; native Lore file reached Git, then the scheduled worker imported a real two-parent Git merge")
	setCommitCap := func(limit string) {
		t.Helper()
		if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{
			instanceconfig.PullMaxCommitsKey: json.RawMessage(limit),
		}); err != nil {
			t.Fatal(err)
		}
	}
	setCommitCap("20") // exercise verified native candidate creation as well as refresh
	f.commit(fresh, "local-second.txt", "local-second.txt")
	f.commit(fresh, "common.txt", "local conflict")
	gitSide("git-second.txt")
	pending := run("awaiting_resolution")
	if pending.ReviewID == "" || pending.CommonLocalRevision != pulled.CommonLocalRevision {
		t.Fatal(pending)
	}
	if retry := run("awaiting_resolution"); retry.ReviewID != pending.ReviewID {
		t.Fatal(retry)
	}
	pullPath := "/api/v1/repos/" + local.repositoryID + "/pulls/" + pending.ReviewID
	// Both sides edited the same file: no automatic merge is allowed.
	if rec := request(t, mux, http.MethodPost, pullPath+"/merge", local.actor, nil); rec.Code != http.StatusConflict {
		t.Fatalf("unresolved file conflict merged: %d %s", rec.Code, rec.Body)
	}
	branch := "mirror-sync-" + pending.IntentKey[:12]
	resolver := f.clone("actual-conflict-resolver", branch)
	// Contributor chooses the local version for the conflicting file. The
	// other independently authored additions remain available for merging.
	f.commit(resolver, "common.txt", "local conflict")
	if rec := request(t, mux, http.MethodGet, pullPath+"/merge", local.actor, nil); rec.Code != http.StatusOK ||
		!decode[pullMergeResponse](t, rec).CanRefreshMirror {
		t.Fatalf("cannot find refresh action: %d %s", rec.Code, rec.Body)
	}
	if _, err := sqlDB.Exec("UPDATE repositories SET minimum_pull_approvals=1 WHERE id=?", local.repositoryID); err != nil {
		t.Fatal(err)
	}
	if _, err := sqlDB.Exec("INSERT INTO repository_collaborators (id,repository_id,user_id,role,created_at) VALUES (?,?,?,'write',?)",
		uuid.NewString(), local.repositoryID, outsider, nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	var oldPin string
	if err := sqlDB.QueryRow("SELECT head_revision FROM pull_requests WHERE id=?", pending.ReviewID).Scan(&oldPin); err != nil {
		t.Fatal(err)
	}
	discussion := "/api/v1/user/work/pulls/" + pending.ReviewID + "/discussion"
	approve := func(pin string, want int) {
		t.Helper()
		if r := request(t, mux, http.MethodPost, discussion, outsider, map[string]any{"kind": "review", "verdict": "approve", "body": "", "head_revision": pin}); r.Code != want {
			t.Fatalf("review expected %d got %d %s", want, r.Code, r.Body)
		}
	}
	approve(oldPin, http.StatusCreated)
	setVersionCap := func(limit string) {
		t.Helper()
		if _, err := config.Update(config.Snapshot().Revision, map[string]json.RawMessage{
			instanceconfig.PullMaxComparisonVersionsKey: json.RawMessage(limit),
		}); err != nil {
			t.Fatal(err)
		}
	}
	setVersionCap("1")
	if blocked := request(t, mux, http.MethodPost, pullPath+"/refresh-mirror", local.actor, nil); blocked.Code != http.StatusConflict ||
		!strings.Contains(blocked.Body.String(), "instance limit of 1 diff version") {
		t.Fatalf("mirror cap rejection: %d %s", blocked.Code, blocked.Body)
	}
	var unchanged string
	if err := sqlDB.QueryRow("SELECT head_revision FROM pull_requests WHERE id=?", pending.ReviewID).Scan(&unchanged); err != nil || unchanged != oldPin {
		t.Fatalf("mirror cap changed current pin: %q %v", unchanged, err)
	}
	setCommitCap("1")
	if denied := request(t, mux, http.MethodPost, pullPath+"/refresh-mirror", local.actor, nil); denied.Code != http.StatusConflict ||
		!strings.Contains(denied.Body.String(), "source-only commits") {
		t.Fatalf("mirror commits cap rejection: %d %s", denied.Code, denied.Body)
	}
	if err := sqlDB.QueryRow("SELECT head_revision FROM pull_requests WHERE id=?", pending.ReviewID).Scan(&unchanged); err != nil || unchanged != oldPin {
		t.Fatalf("mirror commits cap changed current pin: %q %v", unchanged, err)
	}
	if retry := run("awaiting_resolution"); retry.ReviewID != pending.ReviewID || retry.CommonLocalRevision != pending.CommonLocalRevision {
		t.Fatalf("scheduled job bypassed the capped resolution: %+v", retry)
	}
	setVersionCap("2")
	setCommitCap("2")
	refresh := request(t, mux, http.MethodPost, pullPath+"/refresh-mirror", local.actor, nil)
	if refresh.Code != http.StatusOK {
		t.Fatalf("refresh failed: %d %s", refresh.Code, refresh.Body)
	}
	status := decode[pullMergeResponse](t, refresh)
	if status.HeadRevision == "" || status.Reason != "Independent approvals required: 0 of 1 received." {
		t.Fatal(status)
	}
	if noOp := request(t, mux, http.MethodPost, pullPath+"/refresh-mirror", local.actor, nil); noOp.Code != http.StatusOK ||
		decode[pullMergeResponse](t, noOp).HeadRevision != status.HeadRevision {
		t.Fatalf("same-pin mirror refresh should no-op at cap: %d %s", noOp.Code, noOp.Body)
	}
	approve(oldPin, http.StatusConflict)
	approve(status.HeadRevision, http.StatusCreated)
	rec := request(t, mux, http.MethodPost, pullPath+"/merge", local.actor, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("scheduled conflict merge: %d %s", rec.Code, rec.Body)
	}
	versionsResponse := request(t, mux, http.MethodGet, "/api/v1/user/work/pulls/"+pending.ReviewID+"/comparison-versions", local.actor, nil)
	if versionsResponse.Code != http.StatusOK {
		t.Fatalf("merged mirror versions: %d %s", versionsResponse.Code, versionsResponse.Body)
	}
	versions := decode[struct{ Versions []pullversion.Version }](t, versionsResponse).Versions
	if len(versions) != 2 || versions[0].Reason != pullversion.MirrorUpdated || versions[0].Head != status.HeadRevision ||
		versions[1].Reason != pullversion.Opened || versions[1].Head != oldPin || versions[1].Base != versions[0].Base {
		t.Fatalf("incorrect mirror comparison versions: %+v", versions)
	}
	// The reviewed Git pin is no longer current when the scheduled
	// worker resumes. It must never publish the old resolution over the
	// new peer commit or link back to the already merged PR.
	gitSide("peer-after-review.txt")
	latePeer := strings.TrimSpace(gitOutput(bare, "rev-parse", "refs/heads/main"))
	mergedPin := f.get(fresh, "main", true).Latest
	if !fullMergeHash(mergedPin, 64) {
		t.Fatalf("expected original merge on Lore, got %q", mergedPin)
	}
	followup := run("awaiting_resolution")
	if followup.ReviewID == "" || followup.ReviewID == pending.ReviewID || followup.IntentLocal != mergedPin ||
		followup.ReviewedPeerRevision != latePeer || followup.CommonLocalRevision != pulled.CommonLocalRevision ||
		f.get(fresh, "main", true).Latest != mergedPin ||
		strings.TrimSpace(gitOutput(bare, "rev-parse", "refs/heads/main")) != latePeer {
		t.Fatalf("new review did not preserve both tips and the last common base: %+v", followup)
	}
	var oldState, oldMerge string
	if err := sqlDB.QueryRow("SELECT state,merged_revision FROM pull_requests WHERE id=?", pending.ReviewID).
		Scan(&oldState, &oldMerge); err != nil || oldState != "merged" || oldMerge != mergedPin {
		t.Fatalf("original review changed: %s %s %v", oldState, oldMerge, err)
	}
	if retry := run("awaiting_resolution"); retry.ReviewID != followup.ReviewID {
		t.Fatalf("retry created a duplicate review: %+v", retry)
	}

	// Simulate an installation upgrading after it already generated a
	// stale-base review. A normal retry must not close or rewrite it.
	oldKey := mirrorjob.ReviewIntentKey(job.ID, pulled.CommonLocalRevision, mergedPin, latePeer, "")
	legacyPeer, cleanPeer, err := mirrorjob.OpenGitEndpoint(ctx, root, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanPeer()
	legacyIncoming, err := legacyPeer.Read(ctx)
	if err != nil || legacyIncoming == nil {
		t.Fatal(err)
	}
	legacyDigest, err := legacyIncoming.DigestContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mergedSnapshot, err := local.Read(ctx)
	if err != nil || mergedSnapshot.Revision != mergedPin {
		t.Fatalf("read merged pin: %+v %v", mergedSnapshot, err)
	}
	mergedDigest, err := mergedSnapshot.DigestContext(ctx)
	if err != nil {
		t.Fatal(err)
	}
	priorProvider := localMirrorReviews{local}
	stale, err := priorProvider.Ensure(ctx, mirrorjob.Conflict{
		Key: oldKey, CommonLocal: pulled.CommonLocalRevision,
		Local:    mirrorpolicy.Tip{Revision: mergedPin, Snapshot: mergedDigest},
		Peer:     mirrorpolicy.Tip{Revision: latePeer, Snapshot: legacyDigest},
		Incoming: *legacyIncoming, Direction: mirrorpolicy.TwoWay,
	})
	if err != nil || stale.ID == followup.ReviewID {
		t.Fatalf("create legacy follow-up: %+v %v", stale, err)
	}
	if err := db.Model(&mirrorjob.Job{}).Where("id=?", job.ID).Updates(map[string]any{
		"review_id": stale.ID, "intent_key": oldKey, "intent_previous_review": "", "intent_previous_peer_snapshot": "",
	}).Error; err != nil {
		t.Fatal(err)
	}
	if stillOpen := run("awaiting_resolution"); stillOpen.ReviewID != stale.ID {
		t.Fatalf("open stale review was changed without explicit closure: %+v", stillOpen)
	}
	if closed := request(t, mux, http.MethodPatch, "/api/v1/user/work/pulls/"+stale.ID+"/state", local.actor, map[string]string{"state": "closed"}); closed.Code != http.StatusNoContent {
		t.Fatalf("close legacy review: %d %s", closed.Code, closed.Body)
	}
	gitSide("peer-after-repair.txt")
	repairPeer := strings.TrimSpace(gitOutput(bare, "rev-parse", "refs/heads/main"))
	repaired := run("awaiting_resolution")
	if repaired.ReviewID == stale.ID || repaired.ReviewID == followup.ReviewID || repaired.ReviewedPeerRevision != repairPeer ||
		repaired.IntentPreviousReview != pending.ReviewID || f.get(fresh, "main", true).Latest != mergedPin ||
		strings.TrimSpace(gitOutput(bare, "rev-parse", "refs/heads/main")) != repairPeer {
		t.Fatalf("legacy review was not replaced with a new exact review: %+v", repaired)
	}
	followup = repaired

	closedID := followup.ReviewID
	statePath := "/api/v1/user/work/pulls/" + closedID + "/state"
	assertReviewView := func(id, want string) {
		t.Helper()
		rec := request(t, mux, http.MethodGet, path, local.actor, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("mirror listing: %d %s", rec.Code, rec.Body)
		}
		listing := decode[struct{ Mirrors []mirrorView }](t, rec)
		if len(listing.Mirrors) != 1 || listing.Mirrors[0].ReviewID != id || listing.Mirrors[0].Status != want {
			t.Fatalf("expected exact review %s with status %s: %+v", id, want, listing.Mirrors)
		}
	}
	localPin := f.get(fresh, "main", true).Latest
	gitPin := strings.TrimSpace(gitOutput(bare, "rev-parse", "refs/heads/main"))
	if rec := request(t, mux, http.MethodPatch, statePath, local.actor, map[string]string{"state": "closed"}); rec.Code != http.StatusNoContent {
		t.Fatalf("close mirror review: %d %s", rec.Code, rec.Body)
	}
	assertReviewView("", "review_closed")
	replacement := run("awaiting_resolution")
	if replacement.ReviewID == "" || replacement.ReviewID == closedID ||
		replacement.IntentLocal != localPin || replacement.ReviewedPeerRevision != gitPin ||
		replacement.CommonLocalRevision != followup.CommonLocalRevision ||
		replacement.IntentPreviousReview != followup.IntentPreviousReview || replacement.IntentPreviousPeerSnapshot != followup.IntentPreviousPeerSnapshot {
		t.Fatalf("retry did not create a replacement pinned to the same tips: %+v", replacement)
	}
	assertReviewView(replacement.ReviewID, "awaiting_resolution")
	if retry := run("awaiting_resolution"); retry.ReviewID != replacement.ReviewID {
		t.Fatalf("retry created a duplicate review: %+v", retry)
	}
	var closedState string
	if err := sqlDB.QueryRow("SELECT state FROM pull_requests WHERE id=?", closedID).Scan(&closedState); err != nil || closedState != "closed" {
		t.Fatalf("original review changed: %q %v", closedState, err)
	}
	if f.get(fresh, "main", true).Latest != localPin || strings.TrimSpace(gitOutput(bare, "rev-parse", "refs/heads/main")) != gitPin {
		t.Fatal("closing or replacing the review changed a target branch")
	}
	followup = replacement

	// Resolve the fresh review independently, preserving both sides.
	followupBranch := "mirror-sync-" + followup.IntentKey[:12]
	followupResolver := f.clone("late-peer-review-resolver", followupBranch)
	f.commit(followupResolver, "common.txt", "local conflict")
	followupPath := "/api/v1/repos/" + local.repositoryID + "/pulls/" + followup.ReviewID
	refreshed := request(t, mux, http.MethodPost, followupPath+"/refresh-mirror", local.actor, nil)
	if refreshed.Code != http.StatusOK {
		t.Fatalf("refresh fresh review: %d %s", refreshed.Code, refreshed.Body)
	}
	followupPin := decode[pullMergeResponse](t, refreshed).HeadRevision
	discussion = "/api/v1/user/work/pulls/" + followup.ReviewID + "/discussion"
	approve(followupPin, http.StatusCreated)
	if merged := request(t, mux, http.MethodPost, followupPath+"/merge", local.actor, nil); merged.Code != http.StatusOK {
		t.Fatalf("merge fresh review: %d %s", merged.Code, merged.Body)
	}
	synced := run("synced") // only the newly verified resolution may go back to Git
	if synced.ReviewID != "" || synced.CommonLocalRevision == pulled.CommonLocalRevision {
		t.Fatal(synced)
	}
	gitSide("")

	if rec := request(t, mux, http.MethodDelete, path+"/"+job.ID, local.actor, nil); rec.Code != http.StatusNoContent {
		t.Fatal(rec.Code)
	}
	if rec := request(t, mux, http.MethodPost, path+"/"+job.ID+"/run", local.actor, nil); rec.Code != http.StatusNotFound {
		t.Fatal(rec.Code)
	}
	gitSide("") // removing a configuration never alters either branch

	// A pull-only job can review changes even though it never publishes to Git.
	in["direction"] = "pull"
	rec = request(t, mux, http.MethodPost, path, local.actor, in)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create pull mirror: %d %s", rec.Code, rec.Body)
	}
	job, last = decode[mirrorView](t, rec), 0
	finish("synced", false)
	gitTip := func() string {
		t.Helper()
		out, err := exec.CommandContext(ctx, git, "--git-dir", bare, "rev-parse", "refs/heads/main").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	loreTip := func() string {
		t.Helper()
		_, workspace, token, err := local.access(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		tip, err := local.server.mirrorBranchTip(ctx, workspace, token, local.branch)
		if err != nil {
			t.Fatal(err)
		}
		return tip
	}
	pullState := func(id, want string) {
		t.Helper()
		var state string
		if err := sqlDB.QueryRow("SELECT state FROM pull_requests WHERE id=?", id).Scan(&state); err != nil || state != want {
			t.Fatalf("review %s has state %q, want %q: %v", id, state, want, err)
		}
	}
	writer := f.clone("pull-mirror-native-writer", "main")
	f.commit(writer, "independent.txt", "local draft")
	gitSide("independent.txt")
	before := loreTip()
	incoming := gitTip()
	pending = run("awaiting_resolution")
	if pending.ReviewID == "" || loreTip() != before || gitTip() != incoming {
		t.Fatalf("pull conflict changed either branch or failed to open a PR: %+v", pending)
	}
	pullState(pending.ReviewID, "open")
	if retry := run("awaiting_resolution"); retry.ReviewID != pending.ReviewID {
		t.Fatal(retry)
	}
	f.commit(writer, "independent.txt", "independent.txt")
	resolved := f.get(writer, "main", false).Latest
	if done := run("synced"); done.ReviewID != "" || done.CommonLocalRevision != resolved {
		t.Fatalf("direct native push %s did not settle review or set the expected checkpoint: %+v", resolved, done)
	}
	if got := loreTip(); got != resolved {
		t.Fatalf("settling review moved Lore from %s to %s", resolved, got)
	}
	if got := gitTip(); got != incoming {
		t.Fatalf("settling review moved Git from %s to %s", incoming, got)
	}
	pullState(pending.ReviewID, "closed")

	writer = f.clone("pull-mirror-native-merge-target", "main")
	f.commit(writer, "keep-on-lore.txt", "keep-on-lore.txt")
	gitSide("next-incoming.txt")
	incoming = gitTip()
	pending = run("awaiting_resolution")
	var sourceID string
	if err := sqlDB.QueryRow("SELECT source_branch_id FROM pull_requests WHERE id=?", pending.ReviewID).Scan(&sourceID); err != nil {
		t.Fatal(err)
	}
	merger := f.clone("pull-mirror-native-merge", "main")
	f.run(merger, "--cache", "branch", "merge", "start", "--ignore-links", sourceID, "--message", "Resolve pull mirror natively")
	f.run(merger, "push")
	proven := f.get(merger, "main", false).Latest
	if done := run("reviewed"); done.ReviewID != "" || done.AcceptedPullPeerSnapshot == "" || gitTip() != incoming {
		t.Fatal(done)
	}
	pullState(pending.ReviewID, "merged")
	run("reviewed")
	gitSide("later-upstream.txt")
	later := run("awaiting_resolution")
	if later.ReviewID == "" || later.ReviewID == pending.ReviewID || loreTip() != proven {
		t.Fatal(later)
	}

}

// This older integration creates a stock daemon with no authentication API.
// Keep the history command’s original completion; omit only its confirmed,
// downstream login diagnostic in this fixture. Product parsing rejects it.
func replayFixtureActivityEvidence(t *testing.T, events []loreEvent) []loreEvent {
	t.Helper()
	result := make([]loreEvent, 0, len(events))
	done := false
	for _, event := range events {
		if event.TagName == "complete" {
			var terminal struct {
				Status *int
				Error  struct {
					ErrorCode      int
					Message        string
					TraceLocations []struct{ File string }
				}
			}
			if json.Unmarshal(event.Data, &terminal) != nil || terminal.Status == nil {
				t.Fatal("missing native completion status")
			}
			if done && *terminal.Status == 9 && terminal.Error.ErrorCode == 9 &&
				terminal.Error.Message == "Operation not supported: No authentication configured on server" &&
				len(terminal.Error.TraceLocations) > 0 && strings.HasSuffix(terminal.Error.TraceLocations[0].File, "/login.rs") {
				continue
			}
			if *terminal.Status == 0 {
				done = true
			}
		}
		result = append(result, event)
	}
	return result
}
