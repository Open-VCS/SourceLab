package adminapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestBackgroundMirrorSchedulingShowsEffectivePolicy(t *testing.T) {
	const endpoint = "/api/v1/admin/background-jobs?queue="
	for _, envPaused := range []bool{false, true} {
		name := "live-config"
		var envSettings map[string]string
		if envPaused {
			name = "environment-override"
			envSettings = map[string]string{"SOURCELAB_MANAGED_MIRRORS_ENABLED": "false"}
		}
		t.Run(name, func(t *testing.T) {
			e, _ := configurationFixture(t, envSettings)
			admin := e.register("administrator", "admin@example.test", "password-long-enough")
			orm, err := store.OpenGORMFromDB(e.db)
			if err != nil {
				t.Fatal(err)
			}
			due := time.Now().Add(time.Hour).Unix()
			jobs := []mirrorjob.Job{
				{ID: "failure", RepositoryID: "repo", LocalBranch: "main", Enabled: true, NextDue: due, Status: "git_tls_failed"},
				{ID: "leased", RepositoryID: "repo", LocalBranch: "release", Enabled: true, NextDue: due + 1, LeaseUntil: due, Status: "pending"},
				{ID: "disabled", RepositoryID: "repo", LocalBranch: "old", NextDue: due + 2, Status: "synced"},
			}
			if err := orm.Create(&jobs).Error; err != nil {
				t.Fatal(err)
			}
			type wireSnapshot struct {
				backgroundQueue
				Paused bool `json:"scheduling_paused"`
			}
			assertPaused := func(want bool) {
				t.Helper()
				response := e.request(http.MethodGet, endpoint+"mirrors", admin, nil)
				assertError(t, response, http.StatusOK, "")
				// Decode the wire contract independently of the server DTO.
				view := decodeJSONBody[wireSnapshot](t, response)
				if view.Paused != want || len(view.Jobs) != 3 ||
					view.Jobs[0].State != "git_tls_failed" || view.Jobs[0].ObservedUnix != due ||
					view.Jobs[1].State != "running" || view.Jobs[2].State != "disabled" {
					t.Fatalf("unexpected effective policy or changed job state: %s", response.Body)
				}
				other := e.request(http.MethodGet, endpoint+"ci", admin, nil)
				if got := decodeJSONBody[wireSnapshot](t, other); got.Paused {
					t.Fatal("mirror policy unexpectedly affected CI scheduling")
				}
			}
			assertPaused(envPaused)
			if !envPaused {
				for _, enabled := range []bool{false, true} {
					current := configurationResponse(t, e.request(http.MethodGet, configurationEndpoint, admin, nil))
					configurationResponse(t, e.request(http.MethodPatch, configurationEndpoint, admin,
						configurationPatch(current.Revision, map[string]any{instanceconfig.ManagedMirrorsEnabledKey: enabled})))
					assertPaused(!enabled)
				}
			}
		})
	}
}

// The worker admits only the enabled and unpaused rows. The admin view should
// explain when the saved due time cannot produce a new run, without changing
// that timestamp, the last outcome, or an existing lease.
func TestBackgroundMirrorSchedulingReportsScopedPauses(t *testing.T) {
	e, _ := configurationFixture(t, nil)
	admin := e.register("administrator", "admin@example.test", "password-long-enough")
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := e.db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO teams(id,slug,name,created_at,pause_managed_mirrors) VALUES ('studio','studio','Studio',?,TRUE), ('individual','individual','Individual',?,FALSE)", stamp, stamp)
	exec("INSERT INTO projects(id,team_id,slug,name,created_at) VALUES ('project','studio','art','Art',?), ('individual-project','individual','personal','Personal',?)", stamp, stamp)
	for _, repo := range []struct {
		id      string
		project string
		paused  bool
	}{
		{"team-repo", "project", true},
		{"personal-repo", "individual-project", true},
		{"active-repo", "individual-project", false},
	} {
		exec(`INSERT INTO repositories(id,project_id,storage_id,owner_id,slug,visibility,archived,lore_remote_name,provisioning_state,created_at,pause_managed_mirrors)
			VALUES (?,?,?,?,?,'private',FALSE,?,'active',?,?)`, repo.id, repo.project, repo.id, admin.UserID, repo.id, "internal-"+repo.id, stamp, repo.paused)
	}
	orm, err := store.OpenGORMFromDB(e.db)
	if err != nil {
		t.Fatal(err)
	}
	const endpoint = "/api/v1/admin/background-jobs?queue=mirrors"
	const secret = "unpublished-job-data"
	now := time.Now().Unix()
	due := now - 300
	jobs := []mirrorjob.Job{
		{ID: "team", RepositoryID: "team-repo", LocalBranch: "main", Enabled: true, NextDue: due, Status: "git_tls_failed", PeerRef: secret},
		{ID: "personal", RepositoryID: "personal-repo", LocalBranch: "main", Enabled: true, NextDue: due + 1, Status: "synced"},
		{ID: "active", RepositoryID: "active-repo", LocalBranch: "main", Enabled: true, NextDue: due + 2, Status: "synced"},
		{ID: "leased", RepositoryID: "team-repo", LocalBranch: "release", Enabled: true, NextDue: due + 3, LeaseUntil: now + 3600, LeaseToken: secret, Status: "pending"},
		{ID: "disabled", RepositoryID: "team-repo", LocalBranch: "old", NextDue: due + 4, Status: "synced"},
	}
	if err := orm.Create(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	type wireJob struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Due   int64  `json:"time_unix"`
		Scope string `json:"mirror_pause_scope"`
	}
	type wireQueue struct {
		Jobs           []wireJob `json:"jobs"`
		InstancePaused bool      `json:"scheduling_paused"`
	}
	want := []wireJob{
		{"team", "git_tls_failed", due, "team"},
		{"personal", "synced", due + 1, "repository"},
		{"active", "synced", due + 2, ""},
		{"leased", "running", due + 3, "team"},
		{"disabled", "disabled", due + 4, ""},
	}
	check := func(filter string, paused bool, expected []wireJob) {
		t.Helper()
		rec := e.request(http.MethodGet, endpoint+filter, admin, nil)
		assertError(t, rec, http.StatusOK, "")
		body := rec.Body.String()
		result := decodeJSONBody[wireQueue](t, rec)
		if result.InstancePaused != paused || !slices.Equal(result.Jobs, expected) {
			t.Fatalf("expected pause %t and rows %+v, got %s", paused, expected, body)
		}
		for _, private := range []string{secret, "internal-team-repo", "internal-personal-repo"} {
			if strings.Contains(body, private) {
				t.Fatalf("mirror queue exposed private field: %s", body)
			}
		}
	}
	check("", false, want)
	check("&q=team-repo&state=running", false, want[3:4])
	check("&q=personal-repo&state=synced", false, want[1:2])

	current := configurationResponse(t, e.request(http.MethodGet, configurationEndpoint, admin, nil))
	current = configurationResponse(t, e.request(http.MethodPatch, configurationEndpoint, admin,
		configurationPatch(current.Revision, map[string]any{instanceconfig.ManagedMirrorsEnabledKey: false})))
	check("", true, want)
	configurationResponse(t, e.request(http.MethodPatch, configurationEndpoint, admin,
		configurationPatch(current.Revision, map[string]any{instanceconfig.ManagedMirrorsEnabledKey: true})))

	exec("UPDATE teams SET pause_managed_mirrors = FALSE WHERE id = 'studio'")
	want[0].Scope, want[3].Scope = "repository", "repository"
	check("", false, want)
	exec("UPDATE repositories SET pause_managed_mirrors = FALSE WHERE id = 'team-repo'")
	want[0].Scope, want[3].Scope = "", ""
	check("", false, want)
	var stored []mirrorjob.Job
	if err := orm.Order("next_due").Find(&stored).Error; err != nil || !slices.Equal(stored, jobs) {
		t.Fatalf("inspect changed a stored record: %+v (%v)", stored, err)
	}
}
