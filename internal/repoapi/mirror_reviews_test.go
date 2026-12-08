package repoapi

import (
	"context"
	"encoding/hex"
	"encoding/pem"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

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
	f.commit(workspace, "common.txt", "common")
	shared := f.get(workspace, "main", true)
	endpoint := localMirrorEndpoint{server: server, repositoryID: repoID, branch: shared.ID, actor: seed.OwnerID, binary: f.bin}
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
		files[f.Path] = string(f.Data)
	}
	if len(files) != 3 || files["local.txt"] != "local only" || files["peer.txt"] != "peer only" || files["common.txt"] != "common" {
		t.Fatalf("changes not preserved: %v", files)
	}
	// A prior expected tip has become stale. Even a caller enabling
	// overwrite at the policy layer cannot clobber the new merge.
	if _, err := endpoint.Publish(ctx, local.Revision, peer); err == nil {
		t.Fatal("stale Lore update published")
	}
	published, err := endpoint.Publish(ctx, merged, peer)
	if err != nil || published == merged {
		t.Fatal(published, err)
	}
	verified, err := endpoint.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	digest, err := verified.Digest()
	if err != nil || digest != peerDigest || verified.Revision != published {
		t.Fatal(digest, verified, err)
	}
	checkScheduledGitLoreMirror(t, f, endpoint, reviews, mux)

}

func checkScheduledGitLoreMirror(t *testing.T, f nativeMergeTrial, local localMirrorEndpoint, reviews localMirrorReviews, mux http.Handler) {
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
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, token, ok := r.BasicAuth()
		if !ok || user != "mirror" || token != "disposable-test-credential" {
			w.Header().Set("WWW-Authenticate", `Basic realm="mirror fixture"`)
			w.WriteHeader(http.StatusUnauthorized)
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
	db := local.server.orm
	job, err := mirrorjob.Create(ctx, db, mirrorjob.Job{
		RepositoryID: local.repositoryID, LocalBranch: local.branch, PeerRef: "fixture", PeerBranch: "main",
		Direction: mirrorpolicy.TwoWay, IntervalSeconds: 3600, Enabled: true,
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	runner := mirrorjob.Runner{DB: db, Open: func(ctx context.Context, job mirrorjob.Job) (mirrorjob.Session, func(), error) {
		peer, close, err := mirrorjob.OpenGitEndpoint(ctx, root, cfg)
		return mirrorjob.Session{Local: local, Peer: peer, Reviews: reviews}, close, err
	}}
	run := func(status string) mirrorjob.Job {
		t.Helper()
		if _, err := mirrorjob.ScheduleNow(ctx, db, job.RepositoryID, job.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
		done, err := runner.ProcessDue(ctx)
		if err != nil || !done {
			t.Fatal(done, err)
		}
		var got mirrorjob.Job
		if err := db.First(&got, "id=?", job.ID).Error; err != nil || got.Status != status {
			t.Fatalf("want %s, job=%+v error=%v", status, got, err)
		}
		return got
	}
	run("synced") // existing Lore branch to previously absent Git branch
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
			if _, err := ep.Publish(ctx, val.Revision, *val); err != nil {
				t.Fatal(err)
			}
		} else {
			got := map[string]string{}
			for _, file := range val.Files {
				got[file.Path] = string(file.Data)
			}
			for _, name := range []string{"git-incoming.txt", "local-second.txt", "git-second.txt"} {
				if got[name] != name {
					t.Fatalf("missing resolved change %s in Git: %v", name, got)
				}
			}
		}
	}
	gitSide("git-incoming.txt")
	pulled := run("synced") // authenticated Git back into native Lore
	fresh := f.clone("scheduled-local-writer", "main")
	f.commit(fresh, "local-second.txt", "local-second.txt")
	gitSide("git-second.txt")
	pending := run("awaiting_resolution")
	if pending.ReviewID == "" || pending.CommonLocalRevision != pulled.CommonLocalRevision {
		t.Fatal(pending)
	}
	if retry := run("awaiting_resolution"); retry.ReviewID != pending.ReviewID {
		t.Fatal(retry)
	}
	rec := request(t, mux, http.MethodPost, "/api/v1/repos/"+job.RepositoryID+"/pulls/"+pending.ReviewID+"/merge", local.actor, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("scheduled conflict merge: %d %s", rec.Code, rec.Body)
	}
	synced := run("synced") // only the verified resolution may go back to Git
	if synced.ReviewID != "" || synced.CommonLocalRevision == pulled.CommonLocalRevision {
		t.Fatal(synced)
	}
	gitSide("")
}
