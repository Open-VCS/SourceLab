package repoapi

import (
	"encoding/hex"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
}
