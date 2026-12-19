package repoapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const ordinaryDeletionTestNative = "1234567890abcdef1234567890abcdef"

func TestManagedRepositoryDeleteUnconfirmedRetainsData(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		nativeErr    error
	}{
		{"offline", "", errors.New("Lore CLI: exit status 111")},
		{"concealed-not-found", "", errors.New("Lore CLI: exit status 89")},
		{"transport-not-found", "", errors.New("Lore CLI: exit status 79")},
		{"permission-denied", "", errors.New("Lore CLI: exit status 17")},
		{"unavailable", "", errors.New("native transport is unavailable")},
		{"timeout", "", context.DeadlineExceeded},
		{"missing-ack", "", nil},
		{"negative-ack", `{"tagName":"complete","data":{"status":111}}`, nil},
		{"contradictory-ack", `{"tagName":"complete","data":{"status":0,"error":{"errorCode":79}}}`, nil},
		{"duplicate-ack", completeEvent + "\n" + completeEvent, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newManagedDeletionFixture(t)
			// Simulate an earlier pending deletion from a pre-upgrade release.
			f.exec(t, "UPDATE repositories SET provisioning_state='deleting' WHERE id=?", f.id)
			mux := f.server(func(int32) (string, error) { return tc.output, tc.nativeErr })
			rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm)
			if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "SourceLab kept its data") ||
				tc.nativeErr != nil && strings.Contains(rec.Body.String(), tc.nativeErr.Error()) {
				t.Fatalf("uncertain delete = %d: %s", rec.Code, rec.Body)
			}
			f.assertPreserved(t, managedDeletePending)
			if f.calls.Load() != 1 {
				t.Fatalf("expected only the exact delete, calls=%d", f.calls.Load())
			}
		})
	}
}

func TestManagedRepositoryDeleteReceiptSurvivesSQLCleanupFailure(t *testing.T) {
	f := newManagedDeletionFixture(t)
	f.exec(t, `CREATE TRIGGER reject_repository_cleanup BEFORE DELETE ON repositories
		BEGIN SELECT RAISE(ABORT,'fixture database cleanup interrupted'); END`)
	mux := f.server(func(int32) (string, error) { return completeEvent, nil })
	if rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); rec.Code != http.StatusInternalServerError {
		t.Fatalf("interrupted cleanup = %d: %s", rec.Code, rec.Body)
	}
	f.assertPreserved(t, managedDeleteReceipt+ordinaryDeletionTestNative)
	if f.calls.Load() != 1 {
		t.Fatalf("unexpected native commands: %d", f.calls.Load())
	}

	// A fresh handler has no process memory of the acknowledgement and Lore
	// need not be online to finish the already-confirmed local cleanup.
	f.exec(t, "DROP TRIGGER reject_repository_cleanup")
	mux = f.server(nil)
	ordinary := request(t, mux, http.MethodGet, f.path, f.owner, nil)
	if ordinary.Code != http.StatusNotFound {
		t.Fatalf("pending private repository remains readable: %d: %s", ordinary.Code, ordinary.Body)
	}
	inventory := request(t, mux, http.MethodGet, "/api/v1/admin/repositories?state=unavailable", f.admin, nil)
	if inventory.Code != http.StatusOK || strings.Contains(inventory.Body.String(), ordinaryDeletionTestNative) {
		t.Fatalf("admin inventory response = %d: %s", inventory.Code, inventory.Body)
	}
	items := decode[inventoryPage](t, inventory).Items
	if len(items) != 1 || items[0].ID != f.id || items[0].State != "deleting" {
		t.Fatalf("admin could not inspect pending status safely: %+v", items)
	}
	if denied := request(t, mux, http.MethodDelete, f.path, f.admin, f.confirm); denied.Code != http.StatusForbidden {
		t.Fatalf("instance inventory access bypassed private repository ACL: %d", denied.Code)
	}
	f.assertPreserved(t, managedDeleteReceipt+ordinaryDeletionTestNative)
	if rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); rec.Code != http.StatusNoContent {
		t.Fatalf("confirmed retry without Lore = %d: %s", rec.Code, rec.Body)
	}
	f.assertRemoved(t)
	if f.calls.Load() != 1 {
		t.Fatalf("retry invoked Lore again: %d", f.calls.Load())
	}
}

func TestManagedRepositoryDeleteLostReceiptNeverCleansUpFromNotFound(t *testing.T) {
	f := newManagedDeletionFixture(t)
	f.exec(t, `CREATE TRIGGER reject_native_receipt BEFORE UPDATE OF provisioning_state ON repositories
		WHEN NEW.provisioning_state LIKE 'deleting-confirmed:%'
		BEGIN SELECT RAISE(ABORT,'fixture acknowledgement could not persist'); END`)
	mux := f.server(func(int32) (string, error) { return completeEvent, nil })
	if rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unrecorded acknowledgement = %d: %s", rec.Code, rec.Body)
	}
	f.assertPreserved(t, managedDeletePending)
	f.exec(t, "DROP TRIGGER reject_native_receipt")
	mux = f.server(func(int32) (string, error) { return "", errors.New("Lore CLI: exit status 89") })
	if rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); rec.Code != http.StatusBadGateway {
		t.Fatalf("prior unrecorded success and later not found = %d: %s", rec.Code, rec.Body)
	}
	f.assertPreserved(t, managedDeletePending)
}

func TestManagedRepositoryDeleteRequiresExactNativeIdentity(t *testing.T) {
	for _, tc := range []struct {
		name, state string
		identity    any
	}{
		{"legacy-missing-id", "deleting", nil},
		{"invalid-native-id", "active", "a-remote-name"},
		{"nil-uuid-not-a-native-id", "active", strings.Repeat("0", 32)},
		{"receipt-for-old-id", managedDeleteReceipt + ordinaryDeletionTestNative, strings.Repeat("a", 32)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newManagedDeletionFixture(t)
			f.exec(t, "UPDATE repositories SET provisioning_state=?, lore_repository_id=? WHERE id=?", tc.state, tc.identity, f.id)
			mux := f.server(func(int32) (string, error) { return completeEvent, nil })
			if rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); rec.Code != http.StatusConflict {
				t.Fatalf("unverified identity = %d: %s", rec.Code, rec.Body)
			}
			f.assertPreserved(t, tc.state)
			if f.calls.Load() != 0 {
				t.Fatalf("identity validation contacted Lore: %d", f.calls.Load())
			}
		})
	}
}

func TestManagedRepositoryDeleteDuplicateCannotEraseUnacknowledgedData(t *testing.T) {
	f := newManagedDeletionFixture(t)
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	mux := f.server(func(call int32) (string, error) {
		if call == 1 {
			close(started)
			<-release
			return completeEvent, nil
		}
		return "", errors.New("Lore CLI: exit status 89")
	})
	first := make(chan *httptest.ResponseRecorder, 1)
	go func() { first <- request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm) }()
	select {
	case <-started:
	case rec := <-first:
		t.Fatalf("first request never reached the native boundary: %d: %s", rec.Code, rec.Body)
	case <-time.After(5 * time.Second):
		t.Fatal("first managed deletion did not start")
	}
	if duplicate := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); duplicate.Code != http.StatusBadGateway {
		t.Fatalf("duplicate with no acknowledgement = %d: %s", duplicate.Code, duplicate.Body)
	}
	f.assertPreserved(t, managedDeletePending)
	unblock()
	select {
	case original := <-first:
		if original.Code != http.StatusNoContent {
			t.Fatalf("original acknowledged deletion = %d: %s", original.Code, original.Body)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("acknowledged deletion did not finish")
	}
	f.assertRemoved(t)
}

func TestManagedRepositoryDeleteRevalidatesCurrentAdmission(t *testing.T) {
	for _, tc := range []struct {
		name    string
		collab  bool
		team    bool
		suspend bool
		want    int
	}{
		{"collaborator administration revoked", true, false, false, http.StatusForbidden},
		{"Team maintainer demoted", false, true, false, http.StatusForbidden},
		{"actor suspended", false, false, true, http.StatusForbidden},
		{"confirmed name changed", false, false, false, http.StatusUnprocessableEntity},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newManagedDeletionFixture(t)
			actor := f.owner
			switch {
			case tc.collab:
				actor = f.admin
				f.exec(t, `INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at)
					VALUES ('fixture-collaborator',?,?,'admin',?)`, f.id, actor, nowTimestamp())
			case tc.team:
				actor = f.admin
				f.exec(t, `INSERT INTO memberships(id,team_id,user_id,role,created_at)
					SELECT 'fixture-maintainer',p.team_id,?,'maintainer',? FROM projects p
					JOIN repositories r ON r.project_id=p.id WHERE r.id=?`, actor, nowTimestamp(), f.id)
			}
			mints := 0
			f.onToken = func() (string, error) {
				mints++
				switch {
				case tc.collab:
					f.exec(t, "DELETE FROM repository_collaborators WHERE repository_id=? AND user_id=?", f.id, actor)
				case tc.team:
					f.exec(t, "UPDATE memberships SET role='reporter' WHERE id='fixture-maintainer'")
				case tc.suspend:
					f.exec(t, "UPDATE users SET suspended=TRUE WHERE id=?", actor)
				default:
					f.exec(t, "UPDATE repositories SET slug='renamed-fixture' WHERE id=?", f.id)
				}
				return "fixture-token", nil
			}
			mux := f.server(func(int32) (string, error) { return completeEvent, nil })
			rec := request(t, mux, http.MethodDelete, f.path, actor, f.confirm)
			if rec.Code != tc.want || mints != 1 || f.calls.Load() != 0 {
				t.Fatalf("changed admission = %d want=%d mints=%d native_calls=%d: %s", rec.Code, tc.want, mints, f.calls.Load(), rec.Body)
			}
			f.assertPreserved(t, "active")
		})
	}
}

func TestManagedRepositoryDeletePreflightCredentialIsRequired(t *testing.T) {
	for _, tc := range []struct {
		name           string
		omitProvider   bool
		providerResult error
	}{
		{"provider not installed", true, nil},
		{"empty configured credential", false, nil},
		{"credential mint failed", false, errors.New("fixture signing unavailable")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newManagedDeletionFixture(t)
			f.omitTokenProvider = tc.omitProvider
			f.onToken = func() (string, error) { return "", tc.providerResult }
			mux := f.server(func(int32) (string, error) { return completeEvent, nil })
			if rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm); rec.Code != http.StatusServiceUnavailable || f.calls.Load() != 0 {
				t.Fatalf("credential preflight = %d native_calls=%d: %s", rec.Code, f.calls.Load(), rec.Body)
			}
			f.assertPreserved(t, "active")
		})
	}
}

// An initial pause, a pause during credential acquisition, and a retry with a
// persisted native receipt all reject new admissions without discarding data.
func TestManagedDeletionTeamPauseAdmission(t *testing.T) {
	for _, mode := range []string{"initial", "credential", "pending", "receipt", "metadata", "governed", "legacy retry"} {
		t.Run(mode, func(t *testing.T) {
			f := newManagedDeletionFixture(t)
			const pause = "UPDATE teams SET pause_managed_deletion=TRUE"
			state := "active"
			switch mode {
			case "pending":
				state = managedDeletePending
			case "receipt":
				state = managedDeleteReceipt + ordinaryDeletionTestNative
			case "legacy retry":
				state = "deleting"
			}
			f.exec(t, "UPDATE repositories SET provisioning_state=? WHERE id=?", state, f.id)
			if mode == "governed" || mode == "legacy retry" {
				f.exec(t, "INSERT INTO access_group_repository_lineage (repository_id) VALUES (?)", f.id)
			}
			if mode == "credential" {
				f.onToken = func() (string, error) { f.exec(t, pause); return "fixture-token", nil }
			} else {
				f.exec(t, pause)
			}
			mux := f.server(func(int32) (string, error) { return completeEvent, nil })
			if mode == "metadata" {
				mux = http.NewServeMux()
				RegisterWithOptions(mux, f.db, testUserID, nil, Options{Root: f.root})
			}
			rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "Team policy") || f.calls.Load() != 0 {
				t.Fatalf("delete=%d %s; native calls=%d", rec.Code, rec.Body, f.calls.Load())
			}
			f.assertPreserved(t, state)
			if mode == "credential" || mode == "receipt" {
				f.onToken = nil
				f.exec(t, "UPDATE teams SET pause_managed_deletion=FALSE")
				rec = request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm)
				wantCalls := int32(1)
				if mode == "receipt" {
					wantCalls = 0
				}
				if rec.Code != http.StatusNoContent || f.calls.Load() != wantCalls {
					t.Fatalf("resume=%d %s native=%d want %d", rec.Code, rec.Body, f.calls.Load(), wantCalls)
				}
				f.assertRemoved(t)
			}
		})
	}
}

// Call the admission boundary directly as if the earlier HTTP preflight had already
// passed. Both the original metadata/governed reservation and its retry must
// consult current policy before marking, invoking native commands or cleaning up.
func TestLegacyManagedDeletionRechecksTeamPolicyAtReservation(t *testing.T) {
	for _, state := range []string{"active", "deleting"} {
		for _, governed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/governed=%t", state, governed), func(t *testing.T) {
				f := newManagedDeletionFixture(t)
				var options Options
				options.Root = f.root
				if governed {
					options.RemoteBaseURL = "lores://127.0.0.1:41337"
					f.exec(t, "INSERT INTO access_group_repository_lineage (repository_id) VALUES (?)", f.id)
				}
				server := RegisterWithOptions(http.NewServeMux(), f.db, testUserID, nil, options)
				f.exec(t, "UPDATE repositories SET provisioning_state=? WHERE id=?", state, f.id)
				repo, err := server.findRepository(t.Context(), f.id)
				if err != nil || repo == nil {
					t.Fatalf("load fixture: %v", err)
				}
				f.exec(t, "UPDATE teams SET pause_managed_deletion=TRUE")
				err = server.deleteRepositoryEverywhere(t.Context(), repo, managedDeleteConfirmation{actor: f.owner, slug: repo.Slug})
				var api *apiError
				if !errors.As(err, &api) || api.status != 403 || !strings.Contains(api.message, "Team policy") {
					t.Fatalf("admission error: %v", err)
				}
				f.assertPreserved(t, state)
			})
		}
	}
}

func TestManagedDeletionCannotVerifyOwningTeam(t *testing.T) {
	f := newManagedDeletionFixture(t)
	f.exec(t, "UPDATE projects SET team_id='no-such-team'")
	mux := f.server(func(int32) (string, error) { return completeEvent, nil })
	rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm)
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "could not verify repository deletion policy") || f.calls.Load() != 0 {
		t.Fatalf("missing owning Team: status=%d native=%d %s", rec.Code, f.calls.Load(), rec.Body)
	}
	f.assertPreserved(t, "active")
}

func TestManagedDeletionPauseOnlyFollowsOwningSharedTeam(t *testing.T) {
	for _, mode := range []string{"personal", "different team", "current project changed", "already admitted"} {
		t.Run(mode, func(t *testing.T) {
			f := newManagedDeletionFixture(t)
			switch mode {
			case "personal":
				f.exec(t, "UPDATE teams SET slug=?,pause_managed_deletion=TRUE", accountnamespace.DefaultNamespaceSlug(f.owner))
			case "different team":
				f.exec(t, "INSERT INTO teams(id,slug,name,created_at,pause_managed_deletion) VALUES ('other','other','Other',?,TRUE)", nowTimestamp())
			case "current project changed":
				f.exec(t, "INSERT INTO teams(id,slug,name,created_at,pause_managed_deletion) VALUES ('other','other','Other',?,TRUE)", nowTimestamp())
				f.onToken = func() (string, error) { f.exec(t, "UPDATE projects SET team_id='other'"); return "fixture-token", nil }
			}
			mux := f.server(func(int32) (string, error) {
				if mode == "already admitted" {
					f.exec(t, "UPDATE teams SET pause_managed_deletion=TRUE")
				}
				return completeEvent, nil
			})
			rec := request(t, mux, http.MethodDelete, f.path, f.owner, f.confirm)
			if mode == "current project changed" {
				if rec.Code != 403 || f.calls.Load() != 0 {
					t.Fatalf("changed scope=%d %s calls=%d", rec.Code, rec.Body, f.calls.Load())
				}
				f.assertPreserved(t, "active")
				return
			}
			if rec.Code != 204 || f.calls.Load() != 1 {
				t.Fatalf("delete=%d %s calls=%d", rec.Code, rec.Body, f.calls.Load())
			}
			f.assertRemoved(t)
		})
	}
}

type managedDeletionFixture struct {
	t                      *testing.T
	db                     *sql.DB
	id, path, owner, admin string
	root, file             string
	confirm                map[string]string
	calls                  atomic.Int32
	onToken                func() (string, error)
	omitTokenProvider      bool
}

func newManagedDeletionFixture(t *testing.T) *managedDeletionFixture {
	t.Helper()
	db := newTestDB(t)
	seed := seedBase(t, db)
	const slug = "deletion-fixture"
	id, storage := insertRepositoryWithSlug(t, db, seed, slug, "private")
	root := t.TempDir()
	workspace := filepath.Join(root, storage)
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(workspace, "README.md")
	if err := os.WriteFile(file, []byte("original workspace"), 0600); err != nil {
		t.Fatal(err)
	}
	f := &managedDeletionFixture{t: t, db: db, id: id, path: "/api/v1/repos/" + id,
		owner: seed.OwnerID, admin: seed.OutsiderID, root: root, file: file, confirm: map[string]string{"confirm": slug}}
	f.exec(t, "ALTER TABLE users ADD COLUMN is_admin BOOLEAN NOT NULL DEFAULT FALSE")
	f.exec(t, "UPDATE users SET is_admin=TRUE WHERE id=?", f.admin)
	f.exec(t, "UPDATE repositories SET lore_repository_id=? WHERE id=?", ordinaryDeletionTestNative, f.id)
	f.exec(t, "INSERT INTO repository_icons(repository_id,version,content_type,data) VALUES (?,?,?,?)", f.id, "fixture", "image/png", []byte("original icon"))
	return f
}

func (f *managedDeletionFixture) server(run func(int32) (string, error)) *http.ServeMux {
	const remote = "lores://127.0.0.1:41337"
	var cli LoreCLI
	if run != nil {
		cli = &fakeCLI{run: func(_ context.Context, dir string, offline bool, args []string) (string, error) {
			call := f.calls.Add(1)
			want := []string{"--access-token", "fixture-token", "--non-interactive", "--no-pager", "--json", "repository", "delete", remote + "/" + ordinaryDeletionTestNative}
			if dir != "" || offline || !slices.Equal(args, want) {
				f.t.Errorf("native deletion did not target only the saved ID: %v", args)
				return "", errors.New("unexpected fixture command")
			}
			return run(call)
		}}
	}
	mux := http.NewServeMux()
	var tokens TokenProvider
	if !f.omitTokenProvider {
		tokens = TokenProviderFunc(func(_ context.Context, actor string) (string, error) {
			if actor != f.owner || run == nil {
				f.t.Errorf("unexpected native owner credential request for %q", actor)
				return "", errors.New("fixture token unavailable")
			}
			if f.onToken != nil {
				return f.onToken()
			}
			return "fixture-token", nil
		})
	}
	RegisterWithOptions(mux, f.db, testUserID, cli, Options{Root: f.root, RemoteBaseURL: remote, Tokens: tokens})
	return mux
}

func (f *managedDeletionFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.db.ExecContext(t.Context(), query, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *managedDeletionFixture) assertPreserved(t *testing.T, want string) {
	t.Helper()
	var state, icon string
	err := f.db.QueryRowContext(t.Context(), `SELECT r.provisioning_state, i.data FROM repositories r
		JOIN repository_icons i ON i.repository_id=r.id WHERE r.id=?`, f.id).Scan(&state, &icon)
	if err != nil || state != want || icon != "original icon" {
		t.Fatalf("metadata not preserved in %q: state=%q icon=%q err=%v", want, state, icon, err)
	}
	data, err := os.ReadFile(f.file)
	if err != nil || string(data) != "original workspace" {
		t.Fatalf("workspace not preserved: %q %v", data, err)
	}
}

func (f *managedDeletionFixture) assertRemoved(t *testing.T) {
	t.Helper()
	var remaining int
	err := f.db.QueryRowContext(t.Context(), `SELECT
		(SELECT COUNT(*) FROM repositories WHERE id=?)+(SELECT COUNT(*) FROM repository_icons WHERE repository_id=?)`, f.id, f.id).Scan(&remaining)
	if err != nil || remaining != 0 {
		t.Fatalf("confirmed deletion retained metadata: %d %v", remaining, err)
	}
	if _, err := os.Stat(f.file); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("confirmed deletion retained the workspace or could not verify removal: %v", err)
	}
}
