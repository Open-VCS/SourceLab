package authapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func requireThrottledLogin(t *testing.T, w *httptest.ResponseRecorder, delay string) {
	t.Helper()
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != delay || w.Header().Get("Cache-Control") != "no-store" ||
		len(w.Result().Cookies()) != 0 || w.Body.String() != "{\"error\":\"too many sign-in attempts; try again later\"}\n" {
		t.Fatalf("throttled login: %d, Retry-After=%q, cookies=%d, %s", w.Code, w.Header().Get("Retry-After"), len(w.Result().Cookies()), w.Body)
	}
}

func TestLoginAccountBudgetAcrossAliasesAndClients(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	now := time.Unix(1_800_000_000, 0)
	s.loginGuard.now = func() time.Time { return now }
	const password = "test-password-correct"
	for _, username := range []string{"release-user", "another-user"} {
		rec := postJSON(t, mux, "/api/v1/auth/register", registerRequest{Username: username, Email: username + "@example.test", Password: password})
		if rec.Code != http.StatusCreated {
			t.Fatalf("register: %d %s", rec.Code, rec.Body)
		}
	}
	login := func(i int, identifier, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(loginRequest{Email: identifier, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(string(body)))
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:8081", i)
		req.Header.Set("Origin", testPublicURL)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	for i := range loginAccountBurst {
		identifier := " RELEASE-USER "
		if i%2 == 0 {
			identifier = "Release-User@EXAMPLE.test"
		}
		if w := login(i+1, identifier, "wrong-test-password"); w.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d %s", i, w.Code, w.Body)
		}
	}
	requireThrottledLogin(t, login(101, "release-user", password), "15")
	// A different account at the same client remains available.
	if w := login(101, "another-user", password); w.Code != http.StatusOK {
		t.Fatalf("different account throttled: %d", w.Code)
	}
	now = now.Add(14 * time.Second)
	requireThrottledLogin(t, login(101, "release-user@example.test", password), "1")
	now = now.Add(time.Second)
	for range 2 {
		// A successful sign-in refunds its account reservation (but not the
		// client token). Previous denials cannot extend the timeout.
		if w := login(101, "release-user", password); w.Code != http.StatusOK || len(w.Result().Cookies()) != 2 {
			t.Fatalf("valid login after refill: %d %s", w.Code, w.Body)
		}
	}
	for range loginAccountBurst {
		if w := login(180, " unknown-user@example.test ", "arbitrary"); w.Code != http.StatusUnauthorized {
			t.Fatalf("unknown actor login: %d %s", w.Code, w.Body)
		}
	}
	requireThrottledLogin(t, login(181, "UNKNOWN-USER@EXAMPLE.TEST", "arbitrary"), "15")
}

func TestLoginClientBudgetAndBodyBounds(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	now := time.Unix(1_800_000_000, 0)
	s.loginGuard.now = func() time.Time { return now }
	send := func(i int, body, peer, origin string, chunked bool) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/v1/auth/login", strings.NewReader(body))
		req.RemoteAddr = peer
		if chunked {
			req.ContentLength = -1
		}
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("192.0.2.%d", i))
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	const A = "203.0.113.11:40001"
	const B = "203.0.113.12:40001"
	for i := range loginClientBurst {
		if w := send(i, "not-json", A, "http://untrusted.example", false); w.Code != http.StatusForbidden {
			t.Fatal("origin protection changed")
		}
	}
	for i := range loginClientBurst {
		if w := send(i, "not-json", A, testPublicURL, false); w.Code != http.StatusBadRequest {
			t.Fatalf("malformed body: %d %s", w.Code, w.Body)
		}
	}
	requireThrottledLogin(t, send(200, `{"email":"unused","password":"test"}`, A, testPublicURL, false), "2")
	if w := send(201, "{}"+strings.Repeat(" ", loginMaxBody), B, testPublicURL, true); w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized chunked body: %d %s", w.Code, w.Body)
	}
	if w := send(202, "{} {}", B, testPublicURL, false); w.Code != http.StatusBadRequest {
		t.Fatalf("trailing JSON: %d", w.Code)
	}
	now = now.Add(loginClientRate)
	if w := send(203, `{"email":"nobody","password":"test"}`, A, testPublicURL, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("client did not refill: %d", w.Code)
	}
}

func TestLoginVerifierBusyAndLimiterCapacity(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)
	if w := postJSON(t, mux, "/api/v1/auth/register", registerRequest{Username: "worker", Email: "worker@example.test", Password: "correct-test-password"}); w.Code != http.StatusCreated {
		t.Fatalf("register: %d %s", w.Code, w.Body)
	}
	for range loginHashSlots {
		s.loginGuard.slots <- struct{}{}
	}
	login := loginRequest{Email: "worker", Password: "correct-test-password"}
	requireThrottledLogin(t, postJSON(t, mux, "/api/v1/auth/login", login), "1")
	if len(s.loginGuard.accounts) != 0 {
		t.Fatal("busy hashing charged an account")
	}
	for range loginHashSlots {
		<-s.loginGuard.slots
	}
	if w := postJSON(t, mux, "/api/v1/auth/login", login); w.Code != http.StatusOK {
		t.Fatalf("retry after busy verifier: %d %s", w.Code, w.Body)
	}

	limiter := newLoginLimits()
	now := time.Unix(1_800_000_000, 0)
	limiter.now = func() time.Time { return now }
	for i := range loginKeyLimit {
		key := strconv.Itoa(i)
		if limiter.takeClient(key) != 0 || limiter.takeAccount(limiter.hash(key)) != 0 {
			t.Fatalf("initial key %d rejected", i)
		}
	}
	if limiter.takeClient("capacity") != loginPruneRate || limiter.takeAccount(limiter.hash("capacity")) != loginPruneRate ||
		len(limiter.clients) != loginKeyLimit || len(limiter.accounts) != loginKeyLimit {
		t.Fatal("limiter overflow evicted guards or allocated beyond capacity")
	}
	if limiter.takeClient("0") != 0 {
		t.Fatal("existing clients could not use remaining budget at capacity")
	}
	now = now.Add(loginEntryTTL + loginPruneRate)
	if limiter.takeClient("capacity") != 0 || limiter.takeAccount(limiter.hash("capacity")) != 0 ||
		len(limiter.clients) != 1 || len(limiter.accounts) != 1 {
		t.Fatal("active maps did not prune expired guards")
	}
}
