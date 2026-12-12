package instanceconfig

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

const oldAccessGroupPolicy = "organisations.allow_user_team_creation"

func TestProductionTeamPolicyMigration(t *testing.T) {
	for _, test := range []struct {
		name, input, preserve string
		oldSection, editable  bool
	}{
		{"header", "[organisations] # legacy header comment\nallow_user_team_creation = false # restricted by operator\n", "# legacy header comment", false, false},
		{"inline", "organisations = {allow_user_team_creation = false} # inline operator comment\n", "# inline operator comment", false, false},
		{"dotted", "organisations.allow_user_team_creation = false # dotted operator comment\n", "# dotted operator comment", false, false},
		{"unknown child", "[organisations]\nallow_user_team_creation = false\ncustom = 42 # custom operator comment\n", "custom = 42 # custom operator comment", true, false},
		{"explicit replacement", "[organisations]\nallow_user_team_creation = false\n[teams]\nallow_user_access_group_creation = true\nallow_user_team_creation = false\n", "allow_user_access_group_creation = true", false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "versionlab.toml")
			original := "config_version = 1 # version comment\n" + test.input
			write(t, path, original)
			clean := Options{Getenv: func(string) (string, bool) { return "", false }}
			readonly := clean
			readonly.ReadOnly = true
			view := open(t, path, readonly)
			if got := view.Value(AllowUserAccessGroupCreationKey); got != test.editable {
				t.Fatalf("read-only access group policy: %#v", got)
			}
			if got := string(read(t, path)); got != original {
				t.Fatal("read-only config open rewrote legacy file")
			}
			manager := open(t, path, clean)
			if got := manager.Value(AllowUserAccessGroupCreationKey); got != test.editable {
				t.Fatalf("migrated access group creation: %#v", got)
			}
			if got := manager.Value(AllowUserTeamCreationKey); got != !test.editable {
				t.Fatalf("migrated top-level team creation: %#v", got)
			}
			current := read(t, path)
			for _, want := range []string{"config_version = 2 # version comment", "[teams]", test.preserve} {
				if !strings.Contains(string(current), want) {
					t.Fatalf("migration omitted %q", want)
				}
			}
			if (strings.Contains(string(current), "[organisations]") != test.oldSection) ||
				strings.Contains(string(current), oldAccessGroupPolicy+" =") {
				t.Fatal("migration did not handle the retired section or old dotted key correctly")
			}
			backups, err := filepath.Glob(path + ".bak-*")
			if err != nil || len(backups) != 1 || string(read(t, backups[0])) != original {
				t.Fatalf("expected one original backup, got %v: %v", backups, err)
			}
			_ = open(t, path, clean)
			again, err := filepath.Glob(path + ".bak-*")
			if err != nil || len(again) != 1 || !bytes.Equal(current, read(t, path)) {
				t.Fatalf("restart reran migration or rewrote configuration: %v", err)
			}
		})
	}
}

func TestTeamPolicyEnvironmentCompatibilityAndPrecedence(t *testing.T) {
	type check struct {
		env         map[string]string
		groups, top bool
		groupSource string
	}
	for _, test := range []check{
		{map[string]string{}, false, true, ""},
		{map[string]string{"VERSIONLAB_ALLOW_USER_TEAM_CREATION": "true"}, true, true, "VERSIONLAB_ALLOW_USER_TEAM_CREATION"},
		{map[string]string{"VERSIONLAB_ALLOW_USER_TEAM_CREATION": "false", "VERSIONLAB_ALLOW_USER_ACCESS_GROUP_CREATION": "true", "VERSIONLAB_ALLOW_USER_TOP_LEVEL_TEAM_CREATION": "false"}, true, false, "VERSIONLAB_ALLOW_USER_ACCESS_GROUP_CREATION"},
		{map[string]string{"VERSIONLAB_ALLOW_USER_TEAM_CREATION": "true", "VERSIONLAB_ALLOW_USER_ACCESS_GROUP_CREATION": ""}, true, true, "VERSIONLAB_ALLOW_USER_TEAM_CREATION"},
	} {
		path := filepath.Join(t.TempDir(), "versionlab.toml")
		write(t, path, "config_version = 1\n[organisations]\nallow_user_team_creation = false\n")
		manager := open(t, path, Options{Getenv: func(name string) (string, bool) { v, ok := test.env[name]; return v, ok }})
		if manager.Value(AllowUserAccessGroupCreationKey) != test.groups || manager.Value(AllowUserTeamCreationKey) != test.top {
			t.Fatalf("unexpected independent effective policies with %v", test.env)
		}
		if manager.Configured(AllowUserAccessGroupCreationKey) != false || manager.Configured(AllowUserTeamCreationKey) != true {
			t.Fatal("environment values were incorrectly persisted")
		}
		for _, setting := range manager.Snapshot().Settings {
			if setting.Key == AllowUserAccessGroupCreationKey && setting.Environment != test.groupSource {
				t.Fatalf("wrong source for overridden access group policy: %+v", setting)
			}
		}
	}
}

func TestInvalidLegacyTeamPolicyFailsWithoutFileMutation(t *testing.T) {
	for _, input := range []string{
		"organisations = false\n",
		"organisations = {allow_user_team_creation = 'not-a-boolean'}\n",
	} {
		path := filepath.Join(t.TempDir(), "versionlab.toml")
		input = "config_version = 1\n" + input
		write(t, path, input)
		_, err := Open(path, Options{Getenv: func(string) (string, bool) { return "", false }})
		if !errors.Is(err, ErrInvalid) || string(read(t, path)) != input {
			t.Fatalf("invalid legacy policy did not fail closed or modified the file: %v", err)
		}
	}
}
