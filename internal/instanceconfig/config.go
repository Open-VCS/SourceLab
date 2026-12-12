// Package instanceconfig manages VersionLab's durable, schema-defined instance
// configuration. It keeps persisted intent separate from the running process.
package instanceconfig

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Open-VCS/VersionLab/internal/brandmigration"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	DefaultConfigPath       = "/data/versionlab.toml"
	CurrentVersion    int64 = 2
	maxFileBytes            = 2 << 20
	maxSecretBytes          = 1 << 20
)

var (
	ErrInvalid  = errors.New("invalid instance configuration")
	ErrConflict = errors.New("instance configuration changed; reload before saving")
)

// Setting supplies the type, defaults, operator documentation, compatibility
// aliases and validation for a single TOML key. Default fixes the value's type.
type Setting struct {
	Key, Label, Description, Constraints string
	Default                              any
	Choices                              []string
	ContainerDefault                     any
	Env                                  []string
	NativeEnv                            []string
	Restart, Editable, Sensitive         bool
	// DeploymentReason describes why a non-secret, file-only setting is not editable in the web UI.
	DeploymentReason string
	// SecretFileKey names another schema setting whose value may specify a
	// mounted secret file. Sensitive env aliases also support the _FILE suffix.
	SecretFileKey string
	// ParseEnv handles unusual legacy environment formats. It does not affect TOML.
	ParseEnv func(string) (any, error)
	Validate func(any) error
	// ValidateEdit checks additional web-write constraints for a changed value.
	// It must not return sensitive data or filesystem paths.
	ValidateEdit func(configPath string, value any) error
}

// Migration moves a prior document to Version. Destination values win if both
// an old key and its replacement exist. Old keys are removed only after backup.
type Migration struct {
	Version int64
	Renames map[string]string
	Removed []string
	// RetiredSections removes obsolete top-level table declarations after a
	// migration only if no settings or child tables remain in them.
	RetiredSections []string
}

type Options struct {
	Getenv func(string) (string, bool)
	Warn   func(string)
	// Seed is used only for missing TOML keys. Existing values always win.
	Seed       map[string]any
	ReadOnly   bool
	Migrations []Migration
	// Settings overrides the production schema, primarily for schema evolution tests.
	Settings []Setting
	// Validate checks constraints that span settings. Errors must not contain values.
	Validate func(map[string]any) error
}

type State struct {
	Key             string   `json:"key"`
	Section         string   `json:"section"`
	Label           string   `json:"label"`
	Description     string   `json:"description"`
	Type            string   `json:"type"`
	Value           any      `json:"value,omitempty"`
	Default         any      `json:"default,omitempty"`
	Constraints     string   `json:"constraints,omitempty"`
	Choices         []string `json:"choices,omitempty"`
	Source          string   `json:"source"`
	Environment     string   `json:"environment,omitempty"`
	Editable        bool     `json:"editable"`
	ReadOnlyReason  string   `json:"read_only_reason,omitempty"`
	Sensitive       bool     `json:"sensitive"`
	RestartRequired bool     `json:"restart_required"`
	RestartPending  bool     `json:"restart_pending"`
}

type Snapshot struct {
	Revision string   `json:"revision"`
	Settings []State  `json:"settings"`
	Warnings []string `json:"warnings,omitempty"`
}

type values struct {
	configured, effective map[string]any
	sources, environment  map[string]string
}

type Manager struct {
	mu                       sync.RWMutex
	path                     string
	opts                     Options
	schema                   []Setting
	byKey                    map[string]Setting
	explicitEnv              map[string]bool
	legacyEnvironmentAliases bool
	revision                 string
	doc                      []byte
	present                  bool
	vals                     values
	running                  map[string]any
	live                     atomic.Pointer[map[string]any]
	warnings                 []string
}

// PathFromEnv resolves the bootstrap file location without reading the file.
// An empty override is treated as unset.
func PathFromEnv() string {
	for _, name := range appendLegacyEnv([]string{"VERSIONLAB_CONFIG_FILE", "VERSIONLAB_CONFIG"}) {
		if value := os.Getenv(name); value != "" {
			return value
		}
	}
	return brandmigration.PreferExistingLegacyPath(DefaultConfigPath, brandmigration.ConfigPath)
}

func newManager(path string, opts Options) (*Manager, error) {
	if path == "" {
		path = DefaultConfigPath
	}
	if opts.Getenv == nil {
		opts.Getenv = os.LookupEnv
	}
	schema := opts.Settings
	usingBuiltinSchema := schema == nil
	if schema == nil {
		schema = Schema
		if opts.Migrations == nil {
			opts.Migrations = schemaMigrations
		}
		if opts.Validate == nil {
			opts.Validate = ValidateRuntime
		}
	}
	container, set := opts.Getenv("VERSIONLAB_CONTAINER_DEFAULTS")
	if !set || container == "" {
		container, set = opts.Getenv(brandmigration.EnvPrefix + "CONTAINER_DEFAULTS")
	}
	isContainer := set && (container == "1" || strings.EqualFold(container, "true"))
	byKey := make(map[string]Setting, len(schema))
	settings := make([]Setting, 0, len(schema))
	explicitEnv := map[string]bool{}
	for _, s := range schema {
		if !isSettingKey(s.Key) || s.Label == "" || s.Description == "" {
			return nil, invalid("invalid schema descriptor for %q", s.Key)
		}
		if _, exists := byKey[s.Key]; exists {
			return nil, invalid("duplicate schema descriptor for %s", s.Key)
		}
		if isContainer && s.ContainerDefault != nil {
			s.Default = s.ContainerDefault
		}
		if !isContainer {
			s.Env = append(append([]string(nil), s.Env...), s.NativeEnv...)
		}
		if _, err := normalize(s, s.Default); err != nil {
			return nil, err
		}
		if s.Sensitive && s.Editable {
			return nil, invalid("sensitive setting %s cannot be editable through the API", s.Key)
		}
		names := s.Env
		if usingBuiltinSchema {
			names = appendLegacyEnv(names)
		}
		for _, name := range names {
			explicitEnv[name] = true
		}
		byKey[s.Key] = s
		settings = append(settings, s)
	}
	for _, s := range settings {
		if s.SecretFileKey != "" {
			source, ok := byKey[s.SecretFileKey]
			if _, isString := source.Default.(string); !ok || !isString || !s.Sensitive || settingType(s) != "string" || s.SecretFileKey == s.Key {
				return nil, invalid("invalid secret-file schema for %s", s.Key)
			}
		}
	}
	return &Manager{path: path, opts: opts, schema: settings, byKey: byKey, explicitEnv: explicitEnv, legacyEnvironmentAliases: usingBuiltinSchema, revision: newRevision()}, nil
}

// Open validates then reconciles the file. Read-only operators use the same
// precedence but do not create, migrate or rewrite files.
func Open(path string, opts Options) (*Manager, error) {
	m, err := newManager(path, opts)
	if err != nil {
		return nil, err
	}
	if opts.Settings == nil {
		m.useLegacyDatabaseDefault()
	}
	old, exists, err := readConfig(m.path)
	if err != nil {
		return nil, err
	}
	data, doc, notes, destructive, err := m.prepare(old)
	if err != nil {
		return nil, err
	}
	vals, err := m.resolve(doc)
	if err != nil {
		return nil, err
	}
	if !m.opts.ReadOnly && (!exists || !bytes.Equal(old, data)) {
		if err := atomicWrite(m.path, data, old, exists, destructive); err != nil {
			return nil, err
		}
		old, exists = data, true
	}
	m.doc, m.present, m.vals, m.running, m.warnings = old, exists, vals, cloneValues(vals.effective), append(notes, m.unknown(doc)...)
	m.opts.Seed = nil
	running := m.running
	m.live.Store(&running)
	m.warn(m.warnings)
	return m, nil
}

// Example returns a fully documented, native-default configuration. It never
// incorporates values from the process environment or reads mounted secrets.
func Example() ([]byte, error) {
	return ExampleWithOptions(Options{Getenv: func(string) (string, bool) { return "", false }})
}

// ContainerExample documents the defaults in the official container.
func ContainerExample() ([]byte, error) {
	return ExampleWithOptions(Options{Getenv: func(name string) (string, bool) { return "1", name == "VERSIONLAB_CONTAINER_DEFAULTS" }})
}

// ExampleWithOptions accepts the container-default profile and optional test
// schema. Environment values never appear in the output.
func ExampleWithOptions(opts Options) ([]byte, error) {
	m, err := newManager(DefaultConfigPath, opts)
	if err != nil {
		return nil, err
	}
	return m.fullDocument(nil, m.targetVersion())
}

// Path returns the canonical configuration path for adjacent persistent state.
func (m *Manager) Path() string { return m.path }

func (m *Manager) Values() map[string]any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneValues(m.running)
}

// Value reads the latest complete live snapshot without taking the config
// writer lock. Policy checks can use it while holding a database transaction.
func (m *Manager) Value(key string) any {
	if snapshot := m.live.Load(); snapshot != nil {
		return cloneValue((*snapshot)[key])
	}
	return nil
}

func (m *Manager) Configured(key string) any {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneValue(m.vals.configured[key])
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snapshotLocked()
}

// settingReadOnlyReason is operator guidance, never a configuration value.
func settingReadOnlyReason(setting Setting, environment, source string, readOnly bool) string {
	if setting.Sensitive {
		reason := "This is a credential or secret-file setting. VersionLab keeps its value out of the browser; manage it on the server."
		if source == "environment" && environment != "" {
			reason += " The deployment supplies it through " + environment + "."
		}
		return reason
	}
	if source == "environment" {
		if environment == "" {
			environment = "the deployment environment"
		}
		reason := environment + " overrides the TOML value."
		if setting.Editable && !readOnly {
			return reason + " Remove the override and recreate the container or restart the service to edit it here."
		}
		if setting.DeploymentReason != "" {
			return reason + " " + setting.DeploymentReason + " Manage it in the deployment rather than in the web UI."
		}
		return reason + " Manage it in the deployment rather than in the web UI."
	}
	if !setting.Editable {
		if setting.DeploymentReason != "" {
			return setting.DeploymentReason + " Edit it in the server's TOML file."
		}
		return "This value is controlled by the deployment. Edit it in the server's TOML file."
	}
	if readOnly {
		return "VersionLab opened the instance configuration in read-only mode. It cannot save changes from this process."
	}
	return ""
}

func (m *Manager) snapshotLocked() Snapshot {
	out := Snapshot{Revision: m.revision, Settings: make([]State, 0, len(m.schema)), Warnings: append([]string(nil), m.warnings...)}
	for _, s := range m.schema {
		value, defaultValue := cloneValue(m.vals.effective[s.Key]), cloneValue(s.Default)
		if s.Sensitive {
			value, defaultValue = nil, nil
		}
		source := m.vals.sources[s.Key]
		section, _, _ := strings.Cut(s.Key, ".")
		out.Settings = append(out.Settings, State{
			Key: s.Key, Section: section, Label: s.Label, Description: s.Description, Type: settingType(s), Value: value, Default: defaultValue,
			Constraints: s.Constraints, Choices: append([]string(nil), s.Choices...), Source: source, Environment: m.vals.environment[s.Key],
			Editable: s.Editable && !m.opts.ReadOnly && source != "environment", Sensitive: s.Sensitive,
			ReadOnlyReason:  settingReadOnlyReason(s, m.vals.environment[s.Key], source, m.opts.ReadOnly),
			RestartRequired: s.Restart, RestartPending: s.Restart && !reflect.DeepEqual(m.running[s.Key], m.vals.effective[s.Key]),
		})
	}
	return out
}

// Update validates all changes before replacing the file. The revision and
// disk fingerprint ensure edits from an out-of-date panel cannot overwrite
// either a concurrent request or an operator's direct file edits.
func (m *Manager) Update(revision string, changes map[string]json.RawMessage) (Snapshot, error) {
	return m.UpdateWithJournal(revision, changes, nil)
}

// UpdateWithJournal prepares an audit entry after validation but before writing TOML.
// The callback receives only schema-validated names of settings actually being
// changed. An error preparing the journal prevents a configuration write. If the
// process is interrupted during the write, the pre-existing entry records intent.
func (m *Manager) UpdateWithJournal(revision string, changes map[string]json.RawMessage, begin func([]string) (func(error), error)) (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.opts.ReadOnly {
		return Snapshot{}, invalid("configuration is read-only")
	}
	prev := m.snapshotLocked()
	if revision == "" || revision != prev.Revision {
		return Snapshot{}, ErrConflict
	}
	current, present, err := readConfig(m.path)
	if err != nil {
		return Snapshot{}, err
	}
	if present != m.present || !bytes.Equal(current, m.doc) {
		return Snapshot{}, ErrConflict
	}
	if len(changes) == 0 {
		return prev, nil
	}
	data, doc, notes, destructive, err := m.prepare(current)
	if err != nil {
		return Snapshot{}, err
	}
	if destructive {
		return Snapshot{}, ErrConflict
	}
	replacements := make(map[string]any, len(changes))
	for _, key := range sortedKeys(changes) {
		raw := changes[key]
		s, ok := m.byKey[key]
		if !ok {
			return Snapshot{}, invalid("unknown setting %q", key)
		}
		if !s.Editable || s.Sensitive || m.vals.sources[key] == "environment" {
			return Snapshot{}, invalid("setting %s is not editable", key)
		}
		if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return Snapshot{}, invalid("setting %s must be %s", key, settingType(s))
		}
		var v any
		switch settingType(s) {
		case "boolean":
			v = new(bool)
		case "integer":
			v = new(int64)
		case "list":
			v = new([]string)
		default:
			v = new(string)
		}
		if err := json.Unmarshal(raw, v); err != nil {
			return Snapshot{}, invalid("setting %s must be %s", key, settingType(s))
		}
		value, err := normalize(s, reflect.ValueOf(v).Elem().Interface())
		if err != nil {
			return Snapshot{}, err
		}
		if old, ok := doc.values[key]; ok && equalValue(s, value, old) {
			continue
		}
		if s.ValidateEdit != nil {
			if err := s.ValidateEdit(m.path, value); err != nil {
				return Snapshot{}, invalid("setting %s: %v", key, err)
			}
		}
		replacements[key] = value
	}
	if len(replacements) != 0 {
		data, err = updateDocument(data, doc, replacements)
		if err != nil {
			return Snapshot{}, err
		}
		doc, err = parseDocument(data)
		if err != nil {
			return Snapshot{}, err
		}
	}
	vals, err := m.resolve(doc)
	if err != nil {
		return Snapshot{}, err
	}
	// Environment might be mutable in tests or embedding apps; repeat guard on
	// freshly resolved overrides instead of persisting a hidden edit.
	for k := range changes {
		if vals.sources[k] == "environment" {
			return Snapshot{}, invalid("setting %s is overridden by the environment", k)
		}
	}
	if !bytes.Equal(current, data) || !present {
		var finish func(error)
		if len(replacements) != 0 && begin != nil {
			finish, err = begin(sortedKeys(replacements))
			if err != nil {
				return Snapshot{}, err
			}
		}
		err = atomicWrite(m.path, data, current, present, false)
		if finish != nil {
			finish(err)
		}
		if err != nil {
			return Snapshot{}, err
		}
	}
	m.apply(data, true, vals, append(notes, m.unknown(doc)...))
	return m.snapshotLocked(), nil
}

// Reload applies live settings from a valid externally edited TOML file. It
// does not rewrite it. Restart-only settings remain running at boot values.
func (m *Manager) Reload() (Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	data, exists, err := readConfig(m.path)
	if err != nil {
		return Snapshot{}, err
	}
	if !exists {
		return Snapshot{}, invalid("configuration file does not exist")
	}
	_, _, notes, destructive, err := m.prepare(data)
	if err != nil {
		return Snapshot{}, err
	}
	if destructive {
		return Snapshot{}, invalid("configuration migration requires a restart")
	}
	// Validate preparation above, but use the actual on-disk document so a
	// deleted key is shown as a default until startup or a save inserts it.
	doc, err := parseDocument(data)
	if err != nil {
		return Snapshot{}, err
	}
	vals, err := m.resolve(doc)
	if err != nil {
		return Snapshot{}, err
	}
	m.apply(data, exists, vals, append(notes, m.unknown(doc)...))
	return m.snapshotLocked(), nil
}

func newRevision() string {
	var b [32]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (m *Manager) apply(data []byte, present bool, vals values, notes []string) {
	if !bytes.Equal(m.doc, data) || m.present != present || !reflect.DeepEqual(m.vals, vals) {
		m.revision = newRevision()
	}
	running := cloneValues(m.running)
	for _, s := range m.schema {
		if !s.Restart {
			running[s.Key] = cloneValue(vals.effective[s.Key])
		}
	}
	m.doc, m.present, m.vals, m.warnings = data, present, vals, notes
	m.running = running
	m.live.Store(&running)
	m.warn(notes)
}

func (m *Manager) warn(notes []string) {
	if m.opts.Warn != nil {
		seen := make(map[string]bool, len(notes))
		for _, note := range notes {
			if !seen[note] {
				m.opts.Warn(note)
				seen[note] = true
			}
		}
	}
}

func (m *Manager) resolve(doc document) (values, error) {
	out := values{configured: make(map[string]any, len(m.schema)), effective: make(map[string]any, len(m.schema)), sources: make(map[string]string, len(m.schema)), environment: make(map[string]string)}
	// Validate TOML even when the same key is overridden. A bad configured
	// value must never be masked by a temporary environment override.
	for _, s := range m.schema {
		raw, ok := doc.values[s.Key]
		source := "default"
		if !ok {
			raw = s.Default
		} else {
			source = "toml"
		}
		value, err := normalize(s, raw)
		if err != nil {
			return values{}, err
		}
		out.configured[s.Key], out.effective[s.Key], out.sources[s.Key] = value, cloneValue(value), source
		names := s.Env
		if m.legacyEnvironmentAliases {
			names = appendLegacyEnv(names)
		}
		for _, name := range names {
			raw, set := m.opts.Getenv(name)
			// All historical aliases treated an empty override as absent.
			if set && raw != "" {
				var parsed any
				if s.ParseEnv != nil {
					parsed, err = s.ParseEnv(raw)
				} else {
					parsed, err = parseEnv(s, raw)
				}
				if err != nil {
					return values{}, invalid("setting %s has an invalid value in %s", s.Key, name)
				}
				value, err = normalize(s, parsed)
				if err != nil {
					return values{}, invalid("setting %s has an invalid value in %s", s.Key, name)
				}
				out.effective[s.Key], out.sources[s.Key], out.environment[s.Key] = value, "environment", name
				break
			}
			if !s.Sensitive || s.SecretFileKey == "" || settingType(s) != "string" || m.explicitEnv[name+"_FILE"] {
				continue
			}
			if secretFile, set := m.opts.Getenv(name + "_FILE"); set && secretFile != "" {
				value, err := readSecret(secretFile)
				if err != nil {
					return values{}, invalid("cannot read mounted secret for %s via %s_FILE", s.Key, name)
				}
				checked, err := normalize(s, value)
				if err != nil {
					return values{}, invalid("invalid mounted secret for %s via %s_FILE", s.Key, name)
				}
				out.effective[s.Key], out.sources[s.Key], out.environment[s.Key] = checked, "environment", name+"_FILE"
				break
			}
		}
	}
	// File settings and direct env overrides have precedence over inline TOML
	// secrets. Direct environment overrides of the secret itself always win.
	for _, s := range m.schema {
		if s.SecretFileKey == "" || out.sources[s.Key] == "environment" {
			continue
		}
		secretFile, _ := out.effective[s.SecretFileKey].(string)
		if secretFile == "" {
			continue
		}
		secret, err := readSecret(secretFile)
		if err != nil {
			return values{}, invalid("cannot read mounted secret for %s", s.Key)
		}
		value, err := normalize(s, secret)
		if err != nil {
			return values{}, invalid("invalid mounted secret for %s", s.Key)
		}
		out.effective[s.Key], out.sources[s.Key], out.environment[s.Key] = value, out.sources[s.SecretFileKey], out.environment[s.SecretFileKey]
	}
	if err := validateWebPolicySelection(out.configured); err != nil {
		return values{}, err
	}
	if err := validateWebPolicySelection(out.effective); err != nil {
		return values{}, err
	}
	if m.opts.Validate != nil {
		if err := m.opts.Validate(cloneValues(out.effective)); err != nil {
			return values{}, invalid("%s", err)
		}
	}
	return out, nil
}

func parseEnv(s Setting, value string) (any, error) {
	switch settingType(s) {
	case "boolean":
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "1", "true", "yes", "on":
			return true, nil
		case "0", "false", "no", "off":
			return false, nil
		}
		return nil, ErrInvalid
	case "integer":
		return strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	case "list":
		result := []string{}
		for _, v := range strings.Split(value, ",") {
			if part := strings.TrimSpace(v); part != "" {
				result = append(result, part)
			}
		}
		return result, nil
	default:
		return value, nil
	}
}

func normalize(s Setting, v any) (any, error) {
	valid := false
	switch s.Default.(type) {
	case string:
		_, valid = v.(string)
	case bool:
		_, valid = v.(bool)
	case int, int64:
		switch number := v.(type) {
		case int:
			v, valid = int64(number), true
		case int64:
			valid = true
		}
	case []string:
		switch list := v.(type) {
		case []string:
			v, valid = append([]string{}, list...), true
		case []any:
			out := make([]string, 0, len(list))
			valid = true
			for _, item := range list {
				str, ok := item.(string)
				if !ok {
					valid = false
					break
				}
				out = append(out, str)
			}
			v = out
		}
	}
	if !valid {
		return nil, invalid("setting %s must be %s", s.Key, settingType(s))
	}
	if s.Validate != nil {
		if err := s.Validate(v); err != nil {
			// Descriptor authors need not remember to redact sensitive inputs.
			if s.Sensitive {
				return nil, invalid("setting %s is invalid", s.Key)
			}
			return nil, invalid("setting %s: %s", s.Key, err)
		}
	}
	return v, nil
}

func equalValue(s Setting, want, existing any) bool {
	have, err := normalize(s, existing)
	return err == nil && reflect.DeepEqual(want, have)
}

func settingType(s Setting) string {
	switch s.Default.(type) {
	case bool:
		return "boolean"
	case int, int64:
		return "integer"
	case []string:
		return "list"
	case string:
		return "string"
	default:
		return "a supported type"
	}
}

func cloneValue(v any) any {
	if list, ok := v.([]string); ok {
		return append([]string{}, list...)
	}
	return v
}

func cloneValues(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = cloneValue(v)
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func readSecret(path string) (string, error) {
	stat, err := os.Stat(path)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > maxSecretBytes {
		return "", ErrInvalid
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return "", ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSecretBytes+1))
	if err != nil || len(data) > maxSecretBytes {
		return "", ErrInvalid
	}
	// Drop the trailing newline Docker/Kubernetes secret files commonly have.
	data = bytes.TrimSuffix(bytes.TrimSuffix(data, []byte("\n")), []byte("\r"))
	if len(data) == 0 {
		return "", ErrInvalid
	}
	return string(data), nil
}

func appendLegacyEnv(names []string) []string {
	out := append([]string(nil), names...)
	for _, name := range names {
		if legacy, ok := brandmigration.LegacyEnv(name); ok {
			out = append(out, legacy)
		}
	}
	return out
}

// Preserve pre-TOML default SQLite databases. An explicit database setting
// or environment override still wins through normal configuration resolution.
func (m *Manager) useLegacyDatabaseDefault() {
	s := m.byKey["database.url"]
	current, ok := s.Default.(string)
	if !ok {
		return
	}
	rawPath, ok := strings.CutPrefix(current, "sqlite://")
	if !ok {
		return
	}
	filename, query, _ := strings.Cut(rawPath, "?")
	legacy := filepath.Join(filepath.Dir(filename), brandmigration.DatabaseFilename)
	if brandmigration.PreferExistingLegacyPath(filename, legacy) != legacy {
		return
	}
	s.Default = "sqlite://" + legacy + "?" + query
	m.byKey[s.Key] = s
	for i := range m.schema {
		if m.schema[i].Key == s.Key {
			m.schema[i] = s
			return
		}
	}
}
