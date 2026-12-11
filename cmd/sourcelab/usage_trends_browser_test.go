package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestUsageTrendsBrowser(t *testing.T) {
	web := os.Getenv("SOURCELAB_TEST_USAGE_TRENDS_WEB")
	script := os.Getenv("SOURCELAB_TEST_USAGE_TRENDS_BROWSER")
	if web == "" || script == "" {
		t.Skip("requires compiled SourceLab web assets and the usage trends browser script")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root := t.TempDir()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(root, "trends.db")+"?mode=rwc")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	t.Setenv("SOURCELAB_PUBLIC_URL", origin)
	manager, err := instanceconfig.Open(filepath.Join(root, "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = applicationWithRepoOptions(lore.CLI{}, db, web, root, nil, repoapi.Options{Root: root}, manager)
	server.Start()
	defer server.Close()
	run := func(phase string) {
		t.Helper()
		output, err := exec.CommandContext(ctx, "node", script, server.URL, phase).CombinedOutput()
		if err != nil {
			t.Fatalf("Chromium usage trends %s: %v\n%s", phase, err, output)
		}
		t.Log(string(output))
	}
	run("empty")

	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.CaptureUsageTrend(ctx, orm, now.AddDate(0, 0, -3)); err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(&store.OrganisationTeam{ID: "real-team-data", OrganisationID: "fixture-org", Name: "Private sample team",
		NameKey: "private-sample-team", Revision: "placeholder-revision"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, when := range []time.Time{now.AddDate(0, 0, -2), now} {
		if err := store.CaptureUsageTrend(ctx, orm, when); err != nil {
			t.Fatal(err)
		}
	}
	run("history")
}
