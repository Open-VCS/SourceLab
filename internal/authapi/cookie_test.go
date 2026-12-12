package authapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAuthCookieFlags(t *testing.T) {
	rec := httptest.NewRecorder()
	setAuthCookies(rec, config{secureCookies: false}, "session-token", "csrf-token", time.Now().Add(defaultWebSessionLifetime))

	cookies := map[string]*http.Cookie{}
	for _, cookie := range rec.Result().Cookies() {
		cookies[cookie.Name] = cookie
	}

	session := cookies[sessionCookieName]
	if session == nil {
		t.Fatal("session cookie missing")
	}
	if !session.HttpOnly {
		t.Fatal("session cookie must be HttpOnly")
	}
	if session.Secure {
		t.Fatal("localhost session cookie must not be Secure")
	}
	if session.SameSite != http.SameSiteStrictMode {
		t.Fatal("session cookie must be SameSite=Strict")
	}

	csrf := cookies[csrfCookieName]
	if csrf == nil {
		t.Fatal("csrf cookie missing")
	}
	if csrf.HttpOnly {
		t.Fatal("csrf cookie must be readable by JavaScript")
	}
	if csrf.Secure != session.Secure {
		t.Fatal("csrf and session cookies must share the Secure flag")
	}
}

func TestSecureCookiesOnPublicHTTPS(t *testing.T) {
	rec := httptest.NewRecorder()
	setAuthCookies(rec, config{secureCookies: true}, "session-token", "csrf-token", time.Now().Add(defaultWebSessionLifetime))
	for _, cookie := range rec.Result().Cookies() {
		if !cookie.Secure {
			t.Fatalf("cookie %q must be Secure for HTTPS origins", cookie.Name)
		}
	}
}

func TestClearAuthCookies(t *testing.T) {
	rec := httptest.NewRecorder()
	clearAuthCookies(rec, config{secureCookies: false})
	cookies := rec.Result().Cookies()
	if len(cookies) != 4 {
		t.Fatalf("clear cookies = %d, want 4 including legacy deletions", len(cookies))
	}
	for _, cookie := range cookies {
		if cookie.MaxAge >= 0 {
			t.Fatalf("cookie %q MaxAge = %d, want negative", cookie.Name, cookie.MaxAge)
		}
		if cookie.Value != "" {
			t.Fatalf("cookie %q value = %q, want empty", cookie.Name, cookie.Value)
		}
	}
}
