package adminapi

import (
	"bytes"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const configurationHistoryEndpoint = configurationEndpoint + "/history"

type testConfigurationHistory struct {
	Entries    []configurationHistoryEntry `json:"entries"`
	NextBefore string                      `json:"next_before"`
}

func TestConfigurationHistoryRecordsChangesThroughBothAPIsWithoutValues(t *testing.T) {
	env, path := configurationFixture(t, map[string]string{"SOURCELAB_DEFAULT_REPOSITORY_VISIBILITY": "private"})
	admin := env.register("alice", "alice@example.test", "password-alice")
	member := env.register("bob", "bob@example.test", "password-bob")
	assertError(t, env.request(http.MethodGet, configurationHistoryEndpoint, testClient{}, nil), http.StatusUnauthorized, "")
	assertError(t, env.request(http.MethodGet, configurationHistoryEndpoint, member, nil), http.StatusForbidden, "")
	assertError(t, env.request(http.MethodGet, configurationHistoryEndpoint+"?before=0", admin, nil), http.StatusBadRequest, "cursor")
	first := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	const name = "configuration-value-not-for-history"
	saved := configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin,
		configurationPatch(first.Revision, map[string]any{"instance.name": name, "authentication.allow_public_registration": false})))
	// A revision conflict, an unknown setting, an environment override and a
	// no-op must not appear as new configuration writes.
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(first.Revision,
		map[string]any{"instance.name": "stale value"})), http.StatusConflict, "")
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(saved.Revision,
		map[string]any{"credential-in-untrusted-key": "untrusted value"})), http.StatusUnprocessableEntity, "")
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(saved.Revision,
		map[string]any{"repositories.default_visibility": "public"})), http.StatusUnprocessableEntity, "")
	configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin,
		configurationPatch(saved.Revision, map[string]any{"instance.name": name})))
	assertError(t, env.request(http.MethodPatch, "/api/v1/admin/settings", admin, map[string]any{"instance_name": "compatibility-value-not-for-history"}), http.StatusOK, "")
	rec := env.request(http.MethodGet, configurationHistoryEndpoint, admin, nil)
	assertError(t, rec, http.StatusOK, "")
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("audit history is cacheable: %v", rec.Header())
	}
	for _, hidden := range []string{name, "compatibility-value-not-for-history", "untrusted", "alice@example.test", path} {
		if strings.Contains(rec.Body.String(), hidden) {
			t.Fatalf("audit response leaked %q", hidden)
		}
	}
	history := decodeJSONBody[testConfigurationHistory](t, rec)
	if len(history.Entries) != 2 || history.NextBefore != "" {
		t.Fatalf("history: %+v", history)
	}
	if latest := history.Entries[0]; latest.ActorID == "" || latest.ActorUsername != "alice" ||
		latest.Source != "compatibility_api" || latest.Outcome != "saved" || latest.OccurredAt == "" ||
		!reflect.DeepEqual(latest.SettingKeys, []string{"instance.name"}) {
		t.Fatalf("latest entry: %+v", latest)
	}
	if first := history.Entries[1]; first.Source != "configuration_api" || first.Outcome != "saved" ||
		!reflect.DeepEqual(first.SettingKeys, []string{"authentication.allow_public_registration", "instance.name"}) {
		t.Fatalf("first entry: %+v", first)
	}
}

func TestConfigurationAuditUnavailablePreventsTheTOMLWrite(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	before := readConfigurationTestFile(t, path)
	current := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	if _, err := env.db.Exec("DROP TABLE admin_configuration_audit"); err != nil {
		t.Fatal(err)
	}
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(current.Revision,
		map[string]any{"instance.name": "Must not persist"})), http.StatusServiceUnavailable, "audit log is unavailable")
	if !bytes.Equal(before, readConfigurationTestFile(t, path)) {
		t.Fatal("configuration changed without an audit intent")
	}
}

func TestConfigurationAuditSeparatesUnconfirmedWritesFromSaves(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	current := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	// Same content and fingerprint, but the TOML writer refuses replacement
	// when the final filesystem path is a symlink.
	destination := filepath.Join(filepath.Dir(path), "original.toml")
	if err := os.Rename(path, destination); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(destination, path); err != nil {
		t.Skipf("platform cannot create a symlink: %v", err)
	}
	assertError(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(current.Revision,
		map[string]any{"instance.name": "Must not replace symlink"})), http.StatusUnprocessableEntity, "")
	rec := env.request(http.MethodGet, configurationHistoryEndpoint, admin, nil)
	assertError(t, rec, http.StatusOK, "")
	history := decodeJSONBody[testConfigurationHistory](t, rec)
	if len(history.Entries) != 1 || history.Entries[0].Outcome != "unconfirmed" {
		t.Fatalf("unconfirmed filesystem write: %+v", history)
	}
}

func TestConfigurationHistoryUsesStablePagination(t *testing.T) {
	env, _ := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	current := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	save := func(name string) {
		current = configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin,
			configurationPatch(current.Revision, map[string]any{"instance.name": name})))
	}
	for i := range configurationHistoryPageSize + 1 {
		save(fmt.Sprintf("Forge %d", i))
	}
	rec := env.request(http.MethodGet, configurationHistoryEndpoint, admin, nil)
	assertError(t, rec, http.StatusOK, "")
	page := decodeJSONBody[testConfigurationHistory](t, rec)
	if len(page.Entries) != configurationHistoryPageSize || page.NextBefore != page.Entries[len(page.Entries)-1].ID {
		t.Fatalf("first page: %+v", page)
	}
	save("New concurrent record")
	rec = env.request(http.MethodGet, configurationHistoryEndpoint+"?before="+page.NextBefore, admin, nil)
	assertError(t, rec, http.StatusOK, "")
	tail := decodeJSONBody[testConfigurationHistory](t, rec)
	if len(tail.Entries) != 1 || tail.Entries[0].ID != "1" || tail.NextBefore != "" {
		t.Fatalf("second page: %+v", tail)
	}
}

func TestConfigurationAuditKeepsPendingIntentWhenOutcomeCannotBeRecorded(t *testing.T) {
	env, path := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	current := configurationResponse(t, env.request(http.MethodGet, configurationEndpoint, admin, nil))
	if _, err := env.db.Exec(`CREATE TRIGGER fail_audit_outcome BEFORE UPDATE ON admin_configuration_audit
		BEGIN SELECT RAISE(FAIL, 'simulated storage outage'); END`); err != nil {
		t.Fatal(err)
	}
	const name = "Write survived audit outcome failure"
	configurationResponse(t, env.request(http.MethodPatch, configurationEndpoint, admin, configurationPatch(current.Revision,
		map[string]any{"instance.name": name})))
	if !bytes.Contains(readConfigurationTestFile(t, path), []byte(name)) {
		t.Fatal("confirmed TOML write did not persist")
	}
	rec := env.request(http.MethodGet, configurationHistoryEndpoint, admin, nil)
	assertError(t, rec, http.StatusOK, "")
	history := decodeJSONBody[testConfigurationHistory](t, rec)
	if len(history.Entries) != 1 || history.Entries[0].Outcome != "pending" {
		t.Fatalf("pending intent: %+v", history)
	}
}

func TestConfigurationHistoryFiltersInclusiveUTCDatesAndOutcome(t *testing.T) {
	env, _ := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	member := env.register("bob", "bob@example.test", "password-bob")
	for _, row := range [][2]string{
		{"saved", "2026-10-01T23:59:59.999999999Z"},
		{"saved", "2026-10-02T00:00:00Z"},
		{"pending", "2026-10-02T00:00:00.01Z"},
		{"saved", "2026-10-02T23:59:59.999999999Z"},
		{"saved", "2026-10-03T00:00:00Z"},
	} {
		_, err := env.db.Exec("INSERT INTO admin_configuration_audit (actor_id, source, outcome, setting_keys, occurred_at) VALUES (?, ?, ?, ?, ?)",
			"deleted-user", "configuration_api", row[0], "instance.name", row[1])
		if err != nil {
			t.Fatal(err)
		}
	}
	url := configurationHistoryEndpoint + "?from=2026-10-02&through=2026-10-02&outcome=saved"
	assertError(t, env.request(http.MethodGet, url, member, nil), http.StatusForbidden, "")
	rec := env.request(http.MethodGet, url, admin, nil)
	assertError(t, rec, http.StatusOK, "")
	history := decodeJSONBody[testConfigurationHistory](t, rec)
	if len(history.Entries) != 2 || history.Entries[0].ID != "4" || history.Entries[1].ID != "2" || history.NextBefore != "" {
		t.Fatalf("unexpected history: %+v", history)
	}
	rec = env.request(http.MethodGet, url+"&before=4", admin, nil)
	assertError(t, rec, http.StatusOK, "")
	history = decodeJSONBody[testConfigurationHistory](t, rec)
	if len(history.Entries) != 1 || history.Entries[0].ID != "2" {
		t.Fatalf("unexpected filtered cursor page: %+v", history)
	}
	for _, invalid := range []string{"from=2026-02-30", "from=2026-10-02&through=2026-10-01", "outcome=failed", "through=26-10-01"} {
		assertError(t, env.request(http.MethodGet, configurationHistoryEndpoint+"?"+invalid, admin, nil), http.StatusBadRequest, "")
	}
}

func TestConfigurationHistoryFiltersExactSettingKey(t *testing.T) {
	env, _ := configurationFixture(t, nil)
	admin := env.register("alice", "alice@example.test", "password-alice")
	member := env.register("bob", "bob@example.test", "password-bob")
	const key = "repositories.default_visibility"
	for _, row := range []struct{ keys, outcome string }{
		{key, "saved"},
		{key + "\ninstance.name", "saved"},
		{"instance.name\n" + key + "\nserver.listen", "saved"},
		{"instance.name\n" + key, "saved"},
		{"repositories.defaultXvisibility", "saved"},
		{"repositories.default_visibility_extra", "saved"},
		{"legacy.repositories.default_visibility", "saved"},
		{key, "pending"},
	} {
		_, err := env.db.Exec("INSERT INTO admin_configuration_audit (actor_id, source, outcome, setting_keys, occurred_at) VALUES (?, ?, ?, ?, ?)",
			"deleted-user", "configuration_api", row.outcome, row.keys, "2026-10-02T00:00:00Z")
		if err != nil {
			t.Fatal(err)
		}
	}
	url := configurationHistoryEndpoint + "?setting_key=" + key + "&outcome=saved"
	assertError(t, env.request(http.MethodGet, url, member, nil), http.StatusForbidden, "")
	for _, tc := range []struct {
		query string
		ids   string
	}{
		{url, "4,3,2,1"},
		{url + "&before=3", "2,1"},
		{configurationHistoryEndpoint + "?setting_key=repositories.retired_setting", ""},
	} {
		rec := env.request(http.MethodGet, tc.query, admin, nil)
		assertError(t, rec, http.StatusOK, "")
		history := decodeJSONBody[testConfigurationHistory](t, rec)
		var ids []string
		for _, item := range history.Entries {
			ids = append(ids, item.ID)
		}
		if got := strings.Join(ids, ","); got != tc.ids {
			t.Fatalf("query %s: got %q, want %q", tc.query, got, tc.ids)
		}
	}
	for _, invalid := range []string{"repositories.%25", "repositories.default%0Avisibility", "repositories", strings.Repeat("a", 129) + ".name"} {
		assertError(t, env.request(http.MethodGet, configurationHistoryEndpoint+"?setting_key="+invalid, admin, nil), http.StatusBadRequest, "")
	}
}
