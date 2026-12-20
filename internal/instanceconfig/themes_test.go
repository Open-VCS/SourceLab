package instanceconfig

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestThemePolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	m, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !m.PermitsAppearance("nord", "dark", "reduced") || m.PermitsAppearance("fake", "", "") {
		t.Fatal("unexpected defaults")
	}
	for _, v := range []string{`{"default":"nord","enabled":["forest"],"custom":[]}`, `{"default":"nord","enabled":["nord"],"custom":[],"css":"bad"}`} {
		if validateThemes(v) == nil {
			t.Fatal("accepted invalid catalog")
		}
	}
	raw, _ := json.Marshal(`{"default":"forest","enforced":true,"enabled":["forest","nord"],"custom":[]}`)
	if _, err = m.Update(m.Snapshot().Revision, map[string]json.RawMessage{ThemeCatalogKey: raw, MotionKey: jsonValue(`"disabled"`)}); err != nil {
		t.Fatal(err)
	}
	m, err = Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if m.PermitsAppearance("nord", "", "") || m.PermitsAppearance("", "light", "") || m.PermitsAppearance("", "", "full") || !m.PermitsAppearance("", "", "") {
		t.Fatal("appearance enforcement failed")
	}
}
