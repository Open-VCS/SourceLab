package authapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/go-webauthn/webauthn/protocol"
)

func TestPasskeyConfigurationAndBrowserChallenge(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "passkeys.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err = store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(db, testConfig())
	s.instanceManager = manager
	s.cfg.publicURL = "https://forge.example.test:443"
	s.cfg.allowedOrigins = []string{"https://forge.example.test"}
	s.cfg.secureCookies = true
	mux := newTestMux(s)
	want := func(path, method, origin, body string, cookies []*http.Cookie, csrf bool, status int) *http.Cookie {
		t.Helper()
		rec := credentialRequest(mux, method, path, body, origin, cookies, csrf)
		if rec.Code != status {
			t.Fatalf("%s %s: %d want %d %s", method, path, rec.Code, status, rec.Body)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == passkeyCookie {
				return c
			}
		}
		return nil
	}
	origin := "https://forge.example.test"
	want(PasskeyLoginStartPath, "POST", origin, `{}`, nil, false, 503)
	snapshot := manager.Snapshot()
	if _, err = manager.Update(snapshot.Revision, map[string]json.RawMessage{instanceconfig.WebPasskeysEnabledKey: []byte("true")}); err != nil {
		t.Fatal(err)
	}
	wa, got := s.passkeyRP()
	if wa == nil || got != origin || wa.Config.RPID != "forge.example.test" || wa.Config.AuthenticatorSelection.UserVerification != protocol.VerificationRequired || wa.Config.AuthenticatorSelection.ResidentKey != protocol.ResidentKeyRequirementRequired {
		t.Fatalf("unexpected configured relying party %v %s", wa, got)
	}
	want(PasskeyLoginStartPath, "POST", "https://alias.example.test", `{}`, nil, false, 403)
	first := want(PasskeyLoginStartPath, "POST", origin, `{}`, nil, false, 200)
	if first == nil || !first.HttpOnly || !first.Secure || first.SameSite != http.SameSiteStrictMode || first.Path != passkeyBase || first.MaxAge != 180 {
		t.Fatalf("insecure challenge cookie: %+v", first)
	}
	want(PasskeyLoginFinishPath, "POST", origin, `{"credential":{}}`, nil, false, 401)
	// New start in this browser supersedes its earlier challenge, not
	// another browser's. The store only keeps a digest of the cookie.
	second := want(PasskeyLoginStartPath, "POST", origin, `{}`, []*http.Cookie{first}, false, 200)
	if second == nil || first.Value == second.Value {
		t.Fatal("did not rotate challenge")
	}
	var records []store.WebPasskeyChallenge
	if err := s.orm.Find(&records).Error; err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].ID != passkeyID([]byte(second.Value)) || strings.Contains(records[0].Options, second.Value) {
		t.Fatalf("invalid stored challenge records: %d", len(records))
	}
	if e := s.orm.Model(&store.WebPasskeyChallenge{}).Where("id=?", records[0].ID).Update("valid_until", time.Now().Add(-time.Second).Unix()).Error; e != nil {
		t.Fatal(e)
	}
	want(PasskeyLoginFinishPath, "POST", origin, `{"credential":{}}`, []*http.Cookie{second}, false, 401)
	s.cfg.publicURL = "http://forge.example.test"
	if wa, _ := s.passkeyRP(); wa != nil {
		t.Fatal("passkeys enabled on plain HTTP")
	}
	s.cfg.publicURL = "http://localhost:8080"
	if wa, _ := s.passkeyRP(); wa == nil {
		t.Fatal("configured localhost development URL refused")
	}
}
