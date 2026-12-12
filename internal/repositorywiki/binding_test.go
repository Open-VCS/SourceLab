package repositorywiki

import (
	"strings"
	"testing"
)

func TestStableCompanionName(t *testing.T) {
	name, ok := RemoteName("studio/game")
	if !ok || name != "studio/game.wiki" {
		t.Fatalf("unexpected wiki remote name: %q", name)
	}
	for _, invalid := range []string{"no-namespace", "/empty", "empty/", "namespace/../nested", "./wiki", "namespace/..",
		"namespace/old.WIKI", "namespace/in?valid", "has space/wiki", "namespace/" + strings.Repeat("x", 251)} {
		if _, ok := RemoteName(invalid); ok {
			t.Errorf("accepted invalid wiki parent name %q", invalid)
		}
	}
}
