package main

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestOfficialTeamReportingTokenBrowser(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_TEAM_REPORTING_WEB"), os.Getenv("SOURCELAB_TEST_TEAM_REPORTING_BROWSER")
	if cli == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled SourceLab web, and Team reporting browser required")
	}
	for _, key := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE", "SOURCELAB_LORE_TLS_INSECURE"} {
		t.Setenv(key, "")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuthAndWeb(t, cli, daemon, false, web)
	t.Cleanup(d.stop)
	// Exercise normal Team provisioning. The legacy mirror fixture has a
	// deliberately fixed membership ID that does not meet the web UUID schema.
	var team, project struct{ ID string }
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/teams",
		map[string]string{"slug": "team-reporting-fixture", "name": "Team reporting fixture"}, &team, 201)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/teams/"+team.ID+"/projects",
		map[string]string{"slug": "reporting", "name": "Reporting"}, &project, 201)
	create := func(t *testing.T, slug string) mirrorRepo {
		t.Helper()
		var repo mirrorRepo
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+project.ID+"/repos",
			map[string]string{"slug": slug, "visibility": "private"}, &repo, 201)
		return repo
	}
	t.Run("native_auth_boundary", func(t *testing.T) {
		repo := create(t, "reporting-native-boundary")
		dir := t.TempDir()
		remote := d.loreURL + "/" + repo.Native
		native := d.owner.createManagedToken(t, "native login positive control")
		mirrorLogin(t, cli, dir, filepath.Join(dir, "native"), d.ca, d.webURL, remote, native)

		var issued struct{ Token string }
		path := "/api/v1/teams/" + team.ID + "/access-tokens"
		drillJSON(t, d.owner, http.MethodPost, path, map[string]any{
			"name": "protocol boundary fixture", "repository_ids": []string{repo.ID},
			"scopes": []string{"team:repositories:read"}, "expires_in_days": 1,
		}, &issued, 201)
		if issued.Token == "" {
			t.Fatal("the disposable reporting credential was not issued")
		}
		cmd := e2eLoreCommand(cli, dir, filepath.Join(dir, "reporting"), d.ca,
			"auth", "login", remote, "--token-type", "lore", "--auth-url", d.webURL, "--no-browser", "--non-interactive")
		cmd.Env = append(cmd.Env, "LORE_TOKEN="+issued.Token)
		if err := cmd.Run(); err == nil {
			t.Fatal("the native client accepted a web-only Team reporting credential")
		}
	})

	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			primary, secondary := "report-fixture-"+width, "not-selected-"+width
			repo := create(t, primary)
			other := create(t, secondary)
			d.seed(t, repo, "README.md", []byte("Official native repository fixture.\n"))
			var issue struct{ ID string }
			drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/issues",
				map[string]string{"title": "Selected reporting issue", "body": "Only delegated issue readers can access this."}, &issue, 201)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", script, d.webURL, width, team.ID, repo.ID, primary, other.ID, issue.ID)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Team reporting browser failed: %v\n%s", err, out)
			}
			t.Log(string(out))
		})
	}
}
