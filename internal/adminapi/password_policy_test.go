package adminapi

import (
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/authapi"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestLivePasswordMinimumAcrossLocalCredentialWrites(t *testing.T) {
	env := newTestEnv(t)
	const adminPassword = "original-admin-password"
	const legacyPassword = "old-key"
	admin := env.register("operator", "operator@example.test", adminPassword)
	member := env.register("member", "member@example.test", "initial-member-password")
	hash, err := authapi.HashPassword(legacyPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.Exec("UPDATE users SET password_hash=? WHERE id=?", hash, member.UserID); err != nil {
		t.Fatal(err)
	}

	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(name string) (string, bool) { return testOrigin, name == "VERSIONLAB_PUBLIC_URL" },
	})
	if err != nil {
		t.Fatal(err)
	}
	env.mux = http.NewServeMux()
	proof := authapi.Register(env.mux, env.db, manager)
	Register(env.mux, env.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, env.db, manager)
	}, Options{Configuration: manager, ReauthenticateAdmin: proof})

	save := env.request(http.MethodPatch, "/api/v1/admin/configuration", admin, configurationPatch(manager.Snapshot().Revision, map[string]any{
		instanceconfig.MinimumPasswordLengthKey:       18,
		instanceconfig.AllowInvitationRegistrationKey: true,
	}))
	assertError(t, save, http.StatusOK, "")
	public := env.request(http.MethodGet, "/api/v1/instance", testClient{}, nil)
	settings := decodeJSONBody[struct {
		Minimum int64 `json:"minimum_password_length"`
	}](t, public)
	if settings.Minimum != 18 || strings.Contains(public.Body.String(), legacyPassword) {
		t.Fatal("public signup policy missing or exposed credential data")
	}
	auth, member := env.login(member.Email, legacyPassword)
	assertError(t, auth, http.StatusOK, "")
	tooShort := strings.Repeat("😺", 17)
	adequate := strings.Repeat("😺", 18)

	create := func(name, pw, invite string) map[string]string {
		out := map[string]string{"username": name, "email": name + "@example.test", "password": pw}
		if invite != "" {
			out["invite_code"] = invite
		}
		return out
	}
	check := func(method, path string, actor testClient, fields any) {
		t.Helper()
		rec := env.request(method, path, actor, fields)
		assertError(t, rec, http.StatusUnprocessableEntity, "at least 18")
		if strings.Contains(rec.Body.String(), tooShort) {
			t.Fatal("password escaped into error body")
		}
	}
	check(http.MethodPost, "/api/v1/auth/register", testClient{}, create("newpublic", tooShort, ""))
	check(http.MethodPost, "/api/v1/admin/users", admin, create("created", tooShort, ""))
	inv := env.request(http.MethodPost, "/api/v1/admin/registration-invitations", admin, map[string]string{"email": "invited@example.test"})
	assertError(t, inv, http.StatusCreated, "")
	code := decodeJSONBody[struct{ Code string }](t, inv).Code
	check(http.MethodPost, "/api/v1/auth/register", testClient{}, create("invited", tooShort, code))
	assertError(t, env.request(http.MethodPost, "/api/v1/auth/register", testClient{}, create("invited", adequate, code)),
		http.StatusCreated, "")

	mutation := func(current, next string) map[string]string {
		return map[string]string{"current_password": current, "new_password": next}
	}
	check(http.MethodPatch, "/api/v1/auth/credentials", member, mutation(legacyPassword, tooShort))
	adminPath := "/api/v1/admin/users/" + member.UserID + "/credentials"
	check(http.MethodPatch, adminPath, admin, mutation(adminPassword, tooShort))
	if _, err := authapi.ResetPassword(t.Context(), env.db, member.Username, tooShort, manager); !errors.Is(err, authapi.ErrPasswordPolicy) {
		t.Fatalf("operator reset ignored effective policy, error class: %v", err)
	}

	assertError(t, env.request(http.MethodPatch, "/api/v1/auth/credentials", member, mutation(legacyPassword, adequate)), http.StatusOK, "")
	adminReplacement := "strong-new-admin-replacement"
	assertError(t, env.request(http.MethodPatch, adminPath, admin, mutation(adminPassword, adminReplacement)), http.StatusNoContent, "")
	auth, _ = env.login(member.Email, adminReplacement)
	assertError(t, auth, http.StatusOK, "")
	if _, err := authapi.ResetPassword(t.Context(), env.db, member.Username, "strong-new-operator-password", manager); err != nil {
		t.Fatal(err)
	}
	auth, _ = env.login(member.Email, "strong-new-operator-password")
	assertError(t, auth, http.StatusOK, "")
}
