package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type nativeRepositoryActivityReport struct {
	ObservedAt string `json:"observed_at"`
	Activity   struct {
		State        string
		BranchCount  *int `json:"branch_count"`
		Contributors []struct {
			Kind, Label string
			Count       int
		}
	} `json:"commit_activity"`
	Days []struct {
		Date       string
		Commits    *int
		WebCommits int `json:"web_commits"`
	}
}

func TestOfficialLoreRepositoryCommitActivity(t *testing.T) {
	cli, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if cli == "" || server == "" {
		t.Skip("official Lore CLI and daemon required")
	}
	// The normal Official Lore job tests the real API without depending on
	// a browser installation. To also test the built UI, set both paths:
	// SOURCELAB_TEST_ACTIVITY_WEB=/absolute/path/to/apps/web/build
	// SOURCELAB_TEST_ACTIVITY_BROWSER=/absolute/path/to/apps/web/scripts/native-repository-commit-activity-browser.mjs
	web, browser := os.Getenv("SOURCELAB_TEST_ACTIVITY_WEB"), os.Getenv("SOURCELAB_TEST_ACTIVITY_BROWSER")
	if (web == "") != (browser == "") {
		t.Fatal("supply both Activity browser paths or neither")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	for _, name := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE", "SOURCELAB_LORE_TLS_INSECURE"} {
		t.Setenv(name, "")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, cli, server, true, web)
	if !strings.HasPrefix(d.authURL, "https://localhost:") || d.authCA == "" {
		t.Fatal("expected signed Lore authentication over the fixture's HTTPS listener")
	}
	scratch := t.TempDir()
	trust := filepath.Join(scratch, "roots.pem")
	var roots []byte
	for _, path := range []string{d.ca, d.authCA} {
		pem, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		roots = append(append(roots, pem...), '\n')
	}
	mirrorWrite(t, trust, roots)

	repo := d.create(t, "all-source-activity")
	started := time.Now().UTC()
	webPin := d.seed(t, repo, "README.md", []byte("Authenticated web ancestor.\n"))
	remote := d.loreURL + "/" + repo.Native
	clone := func(name, token string) (home, dir string) {
		t.Helper()
		home, dir = filepath.Join(scratch, name+"-home"), filepath.Join(scratch, name+"-clone")
		mirrorLogin(t, cli, scratch, home, trust, d.authURL, remote, token)
		mirrorCLI(t, cli, scratch, home, trust, "clone", remote, dir)
		if base := mirrorField(t, mirrorCLI(t, cli, dir, home, trust, "--offline", "history", "--oneline", "1"),
			"revisionHistoryEntry", "revision"); base != webPin {
			t.Fatal("the native and mirror paths must share the exact web ancestor")
		}
		return home, dir
	}
	push := func(home, dir, branch, name string) string {
		t.Helper()
		mirrorWrite(t, filepath.Join(dir, name), []byte(name+"\n"))
		mirrorCLI(t, cli, dir, home, trust, "stage", name)
		mirrorCLI(t, cli, dir, home, trust, "commit", name)
		mirrorCLI(t, cli, dir, home, trust, "push")
		return mirrorField(t, mirrorCLI(t, cli, dir, home, trust, "--remote", "branch", "info", branch), "branchInfo", "latestRemote")
	}
	home, feature := clone("native", d.owner.createManagedToken(t, "native Activity fixture"))
	mirrorCLI(t, cli, feature, home, trust, "branch", "create", "activity-feature", "--scope", "default")
	mirrorCLI(t, cli, feature, home, trust, "branch", "switch", "activity-feature")
	first := push(home, feature, "activity-feature", "native-first.txt")
	tip := push(home, feature, "activity-feature", "native-second.txt")

	var writer struct{ Token, Mode string }
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/access-tokens",
		map[string]any{"name": "Activity mirror writer", "expires_in_days": 1, "mode": "mirror_write"}, &writer, http.StatusCreated)
	if writer.Token == "" || writer.Mode != "mirror_write" {
		t.Fatal("expected a signed repository-scoped mirror writer")
	}
	mirrorHome, mirrorDir := clone("mirror", writer.Token)
	mirror := push(mirrorHome, mirrorDir, "main", "mirror-snapshot.txt")
	written := time.Now().UTC()
	pins := make(map[string]struct{}, 4)
	for _, pin := range []string{webPin, first, tip, mirror} {
		if len(pin) != 64 || strings.Trim(pin, "0") == "" {
			t.Fatal("fixture did not publish a non-zero full Lore revision")
		}
		pins[pin] = struct{}{}
	}
	if len(pins) != 4 {
		t.Fatal("fixture did not publish four distinct Lore revisions")
	}
	waitForNativeActivityTips(t, cli, feature, home, trust, map[string]string{"main": mirror, "activity-feature": tip})

	activity := "/api/v1/repos/" + repo.ID + "/activity"
	reader := newSessionClient(t, d.webURL)
	readerID := reader.register(t, "activityreader", "activityreader@example.test", "disposable-strong-password")
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+repo.ID+"/collaborators",
		map[string]string{"user_id": readerID, "role": "read"}, nil, http.StatusCreated)
	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "activityoutsider", "activityoutsider@example.test", "disposable-strong-password")
	var report nativeRepositoryActivityReport
	deadline := time.Now().Add(62 * time.Second)
	for {
		drillJSON(t, d.owner, http.MethodGet, activity, nil, &report, http.StatusOK)
		if report.Activity.State == "observed" {
			break
		}
		if report.Activity.State != "collecting" || time.Now().After(deadline) {
			t.Fatalf("signed Lore Activity never reached an observed report: state=%q", report.Activity.State)
		}
		time.Sleep(350 * time.Millisecond)
	}
	assertNativeRepositoryActivity(t, report, started, written)
	// Query after the owner's report is collected, not just before the
	// cache has anything to disclose to an in-scope reader or outsider.
	for _, check := range []struct {
		client *sessionClient
		want   int
	}{{reader, http.StatusForbidden}, {outsider, http.StatusNotFound}} {
		status, body := check.client.request(t, http.MethodGet, activity, nil)
		if status != check.want || strings.Contains(string(body), `"commit_activity"`) {
			t.Fatalf("unprivileged Activity read returned HTTP %d or leaked data; wanted %d with no report", status, check.want)
		}
	}
	if browser != "" {
		cmd := exec.CommandContext(t.Context(), "node", browser, d.webURL, repo.ID)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("stock Lore commit Activity browser: %v\n%s", err, output)
		}
		t.Log(string(output))
	}
}

func waitForNativeActivityTips(t *testing.T, cli, dir, home, trust string, want map[string]string) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		raw := mirrorCLI(t, cli, dir, home, trust, "--remote", "branch", "list")
		got := make(map[string]string)
		for _, line := range strings.Split(raw, "\n") {
			var event struct {
				Tag  string `json:"tagName"`
				Data struct {
					Name, Latest, Location string
					Archived               bool
				}
			}
			if json.Unmarshal([]byte(line), &event) == nil && event.Tag == "branchListEntry" && event.Data.Location == "remote" &&
				!event.Data.Archived && strings.Trim(event.Data.Latest, "0") != "" {
				got[event.Data.Name] = event.Data.Latest
			}
		}
		if maps.Equal(want, got) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("stock Lore did not list the two independently published active tips: %v", got)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func assertNativeRepositoryActivity(t *testing.T, report nativeRepositoryActivityReport, started, written time.Time) {
	t.Helper()
	observed, err := time.Parse(time.RFC3339Nano, report.ObservedAt)
	if err != nil || report.Activity.BranchCount == nil || *report.Activity.BranchCount != 2 || len(report.Days) != 30 {
		t.Fatalf("expected two active branches and a complete 30-day calendar, got %+v", report)
	}
	var total, web int
	for i, day := range report.Days {
		if day.Date != observed.UTC().AddDate(0, 0, i-29).Format(time.DateOnly) || day.Commits == nil {
			t.Fatalf("invalid UTC date or unobserved bucket at %d: %+v", i, day)
		}
		if *day.Commits != 0 && (day.Date < started.Format(time.DateOnly) || day.Date > written.Format(time.DateOnly)) {
			t.Fatalf("a fixture commit was counted outside its independent UTC write window: %+v", day)
		}
		total, web = total+*day.Commits, web+day.WebCommits
	}
	if total != 4 || web != 1 {
		t.Fatalf("wanted four unique Lore revisions and one legacy web commit; got %d and %d", total, web)
	}
	var credited, verified int
	previous := total
	for _, row := range report.Activity.Contributors {
		if row.Count < 1 || row.Count > previous {
			t.Fatalf("invalid contributor ranking: %+v", report.Activity.Contributors)
		}
		credited, previous = credited+row.Count, row.Count
		switch row.Kind {
		case "verified":
			if row.Label != "mirrorowner" {
				t.Fatalf("native data was attributed to the wrong verified web account: %+v", row)
			}
			verified += row.Count
		case "recorded", "unknown":
		default:
			t.Fatalf("unexpected Activity identity class %q", row.Kind)
		}
	}
	if credited != total || verified != 1 {
		t.Fatalf("expected all revisions counted and exactly one verified web attribution; got %d and %d", credited, verified)
	}
}
