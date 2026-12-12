package adminapi

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestRegistrationEmailPolicyEnforcedByPublicAndInvitedSignup(t *testing.T) {
	e := newTestEnv(t)
	admin := e.register("operator", "operator@elsewhere.example", "password-long-enough")
	member := e.register("member", "member@elsewhere.example", "password-long-enough")
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(key string) (string, bool) { return testOrigin, key == "VERSIONLAB_PUBLIC_URL" },
	})
	if err != nil {
		t.Fatal(err)
	}
	e.mux = http.NewServeMux()
	proof := authapi.Register(e.mux, e.db, manager)
	Register(e.mux, e.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, e.db, manager)
	}, Options{Configuration: manager, ReauthenticateAdmin: proof})

	const config = "/api/v1/admin/configuration"
	const signup = "/api/v1/auth/register"
	update := func(changes map[string]any) {
		t.Helper()
		before := manager.Snapshot().Revision
		body := configurationPatch(before, changes)
		assertError(t, e.request(http.MethodPatch, config, member, body), http.StatusForbidden, "")
		rec := e.request(http.MethodPatch, config, admin, body)
		if rec.Code != http.StatusOK || manager.Snapshot().Revision == before {
			t.Fatalf("save live email rules: %d %s", rec.Code, rec.Body)
		}
	}
	reg := func(name, email, code string) map[string]string {
		return map[string]string{"username": name, "email": email, "password": "password-long-enough", "invite_code": code}
	}
	update(map[string]any{
		instanceconfig.AllowInvitationRegistrationKey:   true,
		instanceconfig.RegistrationEmailAllowDomainsKey: []string{"studio.example"},
		instanceconfig.RegistrationEmailBlockDomainsKey: []string{"studio.example"},
		instanceconfig.RegistrationEmailPatternKey:      `[a-z]+@studio\.example`,
	})
	policyResponse := e.request(http.MethodPost, signup, testClient{}, reg("blocked", "blocked@studio.example", ""))
	assertError(t, policyResponse, http.StatusForbidden, "not permitted for registration")
	if strings.Contains(policyResponse.Body.String(), "studio") || strings.Contains(policyResponse.Body.String(), "blocked@") {
		t.Fatal("public error revealed private registration policy data")
	}

	makeInvite := e.request(http.MethodPost, "/api/v1/admin/registration-invitations", admin,
		map[string]string{"email": "invite@studio.example"})
	assertError(t, makeInvite, http.StatusCreated, "")
	invite := decodeJSONBody[struct {
		Code string `json:"code"`
	}](t, makeInvite)
	assertError(t, e.request(http.MethodPost, signup, testClient{}, reg("invited", "invite@studio.example", invite.Code)),
		http.StatusForbidden, "not permitted for registration")
	update(map[string]any{instanceconfig.RegistrationEmailBlockDomainsKey: []string{}})
	assertError(t, e.request(http.MethodPost, signup, testClient{}, reg("invited", "invite@studio.example", invite.Code)),
		http.StatusCreated, "")
	assertError(t, e.request(http.MethodPost, signup, testClient{}, reg("subdomain", "subdomain@sub.studio.example", "")),
		http.StatusForbidden, "not permitted for registration")
	assertError(t, e.request(http.MethodPost, signup, testClient{}, reg("pattern", "not+matching@studio.example", "")),
		http.StatusForbidden, "not permitted for registration")
	assertError(t, e.request(http.MethodPost, signup, testClient{}, reg("valid", "VALID@STUDIO.EXAMPLE", "")),
		http.StatusCreated, "")

	existing, _ := e.login("member@elsewhere.example", "password-long-enough")
	assertError(t, existing, http.StatusOK, "")
	// Administrators still control deliberate, directly provisioned exceptions.
	assertError(t, e.request(http.MethodPost, "/api/v1/admin/users", admin, reg("manual", "manual@elsewhere.example", "")),
		http.StatusCreated, "")
}
