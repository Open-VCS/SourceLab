package instanceconfig

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestLandingPublication(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "config.toml"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want, body string) {
		t.Helper()
		if mode, doc := m.PublicLanding(false); mode != want || doc != body {
			t.Fatalf("landing = %q, %q", mode, doc)
		}
		if mode, doc := m.PublicLanding(true); mode != "sign_in" || doc != "" {
			t.Fatal("restricted landing published")
		}
	}
	check("sign_in", "")
	for _, mode := range []string{"custom_markdown", "product_showcase", "explore_repositories", "sign_in", "unknown"} {
		raw, _ := json.Marshal(mode)
		_, err = m.Update(m.Snapshot().Revision, map[string]json.RawMessage{LandingModeKey: raw, LandingMarkdownKey: jsonValue(`"# Welcome"`)})
		if mode == "unknown" {
			if err == nil {
				t.Fatal("invalid mode accepted")
			}
			check("sign_in", "")
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body := ""
		if mode == "custom_markdown" {
			body = "# Welcome"
		}
		check(mode, body)
	}
}
