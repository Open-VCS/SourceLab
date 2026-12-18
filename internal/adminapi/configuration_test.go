package adminapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

const configurationEndpoint = "/api/v1/admin/configuration"

type configurationJSON struct {
	Revision string               `json:"revision"`
	Settings []configurationField `json:"settings"`
}

type configurationField struct {
	Key            string          `json:"key"`
	Source         string          `json:"source"`
	Environment    string          `json:"environment"`
	Value          json.RawMessage `json:"value"`
	RunningValue   json.RawMessage `json:"running_value"`
	Default        json.RawMessage `json:"default"`
	Editable       bool            `json:"editable"`
	Sensitive      bool            `json:"sensitive"`
	Restart        bool            `json:"restart_required"`
	RestartPending bool            `json:"restart_pending"`
}

func configurationTestOptions(values map[string]string) instanceconfig.Options {
	return instanceconfig.Options{Getenv: func(key string) (string, bool) {
		value, found := values[key]
		return value, found
	}}
}

func configurationFixture(t *testing.T, values map[string]string) (*testEnv, string) {
	t.Helper()
	env := newTestEnv(t)
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	manager, err := instanceconfig.Open(path, configurationTestOptions(values))
	if err != nil {
		t.Fatal(err)
	}

	env.mux = http.NewServeMux()
	authapi.Register(env.mux, env.db, manager)
	Register(env.mux, env.db, func(r *http.Request) (string, error) {
		return authapi.UserID(r, env.db, manager)
	}, Options{Configuration: manager})
	return env, path
}

func configurationResponse(t *testing.T, rec *httptest.ResponseRecorder) configurationJSON {
	t.Helper()
	assertError(t, rec, http.StatusOK, "")
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		t.Errorf("configuration response must not be stored: %v", rec.Header())
	}
	got := decodeJSONBody[configurationJSON](t, rec)
	if got.Revision == "" || len(got.Settings) == 0 {
		t.Fatal("configuration response has no revision or settings")
	}
	return got
}

func (c configurationJSON) field(t *testing.T, name string) configurationField {
	t.Helper()
	for _, setting := range c.Settings {
		if setting.Key == name {
			return setting
		}
	}
	t.Fatalf("setting %s not present", name)
	return configurationField{}
}

func configurationPatch(revision string, changes map[string]any) map[string]any {
	return map[string]any{"revision": revision, "changes": changes}
}

func readConfigurationTestFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestConfigurationRequiresAdminSessionAndCSRF(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	bob := env.register("bob", "bob@example.test", "password-bob")
	seen := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	request := configurationPatch(seen.Revision, map[string]any{"instance.name": "Not authorized"})
	before := readConfigurationTestFile(t, path)

	for _, check := range []struct {
		name   string
		client testClient
		method string
		status int
	}{
		{"anonymous GET", testClient{}, http.MethodGet, http.StatusUnauthorized},
		{"non-admin GET", bob, http.MethodGet, http.StatusForbidden},
		{"anonymous PATCH", testClient{}, http.MethodPatch, http.StatusUnauthorized},
		{"non-admin PATCH", bob, http.MethodPatch, http.StatusForbidden},
		{"no CSRF token", testClient{Session: admin.Session}, http.MethodPatch, http.StatusForbidden},
		{"wrong CSRF token", testClient{Session: admin.Session, CSRF: "incorrect"}, http.MethodPatch, http.StatusForbidden},
	} {
		t.Run(check.name, func(t *testing.T) {
			assertError(t, env.request(check.method, configurationEndpoint, check.client, request), check.status, "")
		})
	}

	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPatch, configurationEndpoint, bytes.NewReader(encoded))
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: admin.Session})
	req.Header.Set("Origin", "https://outside.example.test")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", admin.CSRF)
	rec := httptest.NewRecorder()
	env.mux.ServeHTTP(rec, req)
	assertError(t, rec, http.StatusForbidden, "")
	if !bytes.Equal(readConfigurationTestFile(t, path), before) {
		t.Fatal("a rejected request modified sourcelab.toml")
	}
}

func TestPreviewPluginConfigurationIsAdminOnlyAndLive(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	member := env.register("bob", "bob@example.test", "password-bob")
	seen := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	const key = "preview_plugins.raster"
	if off := seen.field(t, key); string(off.Value) != "false" || off.Restart || off.RestartPending {
		t.Fatalf("preview default: %+v", off)
	}
	change := configurationPatch(seen.Revision, map[string]any{key: true})
	before := readConfigurationTestFile(t, path)
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, member, change), http.StatusForbidden, "")
	if !bytes.Equal(before, readConfigurationTestFile(t, path)) {
		t.Fatal("non-admin changed plugin configuration")
	}
	next := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, change))
	if on := next.field(t, key); string(on.Value) != "true" || on.Restart || on.RestartPending {
		t.Fatalf("live plugin on: %+v", on)
	}
	off := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin,
		configurationPatch(next.Revision, map[string]any{key: false})))
	if restored := off.field(t, key); string(restored.Value) != "false" || restored.Restart || restored.RestartPending {
		t.Fatalf("live plugin off: %+v", restored)
	}
}

func TestConfigurationPersistsAndAppliesLivePolicy(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	seen := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	next := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(seen.Revision, map[string]any{
		"instance.name": "Example Forge",
		"authentication.allow_public_registration": false,
		"repositories.default_visibility":          "public",
	})))
	if next.Revision == seen.Revision {
		t.Fatal("configuration edit did not advance the revision")
	}
	if registration := next.field(t, "authentication.allow_public_registration"); string(registration.Value) != "false" || registration.Restart || registration.RestartPending {
		t.Fatalf("registration should be an immediately applied policy: %+v", registration)
	}

	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(seen.Revision, map[string]any{"instance.name": "Stale edit"})), http.StatusConflict, "")
	bad := configurationPatch(next.Revision, map[string]any{"instance.name": "Must not persist", "repositories.default_visibility": "invalid"})
	before := readConfigurationTestFile(t, path)
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, bad), http.StatusUnprocessableEntity, "")
	if !bytes.Equal(readConfigurationTestFile(t, path), before) {
		t.Fatal("validation failure partially persisted a multi-setting edit")
	}
	assertError(t, env.request(http.MethodPost, "/api/v1/auth/register", testClient{}, map[string]string{
		"username": "carol", "email": "carol@example.test", "password": "password-carol",
	}), http.StatusForbidden, "registration is disabled")

	legacy := env.request(http.MethodGet, "/api/v1/admin/settings", admin, nil)
	assertError(t, legacy, http.StatusOK, "")
	if got := decodeJSONBody[settingsResponse](t, legacy); got.InstanceName != "Example Forge" || got.AllowPublicRegistration || got.DefaultRepositoryVisibility != "public" {
		t.Fatalf("legacy endpoint is not reading the same policies: %+v", got)
	}
	assertError(t, env.request(http.MethodPatch, "/api/v1/admin/settings", admin, map[string]any{"instance_name": "Renamed Forge"}), http.StatusOK, "")
	reopened, err := instanceconfig.Open(path, configurationTestOptions(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Value("instance.name"); got != "Renamed Forge" {
		t.Fatalf("legacy write did not persist to TOML: %v", got)
	}
	if got := reopened.Value("authentication.allow_public_registration"); got != false {
		t.Fatalf("registration policy did not survive reopening TOML: %v", got)
	}

	dbPolicy, err := instance.LoadSettingsFromDB(context.Background(), env.db)
	if err != nil {
		t.Fatal(err)
	}
	if dbPolicy != instance.DefaultSettings() {
		t.Fatalf("unexpected change to legacy database copy: %+v", dbPolicy)
	}
}

func TestConfigurationRedactsSecretsAndRejectsEnvironmentOverrides(t *testing.T) {
	const secret = "secret-that-must-not-appear-in-an-admin-response"
	env, path := configurationFixture(t, map[string]string{
		"SOURCELAB_LORE_JWT_SECRET": secret,
		"SOURCELAB_INSTANCE_NAME":   "Deployment managed",
	})
	admin := env.register("alice", "alice@example.test", "password-alice")
	rec := env.request(http.MethodGet, configurationEndpoint, admin, nil)
	if strings.Contains(rec.Body.String(), secret) {
		t.Fatal("configuration response leaked a secret")
	}
	seen := configurationResponse(t, rec)
	name := seen.field(t, "instance.name")
	if name.Source != "environment" || name.Environment != "SOURCELAB_INSTANCE_NAME" || name.Editable || string(name.Value) != `"Deployment managed"` {
		t.Fatalf("environment precedence metadata = %+v", name)
	}
	found := false
	for _, field := range seen.Settings {
		if field.Environment == "SOURCELAB_LORE_JWT_SECRET" {
			found = true
			if !field.Sensitive || field.Editable || len(field.Value) > 0 || len(field.Default) > 0 {
				t.Fatalf("sensitive descriptor incorrectly exposes its value: %s", field.Key)
			}
		}
	}
	if !found {
		t.Fatal("missing redacted JWT secret descriptor")
	}

	before := readConfigurationTestFile(t, path)
	if bytes.Contains(before, []byte(secret)) || bytes.Contains(before, []byte("Deployment managed")) {
		t.Fatal("an environment override was persisted in the TOML file")
	}
	attempt := configurationPatch(seen.Revision, map[string]any{"instance.name": "Won't stick"})
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, attempt), http.StatusUnprocessableEntity, "")
	assertError(t, env.request(http.MethodPatch, "/api/v1/admin/settings", admin, map[string]any{"instance_name": "Won't stick"}), http.StatusUnprocessableEntity, "")
	if !bytes.Equal(readConfigurationTestFile(t, path), before) {
		t.Fatal("rejected environment changes modified sourcelab.toml")
	}
}

func TestPublicInstanceContainsOnlyRuntimeProfile(t *testing.T) {
	const secret = "not-public-in-any-instance-endpoint"
	env, _ := configurationFixture(t, map[string]string{"SOURCELAB_LORE_JWT_SECRET": secret})
	admin := env.register("alice", "alice@example.test", "password-alice")
	seen := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(seen.Revision, map[string]any{
		"instance.name": "Community Forge",
		"authentication.allow_public_registration":    false,
		instanceconfig.AllowInvitationRegistrationKey: true,
		"authentication.require_authentication":       true,
		"repositories.default_visibility":             "public",
		instanceconfig.AllowUserRepositoryCreationKey: false,
		instanceconfig.AllowUserPublicVisibilityKey:   false,
	})))

	rec := env.request(http.MethodGet, "/api/v1/instance", testClient{}, nil)
	assertError(t, rec, http.StatusOK, "")
	for _, sensitive := range []string{secret, "SOURCELAB_", "require_authentication", "database", "revision"} {
		if strings.Contains(rec.Body.String(), sensitive) {
			t.Fatalf("public instance response unexpectedly exposes %q", sensitive)
		}
	}
	public := decodeJSONBody[map[string]any](t, rec)
	if len(public) != 10 || public["landing_mode"] != "sign_in" || public["minimum_password_length"] != float64(12) || public["name"] != "Community Forge" || public["allow_public_registration"] != false || public["default_repository_visibility"] != "public" ||
		public["allow_invitation_registration"] != true || public["allow_user_public_visibility"] != false || public["allow_user_repository_creation"] != false || public["allow_user_team_creation"] != true || public["allow_user_access_group_creation"] != true {
		t.Fatalf("unexpected public instance profile: %+v", public)
	}
}

func TestConfigurationReportsRestartPending(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	initial := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	if bind := initial.field(t, "server.bind_address"); !bind.Restart || bind.RestartPending || !bind.Editable || bind.RunningValue != nil {
		t.Fatalf("initial bind setting state = %+v", bind)
	}

	const bindAddress = "127.0.0.1:9090"
	changes := configurationPatch(initial.Revision, map[string]any{"server.bind_address": bindAddress})
	after := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, changes))
	if bind := after.field(t, "server.bind_address"); !bind.RestartPending || string(bind.Value) != `"127.0.0.1:9090"` || !bytes.Equal(bind.RunningValue, initial.field(t, "server.bind_address").Value) {
		t.Fatalf("restart-bound change was not reported as pending: %+v", bind)
	}

	reopened, err := instanceconfig.Open(path, configurationTestOptions(nil))
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Value("server.bind_address"); got != bindAddress {
		t.Fatalf("reopened config uses bind address %v, want %q", got, bindAddress)
	}
	for _, field := range reopened.Snapshot().Settings {
		if field.Key == "server.bind_address" && (field.RestartPending || field.RunningValue != nil) {
			t.Fatal("bind address should no longer be pending after reopening")
		}
	}
}

func TestRestartSettingCanBeStagedAndRevertedWithoutChangingDeploymentOverrides(t *testing.T) {
	const liveURL = "lore://forge.example.test:41337"
	env, path := configurationFixture(t, map[string]string{"SOURCELAB_LORE_PUBLIC_URL": liveURL})
	admin := env.register("alice", "alice@example.test", "password-alice")
	initial := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	if url := initial.field(t, "lore.public_url"); url.Editable || !url.Restart || url.Source != "environment" {
		t.Fatalf("the overridden public URL should stay locked: %+v", url)
	}
	port := initial.field(t, "lore.port")
	if !port.Editable || !port.Restart || port.RestartPending {
		t.Fatalf("the Lore port should be editable before any change: %+v", port)
	}
	changes := configurationPatch(initial.Revision, map[string]any{"lore.port": 44137})
	staged := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, changes))
	field := staged.field(t, "lore.port")
	if !field.Editable || !field.RestartPending || string(field.Value) != "44137" {
		t.Fatalf("the saved port should be pending and still editable: %+v", field)
	}
	fresh := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	if !fresh.field(t, "lore.port").RestartPending {
		t.Fatal("loading a new panel session lost the pending change")
	}
	revert := configurationPatch(fresh.Revision, map[string]any{"lore.port": port.Value})
	reverted := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, revert))
	if got := reverted.field(t, "lore.port"); got.RestartPending || got.RunningValue != nil {
		t.Fatal("reverting to the running port left a pending restart")
	}
	if bytes.Contains(readConfigurationTestFile(t, path), []byte(liveURL)) {
		t.Fatal("saving another setting persisted the overridden public URL")
	}
}

func TestConfigurationEditsMirrorManifestFromAdminPage(t *testing.T) {
	const key = "mirroring.peer_manifest"
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	member := env.register("bob", "bob@example.test", "password-bob")
	ws := filepath.Join(filepath.Dir(path), "spool")
	catalogues := filepath.Join(filepath.Dir(path), "mirror-manifests")
	for _, dir := range []string{ws, catalogues} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	manifest := fmt.Sprintf(`workspace_root = %q
[[peers]]
id = "git"
label = "Git"
kind = "git"
repository_id = "c0ae38d9-92ac-4fce-98a4-dc106b98f256"
url = "https://git.example.test/repo.git"
allowed_origin = "https://git.example.test"
branch = "main"
`, ws)
	if err := os.WriteFile(filepath.Join(catalogues, "approved.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	initial := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	update := func(client testClient, revision, value string) *httptest.ResponseRecorder {
		return env.request(http.MethodPatch, configurationEndpoint, client, configurationPatch(revision, map[string]any{key: value}))
	}
	assertError(t, update(member, initial.Revision, "approved.toml"), http.StatusForbidden, "")
	assertError(t, update(admin, initial.Revision, path), http.StatusUnprocessableEntity, "enter just the .toml filename")
	assertError(t, update(admin, initial.Revision, "missing.toml"), http.StatusUnprocessableEntity, "file must exist")
	saved := configurationResponse(t, update(admin, initial.Revision, "approved.toml"))
	if got := saved.field(t, key); !got.Editable || got.Restart || got.RestartPending || string(got.Value) != `"approved.toml"` {
		t.Fatalf("unexpected admin field: %+v", got)
	}
	cleared := configurationResponse(t, update(admin, saved.Revision, ""))
	if got := cleared.field(t, key); string(got.Value) != `""` || got.Restart || got.RestartPending {
		t.Fatalf("manifest did not clear live: %+v", got)
	}

	overrideEnv, _ := configurationFixture(t, map[string]string{"SOURCELAB_MIRROR_PEER_MANIFEST": "/config/peers.toml"})
	overrideAdmin := overrideEnv.register("alice", "alice@example.test", "password-alice")
	config := configurationResponse(t, overrideEnv.request(http.MethodGet, configurationEndpoint, overrideAdmin, nil))
	if got := config.field(t, key); got.Editable || got.Source != "environment" {
		t.Fatalf("override exposed an edit: %+v", got)
	}
	assertError(t, overrideEnv.request(http.MethodPatch, configurationEndpoint, overrideAdmin, configurationPatch(config.Revision, map[string]any{key: ""})), http.StatusUnprocessableEntity, "not editable")
}
