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

func TestOfficialLoreLabelBotWorkflow(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || daemon == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	web, script := os.Getenv("SOURCELAB_TEST_LABEL_BOTS_WEB"), os.Getenv("SOURCELAB_TEST_LABEL_BOTS_BROWSER")
	for _, key := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE", "SOURCELAB_LORE_TLS_INSECURE"} {
		t.Setenv(key, "")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	d := startMirrorInstanceWithAuthAndWeb(t, cli, daemon, false, web)
	t.Cleanup(d.stop)
	var team, project struct{ ID string }
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/teams",
		map[string]string{"slug": "label-bot-fixture", "name": "Label bot fixture"}, &team, 201)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/teams/"+team.ID+"/projects",
		map[string]string{"slug": "automation", "name": "Automation"}, &project, 201)
	create := func(t *testing.T, slug string) mirrorRepo {
		t.Helper()
		var repo mirrorRepo
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+project.ID+"/repos",
			map[string]string{"slug": slug, "visibility": "private"}, &repo, 201)
		return repo
	}
	prepare := func(t *testing.T, repo mirrorRepo) (id, label string) {
		t.Helper()
		var issue, acceptedLabel, existingLabel struct{ ID string }
		root := "/api/v1/repos/" + repo.ID
		drillJSON(t, d.owner, http.MethodPost, root+"/issues",
			map[string]string{"title": "Triage the native issue", "body": "SourceLab Label Bot browser fixture"}, &issue, 201)
		drillJSON(t, d.owner, http.MethodPost, root+"/labels",
			map[string]string{"name": "triaged", "color": "#56783b"}, &acceptedLabel, 201)
		drillJSON(t, d.owner, http.MethodPost, root+"/labels",
			map[string]string{"name": "manual label", "color": "#305d99"}, &existingLabel, 201)
		drillJSON(t, d.owner, http.MethodPut, root+"/issues/"+issue.ID+"/labels",
			map[string][]string{"label_ids": {existingLabel.ID}}, nil, 200)
		return issue.ID, acceptedLabel.ID
	}
	t.Run("native_boundary", func(t *testing.T) {
		repo := create(t, "label-bot-native")
		d.seed(t, repo, "README.md", []byte("Official native Lore label bot fixture.\n"))
		issue, chosen := prepare(t, repo)
		base := "/api/v1/repos/" + repo.ID
		var issued labelBotFixtureKey
		drillJSON(t, d.owner, http.MethodPost, base+"/label-bots", map[string]any{
			"name": "native-boundary", "label_id": chosen, "expires_in_days": 1,
		}, &issued, 201)
		if code, body := putFixtureBotLabel(t, d.webURL, base+"/automation/issues/"+issue+"/labels/"+chosen, issued.Token); code != 204 || body != "" {
			t.Fatal("bot key did not add its exact allowed label in the native-backed repository")
		}

		dir := t.TempDir()
		remote := d.loreURL + "/" + repo.Native
		native := d.owner.createManagedToken(t, "standalone positive native login")
		mirrorLogin(t, cli, dir, filepath.Join(dir, "native"), d.ca, d.webURL, remote, native)
		cmd := e2eLoreCommand(cli, dir, filepath.Join(dir, "label-bot"), d.ca,
			"auth", "login", remote, "--token-type", "lore", "--auth-url", d.webURL, "--no-browser", "--non-interactive")
		cmd.Env = append(cmd.Env, "LORE_TOKEN="+issued.Token)
		if err := cmd.Run(); err == nil {
			t.Fatal("stock Lore accepted a label bot as a native identity")
		}
	})
	t.Run("browsers", func(t *testing.T) {
		if web == "" || script == "" {
			t.Skip("compiled web and browser driver not supplied")
		}
		for _, width := range []string{"1440", "390"} {
			t.Run(width, func(t *testing.T) {
				repo := create(t, "label-bot-"+width)
				issue, label := prepare(t, repo)
				ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, "node", script, d.webURL, width, repo.ID, "label-bot-"+width, issue, label)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("label bot browser failed at %s px: %v\n%s", width, err, out)
				} else {
					t.Log(string(out))
				}
			})
		}
	})
}
