package authapi

import (
	"net/http"
	"testing"
)

func TestSaveAppearance(t *testing.T) {
	s := newTestServer(t)
	mux := http.NewServeMux()
	s.routes(mux)
	_, session, csrf := registerLoreUser(t, mux)
	const path = "/api/v1/user/appearance"
	prefs := appearance{Theme: "forest", Scheme: "dark", Motion: "reduced"}
	for _, tokens := range [][2]string{{"", ""}, {session, ""}} {
		if rec := doLoreRequest(t, mux, http.MethodPut, path, prefs, tokens[0], tokens[1]); rec.Code < 400 {
			t.Fatal("missing session or CSRF accepted")
		}
	}
	if rec := doLoreRequest(t, mux, http.MethodPut, path, appearance{Theme: "unknown"}, session, csrf); rec.Code != 422 {
		t.Fatalf("unknown theme: %d", rec.Code)
	}
	if rec := doLoreRequest(t, mux, http.MethodPut, path, prefs, session, csrf); rec.Code != 200 {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	me := doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/me", nil, session, csrf)
	if got := decodeAuthUser(t, me).User.Appearance; got == nil || *got != prefs {
		t.Fatal("appearance not stored")
	}
}
