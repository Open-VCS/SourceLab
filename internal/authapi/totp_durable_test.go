package authapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/mfa"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/pquerna/otp/totp"
)

func TestDurableTOTPProofAcrossIndependentServers(t *testing.T) {
	target, query := durableMFAFixture(t)
	open := func() *sql.DB {
		db, e := store.Open(t.Context(), target)
		if e != nil {
			t.Fatal(store.RedactDatabaseError(target, e))
		}
		t.Cleanup(func() { _ = db.Close() })
		return db
	}
	db := open()
	if n, _, e := store.SchemaStatus(t.Context(), db); e != nil || n != 0 {
		t.Fatal("needs an empty disposable database")
	}
	var version string
	if e := db.QueryRow(query).Scan(&version); e != nil {
		t.Fatal("cannot verify database version")
	}
	t.Logf("database: %s", version)
	if (os.Getenv("VERSIONLAB_TEST_TOTP_DB_ENGINE") == "mariadb") != strings.Contains(strings.ToLower(version), "mariadb") {
		t.Fatal("unexpected engine")
	}
	if e := store.Migrate(t.Context(), db); e != nil {
		t.Fatal(e)
	}
	var clock atomic.Int64
	clock.Store(time.Now().UTC().Truncate(30 * time.Second).Unix())
	key, _ := mfa.Key(strings.Repeat("74", 32))
	newInstance := func(db *sql.DB, configured bool) *httptest.Server {
		s := newServer(db, testConfig())
		if configured {
			s.totpCipher = key
		}
		s.totpClock = func() time.Time { return time.Unix(clock.Load(), 0) }
		mux := newTestMux(s)
		// Move the real login buckets forward with the simulated TOTP steps.
		// Both requests in each race still share the same instant and guard.
		s.loginGuard.now = s.totpClock
		h := httptest.NewServer(mux)
		t.Cleanup(h.Close)
		return h
	}
	a, b := newInstance(db, true), newInstance(open(), true)
	client := &http.Client{Timeout: 6 * time.Second}
	type reply struct {
		status  int
		body    []byte
		cookies []*http.Cookie
		err     error
	}
	hit := func(h *httptest.Server, method, path string, v any, cookies []*http.Cookie, withCSRF bool) reply {
		raw, e := json.Marshal(v)
		if e != nil {
			return reply{err: e}
		}
		r, e := http.NewRequest(method, h.URL+path, bytes.NewReader(raw))
		if e != nil {
			return reply{err: e}
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", testPublicURL)
		for _, c := range cookies {
			r.AddCookie(c)
			if withCSRF && c.Name == csrfCookieName {
				r.Header.Set("X-CSRF-Token", c.Value)
			}
		}
		resp, e := client.Do(r)
		if e != nil {
			return reply{err: e}
		}
		defer resp.Body.Close()
		body, e := io.ReadAll(resp.Body)
		return reply{resp.StatusCode, body, resp.Cookies(), e}
	}
	deadline := func(r reply) time.Time {
		t.Helper()
		for _, cookie := range r.cookies {
			if cookie.Name == sessionCookieName && cookie.Value != "" && !cookie.Expires.IsZero() {
				return cookie.Expires
			}
		}
		t.Fatal("missing replacement session deadline")
		return time.Time{}
	}
	require := func(r reply, want int) {
		t.Helper()
		if r.err != nil || r.status != want {
			t.Fatalf("HTTP %d, wanted %d, error %v", r.status, want, r.err)
		}
	}
	const password = "disposable-race-password"
	const email = "mfa-race@example.test"
	raw := hit(a, "POST", "/api/v1/auth/register", registerRequest{Username: "mfa-race", Email: email, Password: password}, nil, false)
	require(raw, 201)
	const setup = "/api/v1/auth/totp/setup"
	const confirm = "/api/v1/auth/totp/confirm"
	require(hit(a, "POST", setup, totpInput{Password: password}, nil, true), 401)
	require(hit(a, "POST", setup, totpInput{Password: password}, raw.cookies, false), 403)
	require(hit(a, "POST", setup, totpInput{Password: "incorrect"}, raw.cookies, true), 401)
	proposal := hit(a, "POST", setup, totpInput{Password: password}, raw.cookies, true)
	require(proposal, 200)
	var enrollment struct {
		Secret string `json:"secret"`
	}
	if json.Unmarshal(proposal.body, &enrollment) != nil || enrollment.Secret == "" {
		t.Fatal("missing enrollment secret")
	}
	otp := func() string {
		code, e := totp.GenerateCode(enrollment.Secret, time.Unix(clock.Load(), 0))
		if e != nil {
			t.Fatal("generate failed")
		}
		return code
	}
	accepted := hit(b, "POST", confirm, totpInput{Password: password, Code: otp()}, raw.cookies, true)
	require(accepted, 200)
	if !deadline(accepted).Equal(deadline(raw)) {
		t.Fatal("enabling MFA changed the session deadline")
	}
	var rec struct {
		Codes []string `json:"recovery_codes"`
	}
	if json.Unmarshal(accepted.body, &rec) != nil || len(rec.Codes) != mfa.RecoveryCount {
		t.Fatal("missing recovery codes")
	}
	require(hit(a, "GET", "/api/v1/auth/me", nil, raw.cookies, false), 401)
	require(hit(a, "GET", "/api/v1/auth/me", nil, accepted.cookies, false), 200)
	var cipher, hashes string
	if e := db.QueryRow("SELECT encrypted_secret, recovery_digests FROM web_totp").Scan(&cipher, &hashes); e != nil || strings.Contains(cipher, enrollment.Secret) || strings.Contains(hashes, rec.Codes[0]) {
		t.Fatal("credentials not protected at rest")
	}
	login := func(h *httptest.Server, proof string) reply {
		return hit(h, "POST", "/api/v1/auth/login", loginRequest{Email: email, Password: password, MFACode: proof}, nil, false)
	}
	challenged := login(a, "")
	require(challenged, 401)
	if len(challenged.cookies) != 0 || !bytes.Contains(challenged.body, []byte("mfa_required")) {
		t.Fatal("password-only login did not require a second factor")
	}
	race := func(proof string) {
		t.Helper()
		pending := make(chan struct{})
		result := make(chan reply, 2)
		var wg sync.WaitGroup
		for _, h := range []*httptest.Server{a, b} {
			wg.Go(func() { <-pending; result <- login(h, proof) })
		}
		close(pending)
		wg.Wait()
		close(result)
		success, refused := 0, 0
		for r := range result {
			if r.err != nil {
				t.Fatal(r.err)
			}
			switch {
			case r.status == 200 && len(r.cookies) == 2:
				success++
			case r.status == 401 && len(r.cookies) == 0 && bytes.Contains(r.body, []byte("mfa_invalid")):
				refused++
			default:
				t.Fatalf("unexpected race HTTP %d", r.status)
			}
		}
		if success != 1 || refused != 1 {
			t.Fatalf("got %d sessions and %d rejections", success, refused)
		}
	}
	for i := range 3 {
		clock.Add(60)
		race(otp())
		race(rec.Codes[i])
	}
	var count int
	if e := db.QueryRow("SELECT COUNT(*) FROM sessions").Scan(&count); e != nil || count != 7 {
		t.Fatalf("expected just seven durable sessions, got %d", count)
	}
	keyless := newInstance(open(), false)
	require(login(keyless, ""), 401)
	clock.Add(60)
	require(login(keyless, otp()), 401)
	recovered := login(keyless, rec.Codes[3])
	require(recovered, 200)
	require(login(a, rec.Codes[3]), 401)
	gone := hit(keyless, "POST", "/api/v1/auth/totp/disable", totpInput{Password: password, Code: rec.Codes[4]}, recovered.cookies, true)
	require(gone, 204)
	if !deadline(gone).Equal(deadline(recovered)) {
		t.Fatal("disabling MFA changed the session deadline")
	}
	require(login(a, ""), 200)
}
func durableMFAFixture(t *testing.T) (string, string) {
	t.Helper()
	engine := os.Getenv("VERSIONLAB_TEST_TOTP_DB_ENGINE")
	if engine == "" || engine == "sqlite" {
		return "sqlite://" + filepath.Join(t.TempDir(), "mfa.db"), "SELECT sqlite_version()"
	}
	if engine != "postgres" && engine != "mysql" && engine != "mariadb" {
		t.Fatal("select a supported disposable engine")
	}
	port, e := strconv.ParseUint(os.Getenv("VERSIONLAB_TEST_TOTP_DB_PORT"), 10, 16)
	if e != nil || port < 1024 {
		t.Fatal("expected unprivileged loopback fixture port")
	}
	dsn := url.URL{Scheme: engine, Host: fmt.Sprintf("127.0.0.1:%d", port), Path: "/versionlab_totp_ci", User: url.UserPassword("versionlab_test", "versionlab_test")}
	if engine == "postgres" {
		dsn.RawQuery = "sslmode=disable"
		return dsn.String(), "SHOW server_version"
	}
	dsn.RawQuery = "charset=utf8mb4&timeout=5s"
	return dsn.String(), "SELECT VERSION()"
}
