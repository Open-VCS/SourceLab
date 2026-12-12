package authapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mfa"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestAdminRenameRetainsSoleAdminSessionAndReservesOldName(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "username.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	s := newServer(db, testConfig())
	mux := newTestMux(s)
	now := time.Now()
	s.loginGuard.now = func() time.Time { now = now.Add(time.Minute); return now }
	const password = "disposable-admin-rename-password"
	const email = "owner@example.test"
	created := postJSON(t, mux, "/api/v1/auth/register", registerRequest{Username: "old-owner", Email: email, Password: password})
	if created.Code != 201 {
		t.Fatalf("could not create fixture: %d", created.Code)
	}
	id := decodeAuthUser(t, created).User.ID
	cookies := created.Result().Cookies()
	codes, hashes := mfa.RecoveryCodes()
	digests, _ := json.Marshal(hashes)
	if err := s.orm.Create(&store.WebTOTP{UserID: id, Active: true, EncryptedSecret: "unused-in-recovery-fixture", RecoveryDigests: string(digests)}).Error; err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/admin/users/" + id + "/credentials"
	hit := func(method, path string, input any, jar []*http.Cookie, want int) string {
		t.Helper()
		encoded, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		got := credentialRequest(mux, method, path, string(encoded), testPublicURL, jar, true)
		if got.Code != want {
			t.Fatalf("%s %s got %d, want %d: %s", method, path, got.Code, want, got.Body.String())
		}
		return got.Body.String()
	}
	rename := func(name, code string, want int) {
		t.Helper()
		hit("PATCH", path, adminCredentialChange{CurrentPassword: password, Code: code, Username: &name}, cookies, want)
	}
	hit("PATCH", path, adminCredentialChange{CurrentPassword: password, Code: codes[0], DisableTOTP: true}, cookies, 409)
	rename("admin", codes[0], 409)
	rename("new-owner", "wrong", 401)
	if _, err := db.Exec(`CREATE TRIGGER reject_username_update BEFORE UPDATE OF username ON users
		WHEN NEW.username = 'new-owner' BEGIN SELECT RAISE(ABORT, 'test rollback'); END`); err != nil {
		t.Fatal(err)
	}
	rename("new-owner", codes[0], 500)
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM username_aliases").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed rename reserved an alias")
	}
	if _, err := db.Exec("DROP TRIGGER reject_username_update"); err != nil {
		t.Fatal(err)
	}
	rename("New-Owner", codes[0], 204)
	current := hit("GET", "/api/v1/auth/me", nil, cookies, 200)
	if !strings.Contains(current, `"username":"new-owner"`) || !strings.Contains(current, id) || !strings.Contains(current, `"is_admin":true`) {
		t.Fatalf("renamed sole administrator lost identity or session: %s", current)
	}
	rename("another-name", codes[0], 401)
	var stable string
	if err := db.QueryRow("SELECT user_id FROM username_aliases WHERE name_key='old-owner'").Scan(&stable); err != nil || stable != id {
		t.Fatal("former username did not reserve the stable owner")
	}
	hit("POST", "/api/v1/auth/register", registerRequest{Username: "OLD-OWNER", Email: "stranger@example.test", Password: password}, nil, 409)
	hit("POST", "/api/v1/auth/login", loginRequest{Email: "old-owner", Password: password, MFACode: codes[1]}, nil, 401)
	hit("POST", "/api/v1/auth/login", loginRequest{Email: "new-owner", Password: password, MFACode: codes[1]}, nil, 200)
}
