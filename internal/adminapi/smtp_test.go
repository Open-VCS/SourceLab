package adminapi

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/testfixture"
)

func TestAdminSMTPTestRequiresConsentAndThrottlesAcrossServers(t *testing.T) {
	const path = "/api/v1/admin/smtp/test"
	e := newTestEnv(t)
	admin := e.register("operator", "operator@example.test", "password-long-enough")
	member := e.register("member", "member@example.test", "password-long-enough")
	body := map[string]string{"confirm_email": admin.Email}
	if got := e.request(http.MethodPost, path, admin, body); got.Code != http.StatusServiceUnavailable {
		t.Fatalf("unconfigured manager status %d", got.Code)
	}
	relay := testfixture.StartSMTPRelay(t, testfixture.SMTPRelayOptions{STARTTLS: true})
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "settings.toml"), instanceconfig.Options{
		Seed: map[string]any{"smtp.address": relay.Address, "smtp.from": "forge@example.test", "smtp.ca_file": relay.CAFile,
			"smtp.username": "fixture-relay-user", "smtp.password": "fixture-relay-secret"},
	})
	if err != nil {
		t.Fatal(err)
	}
	nextServer := func() {
		e.mux = http.NewServeMux()
		proof := authapi.Register(e.mux, e.db, manager)
		Register(e.mux, e.db, func(r *http.Request) (string, error) { return authapi.UserID(r, e.db, manager) }, Options{
			Configuration: manager, ReauthenticateAdmin: proof,
		})
	}
	nextServer()
	check := func(want int, method string, caller testClient, input any) {
		t.Helper()
		got := e.request(method, path, caller, input)
		if got.Code != want || strings.Contains(got.Body.String(), "fixture-relay-secret") {
			t.Fatalf("SMTP response %d: %s", got.Code, got.Body)
		}
	}
	check(http.StatusUnauthorized, http.MethodPost, testClient{}, body)
	check(http.StatusForbidden, http.MethodPost, member, body)
	fixture := e.request(http.MethodGet, "/api/v1/admin/configuration", admin, nil)
	for _, secret := range []string{"fixture-relay-secret", "fixture-relay-user", relay.CAFile} {
		if strings.Contains(fixture.Body.String(), secret) {
			t.Fatalf("SMTP setting leaked in browser config")
		}
	}
	check(http.StatusConflict, http.MethodPost, admin, map[string]string{"confirm_email": member.Email})
	withoutCSRF := admin
	withoutCSRF.CSRF = ""
	check(http.StatusForbidden, http.MethodPost, withoutCSRF, body)
	check(http.StatusBadRequest, http.MethodPost, admin, map[string]string{"confirm_email": admin.Email, "subject": "unsafe override"})
	select {
	case got := <-relay.Messages:
		t.Fatalf("earlier requests sent mail: %+v", got)
	default:
	}
	check(http.StatusNoContent, http.MethodPost, admin, body)
	select {
	case got := <-relay.Messages:
		if got.To != "RCPT TO:<"+admin.Email+">" || !strings.Contains(got.Data, "Subject: VersionLab SMTP test") {
			t.Fatalf("unexpected message: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("relay received no message")
	}
	nextServer()
	got := e.request(http.MethodPost, path, admin, body)
	if got.Code != http.StatusTooManyRequests || got.Header().Get("Retry-After") != "60" {
		t.Fatalf("cooldown did not survive rebuilding the admin server: %d %s", got.Code, got.Body)
	}
	select {
	case got := <-relay.Messages:
		t.Fatalf("cooldown was bypassed: %+v", got)
	default:
	}
}
