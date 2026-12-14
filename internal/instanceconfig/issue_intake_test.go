package instanceconfig

import (
	"path/filepath"
	"testing"
)

func TestIssueIntakePolicyEnvironmentOverride(t *testing.T) {
	for _, override := range []string{"", "false", "true"} {
		t.Run("override="+override, func(t *testing.T) {
			m, err := Open(filepath.Join(t.TempDir(), "sourcelab.toml"), Options{
				Getenv: func(k string) (string, bool) {
					return override, k == "SOURCELAB_ALLOW_NEW_ISSUES" && override != ""
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			wantRestriction := override == "false"
			if got := m.NewIssueRestriction(); (got != "") != wantRestriction {
				t.Fatalf("restriction = %q, want restriction %t", got, wantRestriction)
			}
			if !m.DefaultRepositoryIssuesEnabled() {
				t.Fatal("pause changed the existing repository feature default")
			}
		})
	}
}
