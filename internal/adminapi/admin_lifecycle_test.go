package adminapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type adminLifecycleBody struct {
	io.Reader
	once         sync.Once
	readBoundary func()
}

func (body *adminLifecycleBody) Read(p []byte) (int, error) {
	body.once.Do(body.readBoundary)
	return body.Reader.Read(p)
}

func TestAdminLifecycleRejectsAuthorityRevokedDuringRequest(t *testing.T) {
	for _, action := range []struct{ method, path, payload string }{
		{http.MethodPatch, "/api/v1/admin/users/target", `{"is_admin":true}`},
		{http.MethodPost, "/api/v1/admin/users", `{"username":"late-admin","email":"late@example.test","password":"disposable-fixture-password","is_admin":true}`},
	} {
		t.Run(action.method, func(t *testing.T) {
			env := newTestEnv(t)
			owner := env.register("lifecycleowner", "owner@example.test", "fixture-owner-password")
			other := env.register("lifecyclepeer", "peer@example.test", "fixture-peer-password")
			target := env.register("lifecycletarget", "target@example.test", "fixture-target-password")
			users := "/api/v1/admin/users/"
			assertError(t, env.request(http.MethodPatch, users+other.UserID, owner, map[string]bool{"is_admin": true}), http.StatusOK, "")
			path := strings.ReplaceAll(action.path, "/target", "/"+target.UserID)
			body := &adminLifecycleBody{Reader: strings.NewReader(action.payload), readBoundary: func() {
				// Body decoding occurs after the outer route checks admin
				// authority, but before its transaction begins.
				assertError(t, env.request(http.MethodPatch, users+owner.UserID, other, map[string]bool{"is_admin": false}), http.StatusOK, "")
			}}
			r := httptest.NewRequest(action.method, path, body)
			r.Header.Set("Origin", testOrigin)
			r.Header.Set("X-CSRF-Token", owner.CSRF)
			r.AddCookie(&http.Cookie{Name: sessionCookie, Value: owner.Session})
			out := httptest.NewRecorder()
			env.mux.ServeHTTP(out, r)
			if out.Code != http.StatusForbidden {
				t.Fatalf("stale administrator performed a mutation: %d %s", out.Code, out.Body)
			}
			if n := env.count("SELECT COUNT(*) FROM users WHERE is_admin=? AND suspended=?", true, false); n != 1 {
				t.Fatalf("expected one active administrator, got %d", n)
			}
			if n := env.count("SELECT COUNT(*) FROM users WHERE (id=? AND is_admin=?) OR username=?", target.UserID, true, "late-admin"); n != 0 {
				t.Fatal("request with revoked authority changed the target")
			}
		})
	}
}
