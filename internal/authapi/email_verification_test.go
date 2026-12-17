package authapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/instancemail"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
)

func TestMailboxVerificationUsesOnlyCurrentAccountAndVerifiedRelay(t *testing.T) {
	s := newTestServer(t)
	relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{STARTTLS: true})
	newManager := func(name string, enabled, readOnly bool) *instanceconfig.Manager {
		t.Helper()
		manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), name+".toml"), instanceconfig.Options{
			Getenv: func(string) (string, bool) { return "", false },
			Seed: map[string]any{
				"smtp.email_verification_enabled": enabled, "instance.read_only": readOnly,
				"smtp.address": relay.Address, "smtp.from": "forge@example.test", "smtp.ca_file": relay.CAFile,
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return manager
	}
	s.instanceManager = newManager("default", false, false)
	mux := newTestMux(s)
	const (
		email    = "first@example.test"
		password = "mailbox-test-disposable-password"
		request  = emailVerificationPath + "/request"
		confirm  = emailVerificationPath + "/confirm"
	)
	register := func(username, address string) []*http.Cookie {
		t.Helper()
		res := postJSON(t, mux, "/api/v1/auth/register", registerRequest{Username: username, Email: address, Password: password})
		if res.Code != http.StatusCreated {
			t.Fatalf("register = %d", res.Code)
		}
		return res.Result().Cookies()
	}
	first := register("first", email)
	other := register("other", "other@example.test")
	call := func(status int, method, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		res := credentialRequest(mux, method, path, body, testPublicURL, cookies, true)
		if res.Code != status {
			t.Fatalf("%s %s = %d, expected %d: %s", method, path, res.Code, status, res.Body)
		}
		return res
	}
	checkView := func(cookies []*http.Cookie, available, pending, verified bool) {
		t.Helper()
		res := call(http.StatusOK, http.MethodGet, emailVerificationPath, "", cookies)
		var view emailVerificationView
		if err := json.Unmarshal(res.Body.Bytes(), &view); err != nil || view.Available != available || view.Pending != pending || view.Verified != verified ||
			res.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("unexpected verification state: %+v %v", view, err)
		}
	}
	noMail := func() {
		t.Helper()
		select {
		case <-relay.Messages:
			t.Fatal("an unexpected mail was sent")
		default:
		}
	}
	checkView(first, false, false, false)
	call(http.StatusForbidden, http.MethodPost, request, "{}", first)
	s.instanceManager = newManager("enabled", true, false)
	call(http.StatusUnauthorized, http.MethodPost, request, "{}", nil)
	for _, tc := range []struct {
		origin string
		csrf   bool
	}{{testPublicURL, false}, {"https://another.example.test", true}} {
		if res := credentialRequest(mux, http.MethodPost, request, "{}", tc.origin, first, tc.csrf); res.Code != http.StatusForbidden {
			t.Fatalf("untrusted request = %d", res.Code)
		}
	}
	call(http.StatusBadRequest, http.MethodPost, request, `{"email":"other@example.test"}`, first)
	call(http.StatusBadRequest, http.MethodPost, request, "null", first)
	noMail()
	res := call(http.StatusAccepted, http.MethodPost, request, "{}", first)
	var code string
	select {
	case got := <-relay.Messages:
		if got.To != "RCPT TO:<"+email+">" || !strings.Contains(got.Data, "Subject: Verify your SourceLab email") ||
			strings.Contains(got.Data, "http:") || strings.Contains(got.Data, "other@example.test") {
			t.Fatal("verification mail had an unexpected envelope or message")
		}
		for _, line := range strings.Split(got.Data, "\n") {
			if instancemail.ValidVerificationCode(strings.TrimSpace(line)) {
				code = strings.TrimSpace(line)
			}
		}
	case <-time.After(time.Second):
		t.Fatal("no message reached the authenticated loopback relay")
	}
	if code == "" || strings.Contains(res.Body.String(), code) {
		t.Fatal("verification code missing from envelope or present in HTTP response")
	}

	id := accountID(t, s, email)
	row, err := readVerificationState(s.orm, id)
	if err != nil || row.CodeDigest == code || row.AddressDigest == email || row.VerifiedUnix != 0 ||
		row.CodeDigest != verificationCodeDigest(row, code) || row.ExpiresUnix-row.RequestedUnix != 900 {
		t.Fatal("the stored challenge did not contain the expected digest and expiry")
	}
	checkView(first, true, true, false)
	checkView(other, true, false, false)
	// A new router/process sharing the database honours both durable limits.
	replica := newServer(s.db, s.cfg)
	replica.instanceManager = s.instanceManager
	mux = newTestMux(replica)
	for _, client := range [][]*http.Cookie{first, other} {
		blocked := call(http.StatusTooManyRequests, http.MethodPost, request, "{}", client)
		if blocked.Header().Get("Retry-After") == "" {
			t.Fatal("cooldown did not include Retry-After")
		}
	}
	noMail()
	jsonCode, _ := json.Marshal(map[string]string{"code": code})
	call(http.StatusUnprocessableEntity, http.MethodPost, confirm, string(jsonCode), other)
	call(http.StatusOK, http.MethodPost, confirm, string(jsonCode), first)
	call(http.StatusUnprocessableEntity, http.MethodPost, confirm, string(jsonCode), first)
	checkView(first, true, false, true)
	checkView(other, true, false, false)
	call(http.StatusConflict, http.MethodPost, request, "{}", first)
	noMail()

	// Real credential change followed by reverting the address does not
	// restore verification, and the existing cooldown still applies.
	for _, address := range []string{"replacement@example.test", email} {
		mux = newTestMux(s)
		body, _ := json.Marshal(accountCredentialChange{CurrentPassword: password, Email: &address})
		res = call(http.StatusOK, http.MethodPatch, "/api/v1/auth/credentials", string(body), first)
		first = res.Result().Cookies()
		checkView(first, true, false, false)
		call(http.StatusUnprocessableEntity, http.MethodPost, confirm, string(jsonCode), first)
	}
	rowAfter, err := readVerificationState(s.orm, id)
	if err != nil || rowAfter.Generation != row.Generation+2 || rowAfter.RequestedUnix != row.RequestedUnix ||
		rowAfter.CodeDigest != "" || rowAfter.VerifiedUnix != 0 {
		t.Fatal("address changes did not revoke proof and preserve the cooldown")
	}
	s.instanceManager = newManager("readonly", true, true)
	checkView(first, false, false, false)
	call(http.StatusForbidden, http.MethodPost, request, "{}", first)
	noMail()
}

func TestEmailCodeExpiryAndFailedAttempts(t *testing.T) {
	s := newTestServer(t)
	account := userRecord{id: "local-test-account", email: "current@example.test"}
	code, err := newURLSafeToken()
	if err != nil {
		t.Fatal(err)
	}
	const now = 2000
	row, err := s.issueVerificationCode(account, code, now)
	if err != nil {
		t.Fatal(err)
	}
	if verified, err := s.acceptVerificationCode(account, code, row.ExpiresUnix); verified || err != nil {
		t.Fatalf("expired proof: verified=%v, err=%v", verified, err)
	}
	for i := range verificationAttempts {
		if verified, err := s.acceptVerificationCode(account, "wrong", now+int64(i)); verified || err != nil {
			t.Fatalf("incorrect proof at attempt %d: verified=%v err=%v", i+1, verified, err)
		}
	}
	if verified, err := s.acceptVerificationCode(account, code, now+verificationAttempts); verified || err != nil {
		t.Fatalf("exhausted proof was admitted: verified=%v err=%v", verified, err)
	}
	next, err := newURLSafeToken()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.issueVerificationCode(account, next, now+verificationUserWait); err != nil {
		t.Fatal(err)
	}
	if verified, err := s.acceptVerificationCode(account, code, now+verificationUserWait); verified || err != nil {
		t.Fatalf("superseded proof was admitted: verified=%v err=%v", verified, err)
	}
	if verified, err := s.acceptVerificationCode(account, next, now+verificationUserWait); !verified || err != nil {
		t.Fatalf("new valid proof rejected: verified=%v err=%v", verified, err)
	}
	if err := store.InvalidateAccountEmailVerification(s.orm, account.id); err != nil {
		t.Fatal(err)
	}
	if row, err := readVerificationState(s.orm, account.id); err != nil || row.VerifiedUnix != 0 || row.CodeDigest != "" {
		t.Fatal("stored proof was not revoked")
	}
}
