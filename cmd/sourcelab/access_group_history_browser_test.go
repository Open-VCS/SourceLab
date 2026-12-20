package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestAccessGroupHistoryBrowser(t *testing.T) {
	web := os.Getenv("SOURCELAB_TEST_ACCESS_GROUP_HISTORY_WEB")
	if web == "" {
		t.Skip("requires built web assets and Chromium")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	root := t.TempDir()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "history.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, readOnly := range []bool{false, true} {
		t.Run("read-only="+strconv.FormatBool(readOnly), func(t *testing.T) {
			server := httptest.NewUnstartedServer(nil)
			defer server.Close()
			origin := "http://" + server.Listener.Addr().String()
			t.Setenv("SOURCELAB_PUBLIC_URL", origin)
			t.Setenv("SOURCELAB_READ_ONLY", strconv.FormatBool(readOnly))
			manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{})
			if err != nil {
				t.Fatal(err)
			}
			server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, &serviceState{}, repoapi.Options{Root: root}, manager)
			server.Start()
			if !readOnly {
				for _, user := range []string{"audit-admin", "audit-member"} {
					newSessionClient(t, origin).register(t, user, user+"@fixture.test", "disposable-audit-password")
				}
			}
			script := filepath.Join(filepath.Dir(web), "scripts", "native-access-group-history.mjs")
			cmd := exec.CommandContext(ctx, "node", script, origin, strconv.FormatBool(readOnly))
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Chromium: %v\n%s", err, out)
			}
			t.Log(string(out))
		})
		if t.Failed() {
			return
		}
	}
}
