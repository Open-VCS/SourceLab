package adminapi

import (
	"net/http"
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
