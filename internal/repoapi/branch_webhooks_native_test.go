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

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

type branchFixtureToken struct{}

func (branchFixtureToken) LoreAccessToken(context.Context, string) (string, error) { return "", nil }
func (branchFixtureToken) LoreBranchReadToken(context.Context, string, string, string) (string, func(), error) {
	return "", func() {}, nil
}

func TestOfficialNativeBranchWebhookOutbox(t *testing.T) {
	f := newNativeMergeTrial(t)
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "pullhooks.db"))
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
	var hooks *repositoryhook.Service
	RegisterWithOptions(mux, db, testUserID, cli, Options{
		Tokens: branchFixtureToken{}, SetWebhookWorker: func(s *repositoryhook.Service) { hooks = s }, Root: f.root, RemoteBaseURL: strings.TrimSuffix(f.remoteURL, "/owner/native-merge"),
		MirrorSecretKey: []byte(strings.Repeat("fixture", 8)),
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
	if _, err := db.Exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
	VALUES (?,?,?,?,'native-merge','private',?,'owner/native-merge','active',?)`, repoID, seed.ProjectID, storageID, seed.OwnerID, hex.EncodeToString(identity), nowTimestamp()); err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/repos/" + repoID
	webhooks := base + "/webhooks"
	register := func(events any) repositoryhook.Endpoint {
		t.Helper()
		body := map[string]any{"url": "https://ci.example.test/webhooks", "secret": strings.Repeat("fixture", 8)}
		if events != nil {
			body["events"] = events
		}
		rec := request(t, mux, http.MethodPost, webhooks, seed.OwnerID, body)
		if rec.Code != 201 {
			t.Fatalf("register %d %s", rec.Code, rec.Body)
		}
		return decode[repositoryhook.Endpoint](t, rec)
	}

	endpoint := register([]string{repositoryhook.BranchTipChanged})
	scan := func(count int) {
		t.Helper()
		if _, err := db.Exec("UPDATE repository_webhook_branch_subscriptions SET next_scan=0"); err != nil {
			t.Fatal(err)
		}
		if worked, err := hooks.ScanBranchOnce(t.Context()); !worked || err != nil {
			t.Fatalf("scan: %v %v", worked, err)
		}
		events, err := hooks.List(t.Context(), endpoint.ID)
		if err != nil || len(events) != count {
			t.Fatalf("outbox has %d, want %d: %v", len(events), count, err)
		}
	}
	f.commit(workspace, "base.txt", "initial")
	before := f.get(workspace, "main", true)
	scan(0)
	external := f.clone("external-native-client", "main")
	f.run(external, "branch", "switch", "main")
	f.commit(external, "asset.txt", "private fixture contents")
	after := f.get(external, "main", false)
	if before.ID != after.ID || before.Latest == after.Latest {
		t.Fatal("fixture native push did not advance branch")
	}
	scan(1)
	scan(1)
	list, err := hooks.List(t.Context(), endpoint.ID)
	if err != nil {
		t.Fatal(err)
	}
	var payload repositoryhook.Payload
	if err = json.Unmarshal([]byte(list[0].Payload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Branch == nil || *payload.Branch != (repositoryhook.BranchTip{ID: after.ID, Revision: after.Latest, PreviousRevision: before.Latest}) ||
		payload.NativeRepositoryID != hex.EncodeToString(identity) || payload.RepositoryID != repoID || strings.Contains(list[0].Payload, "private fixture contents") {
		t.Fatalf("unexpected branch payload: %s", list[0].Payload)
	}
	if _, err := db.Exec("UPDATE repositories SET archived=TRUE WHERE id=?", repoID); err != nil {
		t.Fatal(err)
	}
	scan(1)
	var baseline string
	if err := db.QueryRow("SELECT baseline FROM repository_webhook_branch_subscriptions WHERE endpoint_id=?", endpoint.ID).Scan(&baseline); err != nil || baseline != "{}" {
		t.Fatalf("archived repository retained branch cursor: %s %v", baseline, err)
	}
}
