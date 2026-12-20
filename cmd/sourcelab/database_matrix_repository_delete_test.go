package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
)

type matrixDeleteCancelKey struct{}

type matrixDeleteNative struct{ calls atomic.Int32 }

const matrixManagedDeleteNativeID = "1234567890abcdef1234567890abcdef"
const matrixManagedDeleteURL = "lores://127.0.0.1:41337"

func (*matrixDeleteNative) ID(context.Context, string) (string, error) {
	return "", errors.New("fixture does not read a workspace identity")
}

func (*matrixDeleteNative) Create(context.Context, string, string) (string, error) {
	return "", errors.New("fixture does not create a native repository")
}

func (f *matrixDeleteNative) Run(ctx context.Context, dir string, offline bool, args ...string) (string, error) {
	f.calls.Add(1)
	want := []string{"--access-token", "fixture-token", "--non-interactive", "--no-pager", "--json", "repository", "delete", matrixManagedDeleteURL + "/" + matrixManagedDeleteNativeID}
	cancel, ok := ctx.Value(matrixDeleteCancelKey{}).(context.CancelFunc)
	if dir != "" || offline || !slices.Equal(args, want) || !ok {
		return "", errors.New("fixture accepts only the exact native delete")
	}
	// Disconnect after the trusted native acknowledgement, before local SQL
	// cleanup. The acknowledgement must survive the request cancellation.
	cancel()
	return `{"tagName":"complete","data":{"status":0}}`, nil
}

func databaseMatrixNativeDeletionReceipt(t *testing.T, db *sql.DB, dbURL string, cookies []*http.Cookie, sampleRepo, owner string) {
	t.Helper()
	id, workspace := uuid.NewString(), uuid.NewString()
	const slug = "matrix-delete-fixture"
	if _, err := db.ExecContext(t.Context(), `INSERT INTO repositories
		(id,project_id,storage_id,owner_id,slug,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
		SELECT ?,project_id,?,?,?,'private',?,?,'active',created_at FROM repositories WHERE id=?`,
		id, workspace, owner, slug, matrixManagedDeleteNativeID, "matrix-admin/"+slug, sampleRepo); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	newHandler := func(pool *sql.DB, cli repoapi.LoreCLI) *http.ServeMux {
		mux := http.NewServeMux()
		var credentials repoapi.TokenProvider
		if cli != nil {
			credentials = repoapi.TokenProviderFunc(func(_ context.Context, actor string) (string, error) {
				if actor != owner {
					return "", errors.New("fixture expected the repository owner credential")
				}
				return "fixture-token", nil
			})
		}
		repoapi.RegisterWithOptions(mux, pool, func(r *http.Request) (string, error) { return authapi.UserID(r, pool) }, cli,
			repoapi.Options{Root: root, RemoteBaseURL: matrixManagedDeleteURL, Tokens: credentials})
		return mux
	}
	cli := &matrixDeleteNative{}
	initial := newHandler(db, cli)
	disconnectAfterNative := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		initial.ServeHTTP(w, r.WithContext(context.WithValue(ctx, matrixDeleteCancelKey{}, cancel)))
	})
	path := "/api/v1/repos/" + id
	const confirm = `{"confirm":"matrix-delete-fixture"}`
	setPause := func(paused bool) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), `UPDATE teams SET pause_managed_deletion=? WHERE id=(
 SELECT p.team_id FROM projects p JOIN repositories r ON r.project_id=p.id WHERE r.id=?)`, paused, id); err != nil {
			t.Fatal(err)
		}
	}
	setPause(true)
	defer setPause(false)
	databaseMatrixRequest(t, disconnectAfterNative, http.MethodDelete, path, confirm, cookies, http.StatusForbidden)
	if cli.calls.Load() != 0 {
		t.Fatal("paused Team reached native deletion")
	}
	setPause(false)
	databaseMatrixRequest(t, disconnectAfterNative, http.MethodDelete, path, confirm, cookies, http.StatusInternalServerError)
	var state string
	if err := db.QueryRowContext(t.Context(), "SELECT provisioning_state FROM repositories WHERE id=?", id).Scan(&state); err != nil ||
		state != "deleting-confirmed:"+matrixManagedDeleteNativeID || cli.calls.Load() != 1 {
		t.Fatalf("durable native receipt after disconnect: state=%q calls=%d error=%v", state, cli.calls.Load(), err)
	}

	reopened, err := store.Open(t.Context(), dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	setPause(true)
	databaseMatrixRequest(t, newHandler(reopened, nil), http.MethodDelete, path, confirm, cookies, http.StatusForbidden)
	if err := reopened.QueryRowContext(t.Context(), "SELECT provisioning_state FROM repositories WHERE id=?", id).Scan(&state); err != nil || state != "deleting-confirmed:"+matrixManagedDeleteNativeID {
		t.Fatalf("paused retry lost receipt: %q %v", state, err)
	}
	setPause(false)
	databaseMatrixRequest(t, newHandler(reopened, nil), http.MethodDelete, path, confirm, cookies, http.StatusNoContent)
	var count int
	if err := reopened.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM repositories WHERE id=?", id).Scan(&count); err != nil || count != 0 {
		t.Fatalf("acknowledged cleanup after handler restart: count=%d error=%v", count, err)
	}
}
