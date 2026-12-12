package authapi

import (
	"net/http"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/websession"
)

func TestNewWebSessionStoresOnlyDigests(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	w := postJSON(t, mux, "/api/v1/auth/register", registerRequest{
		Username: "session-digest", Email: "session-digest@example.test", Password: "test-only-password",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("test registration failed: %d", w.Code)
	}
	cookies := map[string]string{}
	for _, cookie := range w.Result().Cookies() {
		cookies[cookie.Name] = cookie.Value
	}
	rawSession, rawCSRF := cookies[sessionCookieName], cookies[csrfCookieName]
	if !websession.ValidRaw(rawSession) || !websession.ValidRaw(rawCSRF) {
		t.Fatal("registration did not return valid raw cookies")
	}
	var sessionDigest, csrfDigest string
	if err := s.db.QueryRow("SELECT session_token, csrf_token FROM sessions").Scan(&sessionDigest, &csrfDigest); err != nil ||
		sessionDigest != websession.IDDigest(rawSession) || csrfDigest != websession.CSRFDigest(rawCSRF) ||
		!websession.ValidDigest(sessionDigest) || !websession.ValidDigest(csrfDigest) {
		t.Fatal("new session was not stored as valid at-rest digests")
	}
	if websession.IDDigest(rawSession) == websession.CSRFDigest(rawSession) {
		t.Fatal("session and CSRF digest domains overlap")
	}
}
