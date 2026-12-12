package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestRepositoryTokenPolicyAppliesToNewReadAndMirrorWriteTokens(t *testing.T) {
	db := newTestDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	m, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	setLimit := func(value string) {
		t.Helper()
		if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RepositoryTokenMaxDaysKey: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
	}
	mux := http.NewServeMux()
	var signerCalls int
	var lowerWhileSigning bool
	const secret = "disposable-never-listed"
	RegisterWithOptions(mux, db, testUserID, nil, Options{Configuration: m, IssueRepositoryToken: func(_, _, _ string, _ time.Time) (string, error) {
		signerCalls++
		if lowerWhileSigning {
			setLimit("1")
		}
		return secret, nil
	}})
	path := "/api/v1/repos/" + repo + "/access-tokens"
	create := func(days int, mode string, status int) repositoryAccessTokenSummary {
		t.Helper()
		result := request(t, mux, http.MethodPost, path, seed.OwnerID,
			map[string]any{"name": "fixture", "expires_in_days": days, "mode": mode})
		if result.Code != status {
			t.Fatalf("request %s for %d days: got %d want %d", mode, days, result.Code, status)
		}
		if status == http.StatusCreated {
			return decode[repositoryAccessTokenSummary](t, result)
		}
		if strings.Contains(result.Body.String(), secret) {
			t.Fatal("failed request disclosed signed token")
		}
		return repositoryAccessTokenSummary{}
	}
	old := create(90, "read", 201)
	setLimit("7")
	for _, mode := range []string{"read", "mirror_write"} {
		create(0, mode, 422)
		create(8, mode, 422)
		create(7, mode, 201)
	}
	if signerCalls != 3 {
		t.Fatalf("invalid requests reached signer: calls=%d", signerCalls)
	}
	list := request(t, mux, http.MethodGet, path, seed.OwnerID, nil)
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"max_expiry_days":7`) || strings.Contains(list.Body.String(), secret) {
		t.Fatal("list leaked bearer or reported wrong instance limit")
	}
	var expiry string
	if err := db.QueryRow("SELECT expires_at FROM repository_lore_tokens WHERE id=? AND revoked_at IS NULL", old.ID).Scan(&expiry); err != nil || expiry != old.ExpiresAt {
		t.Fatalf("existing token expiry changed: %q %v", expiry, err)
	}
	lowerWhileSigning = true
	create(7, "mirror_write", 422)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM repository_lore_tokens").Scan(&count); err != nil || count != 3 {
		t.Fatalf("unexpected number of token receipts: %d %v", count, err)
	}
}
