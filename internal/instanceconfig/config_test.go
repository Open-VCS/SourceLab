package instanceconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func configSchema() []Setting {
	return []Setting{
		{Key: "instance.name", Label: "Name", Description: "Display name.", Default: "SourceLab", Env: []string{"SOURCE_NAME", "OLD_NAME"}, Editable: true},
		{Key: "server.port", Label: "Port", Description: "Listen port.", Constraints: "1–65535", Default: int64(8080), ContainerDefault: int64(9090), Env: []string{"SOURCE_PORT"}, Editable: true, Restart: true, Validate: func(v any) error {
			n := v.(int64)
			if n < 1 || n > 65535 {
				return errors.New("must be between 1 and 65535")
			}
			return nil
		}},
		{Key: "authentication.registration", Label: "Registration", Description: "Allow registration.", Default: true, Env: []string{"SOURCE_REGISTRATION"}, Editable: true},
		{Key: "authentication.audiences", Label: "Audiences", Description: "Lore token audiences.", Default: []string{"lore"}, Env: []string{"SOURCE_AUDIENCES"}, Editable: true, Restart: true},
		{Key: "security.signing_key", Label: "Signing key", Description: "Private key material.", Default: "", Env: []string{"SOURCE_KEY"}, Sensitive: true, Restart: true, SecretFileKey: "security.secret_file"},
		{Key: "security.key_path", Label: "Key path", Description: "Generated key path.", Default: "", Env: []string{"SOURCE_KEY_FILE"}, Sensitive: true, Restart: true},
		{Key: "security.secret_file", Label: "Key file", Description: "Secret mount.", Default: "", Env: []string{"SOURCE_KEY_SECRET_FILE"}, Sensitive: true, Restart: true},
	}
}

func opts(vars map[string]string) Options {
	return Options{Settings: configSchema(), Getenv: func(k string) (string, bool) { v, ok := vars[k]; return v, ok }}
}
func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func open(t *testing.T, path string, o Options) *Manager {
	t.Helper()
	m, err := Open(path, o)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func jsonValue(s string) json.RawMessage { return json.RawMessage(s) }

func TestExampleAndFirstStartCoverTheProductionSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sourcelab.toml")
	for _, container := range []bool{false, true} {
		t.Run(fmt.Sprint(container), func(t *testing.T) {
			path := path + fmt.Sprint(container)
			o := Options{Getenv: func(k string) (string, bool) { return "1", container && k == "SOURCELAB_CONTAINER_DEFAULTS" }}
			m := open(t, path, o)
			data := read(t, path)
			expected, err := exampleWithPath(path, o)
			if err != nil || !bytes.Equal(expected, data) {
				t.Fatalf("generated and sample differ: %v", err)
			}
			snap := m.Snapshot()
			if len(snap.Settings) != len(Schema) {
				t.Fatalf("settings: %d, schema: %d", len(snap.Settings), len(Schema))
			}
			doc, err := parseDocument(data)
			if err != nil {
				t.Fatal(err)
			}
			if len(doc.values) != len(Schema)+1 {
				t.Fatalf("file has %d values, schema has %d", len(doc.values), len(Schema))
			}
			for _, s := range Schema {
				v, ok := doc.values[s.Key]
				if !ok {
					t.Errorf("missing %s", s.Key)
					continue
				}
				want := s.Default
				if container && s.ContainerDefault != nil {
					want = s.ContainerDefault
				}
				if runtime.GOOS == "windows" && s.Key == "backups.storage_root" {
					want = filepath.Join(filepath.Dir(path), "backups")
				}
				got, err := normalize(s, v)
				if err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("generated default %s = %#v, want %#v (%v)", s.Key, got, want, err)
				}
				if !bytes.Contains(data, []byte(strings.Split(s.Description, "\n")[0])) {
					t.Errorf("description missing: %s", s.Key)
				}
				if s.Constraints != "" && !bytes.Contains(data, []byte(s.Constraints)) {
					t.Errorf("constraints missing: %s", s.Key)
				}
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReconcilePreservesFormattingAndInsertsInSections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	original := "# operator header\r\nconfig_version=1 # version comment\r\n\r\n[instance] # instance table\r\nname   =   'My # Forge' # important\r\n\r\n# dedicated server notes\r\n[server]\r\nport=8181 # do not overwrite\r\n# keep this footer\r\n"
	write(t, path, original)
	o := opts(nil)
	o.Settings = append(o.Settings, Setting{Key: "instance.slogan", Label: "Slogan", Description: "A slogan.", Default: "Native repositories", Editable: true})
	o.Seed = map[string]any{"instance.name": "DATABASE-NAME", "authentication.registration": false}
	m := open(t, path, o)
	data := string(read(t, path))
	if m.Value("instance.name") != "My # Forge" || m.Value("server.port") != int64(8181) || m.Value("authentication.registration") != false {
		t.Fatal("explicit TOML or legacy seed lost")
	}
	if !strings.Contains(data, "name   =   'My # Forge' # important\r\n") || !strings.Contains(data, "port=8181 # do not overwrite\r\n# keep this footer\r\n") {
		t.Fatalf("operator formatting lost: %s", data)
	}
	slogan := strings.Index(data, "slogan =")
	if slogan < strings.Index(data, "[instance]") || slogan > strings.Index(data, "[server]") {
		t.Fatalf("key not inserted in existing section: %s", data)
	}
	if strings.Contains(strings.ReplaceAll(data, "\r\n", ""), "\n") {
		t.Fatal("mixed line endings")
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = open(t, path, o)
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || after.ModTime() != before.ModTime() {
		t.Fatal("no-op startup rewrote configuration")
	}
}

func TestInlineAndDottedTOMLKeepExistingStyle(t *testing.T) {
	for _, data := range []string{
		"instance = { name='Inline # name' } # notes\n\n[server]\nport=9000\n",
		"instance.name = 'Inline # name' # notes\n\n[server]\nport=9000\n",
	} {
		path := filepath.Join(t.TempDir(), "config.toml")
		write(t, path, data)
		o := opts(nil)
		o.Settings = append(o.Settings, Setting{Key: "instance.slogan", Label: "Slogan", Description: "A slogan.", Default: "Repositories", Editable: true})
		m := open(t, path, o)
		if m.Value("instance.name") != "Inline # name" || m.Value("instance.slogan") != "Repositories" {
			t.Fatalf("incorrect values: %#v", m.Values())
		}
		before := string(read(t, path))
		if !strings.Contains(before, "# notes") || strings.Contains(before, "[instance]") {
			t.Fatalf("failed to preserve operator style: %s", before)
		}
		_, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"New owner"`)})
		if err != nil {
			t.Fatal(err)
		}
		after := string(read(t, path))
		if !strings.Contains(after, "# notes") || m.Value("instance.name") != "New owner" {
			t.Fatalf("edit lost values: %s", after)
		}
	}
}

func TestEnvironmentPrecedenceAndSecretRedaction(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	secretPath := filepath.Join(dir, "secret")
	write(t, secretPath, "very-secret\n")
	vars := map[string]string{"SOURCE_NAME": "Environment", "OLD_NAME": "Legacy", "SOURCE_PORT": "9321", "SOURCE_REGISTRATION": "false", "SOURCE_AUDIENCES": "lore, native", "SOURCE_KEY_FILE": filepath.Join(dir, "not-generated-yet"), "SOURCE_KEY_SECRET_FILE": secretPath}
	o := opts(vars)
	o.Seed = map[string]any{"instance.name": "Database"}
	m := open(t, path, o)
	if m.Value("instance.name") != "Environment" || m.Configured("instance.name") != "Database" || m.Value("server.port") != int64(9321) || m.Value("authentication.registration") != false || m.Value("security.signing_key") != "very-secret" {
		t.Fatalf("precedence or secret mount failed")
	}
	if got := m.Value("authentication.audiences"); !reflect.DeepEqual(got, []string{"lore", "native"}) {
		t.Fatalf("audiences: %#v", got)
	}
	if got := m.Value("security.key_path"); got != vars["SOURCE_KEY_FILE"] {
		t.Fatal("legacy generated-key override unexpectedly changed")
	}
	snap := m.Snapshot()
	for _, f := range snap.Settings {
		if f.Key == "instance.name" && (f.Source != "environment" || f.Environment != "SOURCE_NAME" || f.Editable) {
			t.Fatalf("incorrect override metadata: %+v", f)
		}
		if f.Sensitive && (f.Value != nil || f.Default != nil || f.Editable) {
			t.Fatalf("sensitive field metadata exposed data")
		}
	}
	fieldJSON, _ := json.Marshal(snap)
	if bytes.Contains(fieldJSON, []byte("very-secret")) || bytes.Contains(fieldJSON, []byte(dir)) {
		t.Fatal("secret or secret path exposed in snapshot")
	}
	if _, err := m.Update(snap.Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"Do not persist"`)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overridden edit: %v", err)
	}
	disk := read(t, path)
	if bytes.Contains(disk, []byte("very-secret")) || bytes.Contains(disk, []byte("name = 'Environment'")) || bytes.Contains(disk, []byte("9321")) {
		t.Fatal("environment values persisted to TOML")
	}
	vars["SOURCE_KEY"] = "higher"
	_ = open(t, path, o)
	if got := open(t, path, o).Value("security.signing_key"); got != "higher" {
		t.Fatal("inline environment secret did not override mounted secret")
	}
}

func TestGenericMountedSecretAliasAndInvalidErrorsAreSanitized(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	secretPath := filepath.Join(dir, "secret")
	write(t, secretPath, "mounted\n")
	o := opts(map[string]string{"SOURCE_KEY_FILE": secretPath})
	for i := range o.Settings {
		if o.Settings[i].Key == "security.key_path" {
			o.Settings[i].Env = nil
		}
	}
	if got := open(t, path, o).Value("security.signing_key"); got != "mounted" {
		t.Fatalf("generic _FILE: %#v", got)
	}
	original := "config_version = 1\n[server]\nport = 'LEAK-MARKER'\n"
	write(t, path, original)
	o = opts(map[string]string{"SOURCE_PORT": "8976"})
	if _, err := Open(path, o); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "LEAK-MARKER") {
		t.Fatalf("invalid TOML masked or leaked: %v", err)
	}
	if string(read(t, path)) != original {
		t.Fatal("invalid file rewritten")
	}
	o = opts(nil)
	bad := []string{"[security]\nsigning_key = \"LEAK-MARKER\n", "config_version=999\n", "config_version='LEAK-MARKER'\n", "[server]\nport=-1\n"}
	for _, contents := range bad {
		write(t, path, contents)
		if _, err := Open(path, o); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "LEAK-MARKER") {
			t.Fatalf("invalid file: %v", err)
		}
		if string(read(t, path)) != contents {
			t.Fatal("invalid file rewritten")
		}
	}
	missing := filepath.Join(dir, "missing.toml")
	o = opts(map[string]string{"SOURCE_KEY_SECRET_FILE": "/secret/private-MARKER"})
	if _, err := Open(missing, o); !errors.Is(err, ErrInvalid) || strings.Contains(err.Error(), "MARKER") {
		t.Fatalf("invalid secret disclosed: %v", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("created configuration after invalid effective value")
	}
}

func TestMigrationRenamesWithBackupAndDeprecates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	data := "config_version = 1 # keep this\nlegacy = { another = 1, old_port = 9180, deprecated = true } # retain\n\n[server]\n# server options\n"
	write(t, path, data)
	o := opts(nil)
	o.Migrations = []Migration{{Version: 2, Renames: map[string]string{"legacy.old_port": "server.port"}, Removed: []string{"legacy.deprecated"}}}
	m := open(t, path, o)
	if got := m.Value("server.port"); got != int64(9180) {
		t.Fatalf("renamed value: %#v", got)
	}
	updated := string(read(t, path))
	for _, s := range []string{"config_version = 2 # keep this", "legacy = { another = 1 } # retain", "# server options", "port = 9180"} {
		if !strings.Contains(updated, s) {
			t.Fatalf("missing %q after migration: %s", s, updated)
		}
	}
	if strings.Contains(updated, "old_port =") || strings.Contains(updated, "deprecated =") {
		t.Fatal("obsolete setting persisted")
	}
	names, err := filepath.Glob(path + ".bak-*")
	if err != nil || len(names) != 1 {
		t.Fatalf("migration backup: %v, %v", names, err)
	}
	if string(read(t, names[0])) != data {
		t.Fatal("migration backup does not match original")
	}
	warnings := strings.Join(m.Snapshot().Warnings, ";")
	for _, s := range []string{"deprecated setting legacy.old_port migrated to server.port", "deprecated setting legacy.deprecated removed", "unknown setting \"legacy.another\""} {
		if !strings.Contains(warnings, s) {
			t.Fatalf("missing warning %q: %s", s, warnings)
		}
	}
	m = open(t, path, o)
	if got := m.Value("server.port"); got != int64(9180) {
		t.Fatal("migration did not survive restart")
	}
	names, _ = filepath.Glob(path + ".bak-*")
	if len(names) != 1 {
		t.Fatal("no-op startup created another backup")
	}
}

func TestPatchAtomicReloadAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instance.toml")
	o := opts(nil)
	data := "config_version=1\n[instance]\nname  =  \"before\" # keep inline\n[authentication]\naudiences = [\n 'test # not a comment', # multiline array\n]\n[server]\nport=8080\n"
	write(t, path, data)
	m := open(t, path, o)
	start := m.Snapshot()
	updated, err := m.Update(start.Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"now"`), "server.port": jsonValue(`9999`), "authentication.audiences": jsonValue(`["one","two"]`)})
	if err != nil {
		t.Fatal(err)
	}
	if m.Value("instance.name") != "now" || m.Value("server.port") != int64(8080) || m.Configured("server.port") != int64(9999) {
		t.Fatal("live vs restart settings wrong")
	}
	if updated.Revision == start.Revision {
		t.Fatal("revision did not change")
	}
	for _, view := range updated.Settings {
		if view.Key == "server.port" && (!view.RestartPending || view.Value != int64(9999)) {
			t.Fatalf("restart metadata %+v", view)
		}
	}
	if data := read(t, path); !bytes.Contains(data, []byte("# keep inline")) || !bytes.Contains(data, []byte("# multiline array")) {
		t.Fatal("patch replaced administrator comments")
	}
	if _, err := m.Update(start.Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"old"`)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale revision: %v", err)
	}
	bytesBefore := read(t, path)
	if _, err := m.Update(updated.Revision, map[string]json.RawMessage{"server.port": jsonValue(`-1`), "instance.name": jsonValue(`"don't persist"`)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid edit: %v", err)
	}
	if !bytes.Equal(bytesBefore, read(t, path)) || m.Value("instance.name") != "now" {
		t.Fatal("partial invalid patch applied")
	}
	if _, err := m.Update(updated.Revision, map[string]json.RawMessage{"instance.name": jsonValue(`null`)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("null edit: %v", err)
	}
	external := strings.ReplaceAll(string(bytesBefore), `'now'`, `'external'`)
	if external == string(bytesBefore) {
		external = strings.ReplaceAll(string(bytesBefore), `"now"`, `"external"`)
	}
	write(t, path, external)
	if _, err := m.Update(updated.Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"stale"`)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("external edit not detected: %v", err)
	}
	if _, err := m.Reload(); err != nil {
		t.Fatal(err)
	}
	if m.Value("instance.name") != "external" || m.Value("server.port") != int64(8080) {
		t.Fatalf("reload mixed settings: %v", m.Values())
	}
	invalidDoc := strings.ReplaceAll(external, "port=9999", "port=-1")
	if invalidDoc == external {
		t.Fatalf("test fixture invalid: %s", external)
	}
	write(t, path, invalidDoc)
	if _, err := m.Reload(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid reload: %v", err)
	}
	if m.Value("instance.name") != "external" || m.Configured("server.port") != int64(9999) {
		t.Fatal("bad reload replaced last good values")
	}
	write(t, path, external)
	m = open(t, path, o)
	if m.Value("server.port") != int64(9999) || m.Value("instance.name") != "external" || !reflect.DeepEqual(m.Value("authentication.audiences"), []string{"one", "two"}) {
		t.Fatal("updates did not survive restart")
	}
}

func TestConcurrentManagersRejectStaleDiskAndLeaveNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	o := opts(nil)
	first := open(t, path, o)
	second := open(t, path, o)
	if _, err := first.Update(first.Snapshot().Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"first"`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Update(second.Snapshot().Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"second"`)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("manager lost concurrent edit: %v", err)
	}
	workerA := open(t, path, o)
	workerB := open(t, path, o)
	var wg sync.WaitGroup
	outcomes := make(chan error, 2)
	for manager, literal := range map[*Manager]string{workerA: `"new A"`, workerB: `"new B"`} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{"instance.name": jsonValue(literal)})
			outcomes <- err
		}()
	}
	wg.Wait()
	close(outcomes)
	ok, conflicts := 0, 0
	for err := range outcomes {
		if err == nil {
			ok++
		} else if errors.Is(err, ErrConflict) {
			conflicts++
		} else {
			t.Fatal(err)
		}
	}
	if ok != 1 || conflicts != 1 {
		t.Fatalf("successes %d and conflicts %d", ok, conflicts)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("orphaned temporary file: %v, %v", entries, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %v", info.Mode().Perm())
	}
}

func TestReadOnlyOpenAndConfigPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.toml")
	o := opts(nil)
	o.ReadOnly = true
	m := open(t, path, o)
	if m.Value("server.port") != int64(8080) {
		t.Fatal("read-only defaults not available")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only open created file: %v", err)
	}
	if _, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{"instance.name": jsonValue(`"blocked"`)}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("read-only edit: %v", err)
	}
	t.Setenv("SOURCELAB_CONFIG_FILE", "")
	t.Setenv("SOURCELAB_CONFIG", "")
	if PathFromEnv() != DefaultConfigPath {
		t.Fatal("unexpected default path")
	}
	t.Setenv("SOURCELAB_CONFIG", "legacy")
	if PathFromEnv() != "legacy" {
		t.Fatal("alias not supported")
	}
	t.Setenv("SOURCELAB_CONFIG_FILE", path)
	if PathFromEnv() != path {
		t.Fatal("canonical path does not win")
	}
}

func TestRemovedLiveKeyUsesDefaultNotLegacySeed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instance.toml")
	o := opts(nil)
	o.Seed = map[string]any{"authentication.registration": false}
	m := open(t, path, o)
	if m.Value("authentication.registration") != false {
		t.Fatal("legacy seed missing")
	}
	data := strings.ReplaceAll(string(read(t, path)), "registration = false\n", "")
	write(t, path, data)
	updated, err := m.Reload()
	if err != nil || m.Value("authentication.registration") != true {
		t.Fatalf("fallback default not visible: %v", err)
	}
	for _, field := range updated.Settings {
		if field.Key == "authentication.registration" && field.Source != "default" {
			t.Fatalf("reported wrong source: %+v", field)
		}
	}
	if string(read(t, path)) != data {
		t.Fatal("reload unexpectedly wrote file")
	}
}

func TestBadMigrationDoesNotCreateBackupOrReplaceFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	original := "config_version = 1\n[server]\nold_port = -10\n"
	write(t, path, original)
	o := opts(nil)
	o.Migrations = []Migration{{Version: 2, Renames: map[string]string{"server.old_port": "server.port"}}}
	if _, err := Open(path, o); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid migrated values: %v", err)
	}
	if string(read(t, path)) != original {
		t.Fatal("failed migration modified original")
	}
	backups, err := filepath.Glob(path + ".bak-*")
	if err != nil || len(backups) != 0 {
		t.Fatalf("failed pre-validation must not create backups: %v, %v", backups, err)
	}
}

func TestVersionedRenameDoesNotOverrideExplicitReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	original := "config_version = 1\n[server]\nold_port = 8111 # operator history\nport = 8222\n"
	write(t, path, original)
	o := opts(nil)
	o.Migrations = []Migration{{Version: 2, Renames: map[string]string{"server.old_port": "server.port"}}}
	m := open(t, path, o)
	if m.Value("server.port") != int64(8222) {
		t.Fatalf("explicit destination lost: %v", m.Value("server.port"))
	}
	if !bytes.Contains(read(t, path), []byte("# operator history")) {
		t.Fatal("inline comment was removed")
	}
}

func TestRestartComparisonIncludesFalsyValuesButNeverSecrets(t *testing.T) {
	vars := map[string]string{"SOURCE_KEY": "synthetic-old", "SOURCE_TEST_ZERO": "0"}
	o := opts(vars)
	o.Settings = append(o.Settings,
		Setting{Key: "test.enabled", Label: "Enabled", Description: "Enabled after restart.", Default: false, Editable: true, Restart: true},
		Setting{Key: "test.count", Label: "Count", Description: "Count after restart.", Default: int64(0), Env: []string{"SOURCE_TEST_ZERO"}, Restart: true})
	path := filepath.Join(t.TempDir(), "test.toml")
	m := open(t, path, o)
	vars["SOURCE_KEY"], vars["SOURCE_TEST_ZERO"] = "synthetic-new", "7"
	updated, err := m.Update(m.Snapshot().Revision, map[string]json.RawMessage{"test.enabled": jsonValue("true")})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range updated.Settings {
		switch field.Key {
		case "test.enabled":
			if !field.RestartPending || field.RunningValue != false || field.Value != true {
				t.Fatalf("missing false running value: %+v", field)
			}
		case "test.count":
			if !field.RestartPending || field.RunningValue != int64(0) || field.Value != int64(7) || field.Source != "environment" || field.Editable {
				t.Fatalf("incorrect environment-overridden pending comparison: %+v", field)
			}
		case "security.signing_key":
			if !field.RestartPending || field.Value != nil || field.RunningValue != nil {
				t.Fatal("pending secret must be redacted")
			}
		default:
			if field.RunningValue != nil {
				t.Fatalf("unnecessary comparison for %s", field.Key)
			}
		}
	}
	data, err := json.Marshal(updated)
	if err != nil || bytes.Contains(data, []byte("synthetic-")) {
		t.Fatal("pending snapshot could not be safely serialized")
	}
	for _, field := range open(t, path, o).Snapshot().Settings {
		if field.RestartPending || field.RunningValue != nil {
			t.Fatalf("stale comparison for %s after restart", field.Key)
		}
		if field.Key == "test.count" && (field.Source != "environment" || field.Editable || field.Value != int64(7)) {
			t.Fatal("restart lost the active environment override")
		}
	}
}
