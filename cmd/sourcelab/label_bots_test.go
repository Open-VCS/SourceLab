package main

import (
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/google/uuid"
)

type labelBotFixtureKey struct {
	ID, Token string
}

func putFixtureBotLabel(t *testing.T, origin, path, key string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, origin+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, string(body)
}

func TestLabelBotScopeAndLifecycle(t *testing.T) {
	srv, manager, db := serveWebPolicyFixture(t, "")
	setRequireAuthentication(t, db, true)
	owner, operations, reader := newSessionClient(t, srv.URL), newSessionClient(t, srv.URL), newSessionClient(t, srv.URL)
	ownerID := owner.register(t, "labelowner", "labelowner@fixture.test", "label-owner-test-password")
	opsID := operations.register(t, "labeladmin", "labeladmin@fixture.test", "label-admin-test-password")
	readerID := reader.register(t, "labelreader", "labelreader@fixture.test", "label-reader-test-password")
	repo, other := seedLabelBotRepositories(t, db, ownerID)
	root := "/api/v1/repos/" + repo
	foreign := "/api/v1/repos/" + other
	bots := root + "/label-bots"
	makeLabel := func(root, name string) string {
		t.Helper()
		var label struct{ ID string }
		drillJSON(t, owner, "POST", root+"/labels", map[string]string{"name": name, "color": "#c43f18"}, &label, 201)
		return label.ID
	}
	makeIssue := func(root string) string {
		t.Helper()
		var created struct {
			Issue struct{ ID string }
			ID    string
		}
		drillJSON(t, owner, "POST", root+"/issues", map[string]string{"title": "Internal fixture issue", "body": "Not contained in bot responses"}, &created, 201)
		if created.Issue.ID != "" {
			return created.Issue.ID
		}
		if created.ID == "" {
			t.Fatal("could not obtain newly created issue UUID")
		}
		return created.ID
	}
	allowed, otherLabel, unrelated := makeLabel(root, "triage"), makeLabel(root, "existing"), makeLabel(foreign, "foreign")
	issueID, unrelatedIssue := makeIssue(root), makeIssue(foreign)
	path := func(repoPath, issue, label string) string {
		return repoPath + "/automation/issues/" + issue + "/labels/" + label
	}
	target := path(root, issueID, allowed)
	policy := func(markdown string) {
		t.Helper()
		drillJSON(t, owner, "PATCH", "/api/v1/admin/configuration", map[string]any{
			"revision": manager.Snapshot().Revision,
			"changes":  map[string]any{instanceconfig.WebPolicyRequiredKey: true, instanceconfig.WebPolicyMarkdownKey: markdown},
		}, nil, 200)
	}
	accept := func(client *sessionClient) {
		t.Helper()
		drillJSON(t, client, "POST", "/api/v1/auth/terms", map[string]any{"accepted": true, "revision": manager.WebPolicy().Revision}, nil, 204)
	}
	machine := func(path, key string, want int) {
		t.Helper()
		status, body := putFixtureBotLabel(t, srv.URL, path, key)
		if status != want || strings.Contains(body, "Internal fixture issue") || strings.Contains(body, "Not contained in bot responses") ||
			(want == 204 && body != "") {
			t.Fatalf("label bot route returned HTTP %d, expected %d with no issue content: %s", status, want, body)
		}
	}
	input := func(name, label string) map[string]any {
		return map[string]any{"name": name, "label_id": label, "expires_in_days": 14}
	}
	issueKey := func(client *sessionClient, name, label string) labelBotFixtureKey {
		t.Helper()
		var issued labelBotFixtureKey
		drillJSON(t, client, "POST", bots, input(name, label), &issued, 201)
		if !opaquebearer.ValidID(issued.ID) || !strings.HasPrefix(issued.Token, "sl_issue_bot_") {
			t.Fatal("new label bot did not return its expected one-time key")
		}
		return issued
	}
	run := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	count := func(want int, query string, args ...any) {
		t.Helper()
		var got int
		if err := db.QueryRowContext(t.Context(), query, args...).Scan(&got); err != nil || got != want {
			t.Fatalf("expected %d results, got %d: %v", want, got, err)
		}
	}

	drillJSON(t, owner, "POST", root+"/collaborators", map[string]string{"user_id": readerID, "role": "write"}, nil, 201)
	drillJSON(t, reader, "POST", bots, input("writer", allowed), nil, 403)
	drillJSON(t, owner, "POST", root+"/collaborators", map[string]string{"user_id": opsID, "role": "admin"}, nil, 201)
	csrf := owner.csrf
	owner.csrf = ""
	got, _ := owner.request(t, "POST", bots, input("needs-csrf", allowed))
	owner.csrf = csrf
	if got != 401 && got != 403 {
		t.Fatalf("missing CSRF was not rejected: %d", got)
	}
	drillJSON(t, owner, "POST", bots, input("foreign-label", unrelated), nil, 404)
	drillJSON(t, owner, "POST", bots, map[string]any{"name": "bad-lifetime", "label_id": allowed, "expires_in_days": 91}, nil, 422)
	drillJSON(t, owner, "PUT", target, nil, nil, 401) // browser cookies grant no machine authority

	key := issueKey(operations, "triage-bot", allowed)
	drillJSON(t, owner, "POST", bots, input("triage-bot", allowed), nil, 409)
	var digest string
	if err := db.QueryRowContext(t.Context(), "SELECT digest FROM issue_label_bots WHERE id=?", key.ID).Scan(&digest); err != nil ||
		digest == key.Token || !opaquebearer.Matches(key.Token, digest) {
		t.Fatal("label bot credential is not digest-only")
	}
	if status, raw := owner.request(t, "GET", bots, nil); status != 200 || strings.Contains(string(raw), key.Token) ||
		strings.Contains(string(raw), digest) || !strings.Contains(string(raw), key.ID) {
		t.Fatal("wrong label bot inventory projection")
	}
	for _, operation := range []struct{ method, path string }{
		{"GET", "/api/v1/auth/me"}, {"GET", root + "/issues/" + issueID}, {"GET", bots},
		{"PUT", root + "/issues/" + issueID + "/labels"}, {"POST", "/api/v1/ci/revision-status"}, {"DELETE", target},
	} {
		t.Run("denied-"+operation.method+operation.path, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), operation.method, srv.URL+operation.path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+key.Token)
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			switch res.StatusCode {
			case 401, 403, 404, 405: // concealed private resources and unsupported methods also deny authority
			default:
				t.Fatalf("bot got implicit rights outside its single route: %d", res.StatusCode)
			}
		})
	}
	machine(path(foreign, unrelatedIssue, unrelated), key.Token, 401)
	machine(path(root, unrelatedIssue, allowed), key.Token, 404)
	machine(path(root, issueID, otherLabel), key.Token, 404)
	machine(target+"?unexpected=yes", key.Token, 400)
	readOnlyRoot := t.TempDir()
	readOnly, err := instanceconfig.Open(filepath.Join(readOnlyRoot, "sourcelab.toml"), instanceconfig.Options{
		Seed: map[string]any{instanceconfig.ReadOnlyModeKey: true},
	})
	if err != nil || !readOnly.ReadOnlyMode() {
		t.Fatalf("could not start read-only fixture: %v", err)
	}
	readOnlyServer := httptest.NewServer(applicationWithRepoOptions(lore.CLI{}, db, "", readOnlyRoot, nil, repoapi.Options{Root: readOnlyRoot}, readOnly))
	defer readOnlyServer.Close()
	if status, _ := putFixtureBotLabel(t, readOnlyServer.URL, target, key.Token); status != 403 {
		t.Fatalf("a valid bot must not mutate in read-only mode: %d", status)
	}
	drillJSON(t, owner, "PUT", root+"/issues/"+issueID+"/labels", map[string][]string{"label_ids": {otherLabel}}, nil, 200)

	run(`CREATE TRIGGER reject_label_bot_audit BEFORE INSERT ON repository_audit_events
		WHEN NEW.action='apply_bot_issue_label' BEGIN SELECT RAISE(ABORT,'audit unavailable'); END`)
	machine(target, key.Token, 503)
	count(0, "SELECT COUNT(*) FROM issue_labels WHERE issue_id=? AND label_id=?", issueID, allowed)
	run("DROP TRIGGER reject_label_bot_audit")
	machine(target, key.Token, 204)
	machine(target, key.Token, 204)
	count(2, "SELECT COUNT(*) FROM issue_labels WHERE issue_id=? AND label_id IN (?,?)", issueID, allowed, otherLabel)
	count(1, "SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND actor_kind='bot' AND actor_id=? AND actor_label=? AND issue_id=? AND label_id=?",
		repo, key.ID, "triage-bot", issueID, allowed)
	if status, raw := owner.request(t, "GET", root+"/audit-log", nil); status != 200 ||
		!strings.Contains(string(raw), `"actor_kind":"bot"`) || !strings.Contains(string(raw), `"actor":"triage-bot"`) || strings.Contains(string(raw), key.Token) {
		t.Fatalf("audit attribution missing or wrong: %d", status)
	}
	drillJSON(t, owner, "PATCH", root+"/collaborators/"+opsID, map[string]string{"role": "read"}, nil, 200)
	machine(target, key.Token, 401)
	drillJSON(t, owner, "DELETE", bots+"/"+key.ID, nil, nil, 204)
	drillJSON(t, owner, "DELETE", bots+"/"+key.ID, nil, nil, 204)
	count(1, "SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=? AND action='revoke_label_bot'", repo)
	machine(target, key.Token, 401)

	key = issueKey(owner, "state-check", allowed)
	run("UPDATE users SET suspended=TRUE WHERE id=?", ownerID)
	machine(target, key.Token, 401)
	run("UPDATE users SET suspended=FALSE WHERE id=?", ownerID)
	run("UPDATE repositories SET issues_enabled=FALSE WHERE id=?", repo)
	machine(target, key.Token, 401)
	run("UPDATE repositories SET issues_enabled=TRUE WHERE id=?", repo)
	drillJSON(t, owner, "POST", root+"/archive", nil, nil, 200)
	drillJSON(t, owner, "POST", root+"/unarchive", nil, nil, 200)
	machine(target, key.Token, 401)

	key = issueKey(owner, "settings-archive-check", allowed)
	verifySettingsArchiveRevokesLabelBot(t, db, owner, reader, repo, key.ID)
	machine(target, key.Token, 401)

	key = issueKey(owner, "transfer-check", allowed)
	drillJSON(t, owner, "POST", root+"/transfer", map[string]string{"user_id": opsID}, nil, 200)
	drillJSON(t, operations, "POST", root+"/transfer", map[string]string{"user_id": ownerID}, nil, 200)
	machine(target, key.Token, 401)

	key = issueKey(owner, "expiry-check", allowed)
	run("UPDATE issue_label_bots SET expires_at=1 WHERE id=?", key.ID)
	machine(target, key.Token, 401)

	key = issueKey(owner, "terms-check", allowed)
	policy("# Required fixture terms")
	machine(target, key.Token, 401)
	accept(owner)
	machine(target, key.Token, 204)
	drillJSON(t, owner, "DELETE", root+"/labels/"+allowed, nil, nil, 204)
	machine(target, key.Token, 404)
	count(1, "SELECT COUNT(*) FROM issue_labels WHERE issue_id=? AND label_id=?", issueID, otherLabel)
}

// Use the normal authenticated Repository Settings PATCH. Read the archive
// state and revocation marker together to check atomicity and idempotence.
func verifySettingsArchiveRevokesLabelBot(t *testing.T, db *sql.DB, owner, writer *sessionClient, repo, bot string) {
	t.Helper()
	path := "/api/v1/repos/" + repo
	type archiveState struct {
		archived            bool
		description         string
		generation, revoked int64
		settingsAudits      int
	}
	state := func() archiveState {
		t.Helper()
		var out archiveState
		err := db.QueryRowContext(t.Context(), `SELECT r.archived, r.description, r.access_group_grant_generation, b.revoked_at,
			(SELECT COUNT(*) FROM repository_audit_events WHERE repository_id=r.id AND action='update_settings')
			FROM repositories r JOIN issue_label_bots b ON b.repository_id=r.id WHERE r.id=? AND b.id=?`, repo, bot).
			Scan(&out.archived, &out.description, &out.generation, &out.revoked, &out.settingsAudits)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	sqlFixture := func(query string) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	before := state()
	if before.archived || before.revoked != 0 {
		t.Fatalf("expected an active repository and active bot: %+v", before)
	}
	drillJSON(t, writer, "PATCH", path, map[string]bool{"archived": true}, nil, http.StatusForbidden)
	if out := state(); out != before {
		t.Fatalf("rejected archive changed repository or bot: before=%+v, after=%+v", before, out)
	}
	const description = "Archived from general settings"
	update := map[string]any{"archived": true, "description": description}
	sqlFixture(`CREATE TRIGGER reject_general_archive_audit BEFORE INSERT ON repository_audit_events
		WHEN NEW.action='update_settings' BEGIN SELECT RAISE(ABORT,'fixture audit unavailable'); END`)
	drillJSON(t, owner, "PATCH", path, update, nil, http.StatusInternalServerError)
	if out := state(); out != before {
		t.Fatalf("failed audit did not roll back the archive and revocation together: before=%+v, after=%+v", before, out)
	}
	sqlFixture("DROP TRIGGER reject_general_archive_audit")

	drillJSON(t, owner, "PATCH", path, update, nil, http.StatusOK)
	archived := state()
	if !archived.archived || archived.description != description || archived.revoked <= 0 ||
		archived.generation != before.generation+1 || archived.settingsAudits != before.settingsAudits+1 {
		t.Fatalf("settings archive did not apply the normal permanent lifecycle: before=%+v, after=%+v", before, archived)
	}
	drillJSON(t, owner, "PATCH", path, map[string]bool{"archived": true}, nil, http.StatusOK)
	if out := state(); out != archived {
		t.Fatalf("repeating an archive duplicated a side effect or audit: before=%+v, after=%+v", archived, out)
	}

	// Non-archive settings in the same PATCH remain editable as before.
	drillJSON(t, owner, "PATCH", path, map[string]any{"archived": true, "description": "Retained archive notes"}, nil, http.StatusOK)
	archived.description = "Retained archive notes"
	archived.settingsAudits++
	if out := state(); out != archived {
		t.Fatalf("repeated archive incorrectly blocked another settings change or repeated revocation: want=%+v, got=%+v", archived, out)
	}

	drillJSON(t, owner, "PATCH", path, map[string]bool{"archived": false}, nil, http.StatusOK)
	want := archived
	want.archived = false
	want.settingsAudits++
	if out := state(); out != want {
		t.Fatalf("restoring ordinary settings did not preserve permanent revocation: want=%+v, got=%+v", want, out)
	}
}

func seedLabelBotRepositories(t *testing.T, db *sql.DB, owner string) (string, string) {
	t.Helper()
	team, project := uuid.NewString(), uuid.NewString()
	at := "2026-12-17T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO teams(id,slug,name,created_at) VALUES (?,?,?,?)", team, "label-bots", "Label bots fixture", at)
	exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES (?,?,?,?,?)", project, team, "label-bots", "Label bots fixture", at)
	repositories := []string{uuid.NewString(), uuid.NewString()}
	for i, repo := range repositories {
		slug := fmt.Sprintf("label-bot-repo-%d", i)
		exec(`INSERT INTO repositories (id,project_id,storage_id,owner_id,slug,description,visibility,lore_repository_id,lore_remote_name,provisioning_state,created_at)
			VALUES (?,?,?,?,?,'','private',?,?,'active',?)`,
			repo, project, uuid.NewString(), owner, slug, strings.Repeat(fmt.Sprint(i+1), 32), "labelowner/"+slug, at)
	}
	return repositories[0], repositories[1]
}
