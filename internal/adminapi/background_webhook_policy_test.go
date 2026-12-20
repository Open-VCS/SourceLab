package adminapi

import (
	"net/http"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestBackgroundWebhookQueueShowsLivePolicy(t *testing.T) {
	const url = "/api/v1/admin/background-jobs?queue="
	for _, override := range []bool{false, true} {
		name := "live-setting"
		var env map[string]string
		if override {
			name, env = "environment-override", map[string]string{"SOURCELAB_WEBHOOK_DELIVERY_ENABLED": "false"}
		}
		t.Run(name, func(t *testing.T) {
			e, _ := configurationFixture(t, env)
			admin := e.register("administrator", "admin@example.test", "fixture-long-password")
			orm, err := store.OpenGORMFromDB(e.db)
			if err != nil {
				t.Fatal(err)
			}
			stamp := time.Now().Add(-time.Hour).Unix()
			if err := orm.Create(&repositoryhook.Delivery{ID: "waiting", EndpointID: "fixture", Event: "ping", State: "queued", CreatedAt: stamp}).Error; err != nil {
				t.Fatal(err)
			}
			check := func(paused bool) {
				t.Helper()
				view := decodeJSONBody[backgroundQueue](t, e.request(http.MethodGet, url+"webhooks", admin, nil))
				if view.SchedulingPaused != paused || len(view.Jobs) != 1 || view.Jobs[0].State != "queued" || view.Jobs[0].ObservedUnix != stamp {
					t.Fatalf("unexpected webhook queue status: %+v", view)
				}
				other := decodeJSONBody[backgroundQueue](t, e.request(http.MethodGet, url+"mirrors", admin, nil))
				if other.SchedulingPaused {
					t.Fatal("delivery pause unexpectedly applies to mirrors")
				}
			}
			check(override)
			if override {
				current := configurationResponse(t, e.request(http.MethodGet, configurationEndpoint, admin, nil))
				response := e.request(http.MethodPatch, configurationEndpoint, admin,
					configurationPatch(current.Revision, map[string]any{instanceconfig.WebhookDeliveryEnabledKey: true}))
				if response.Code < 400 || response.Code >= 500 {
					t.Fatalf("environment lock not enforced: %d %s", response.Code, response.Body)
				}
				check(true)
				return
			}
			for _, enable := range []bool{false, true} {
				current := configurationResponse(t, e.request(http.MethodGet, configurationEndpoint, admin, nil))
				configurationResponse(t, e.request(http.MethodPatch, configurationEndpoint, admin,
					configurationPatch(current.Revision, map[string]any{instanceconfig.WebhookDeliveryEnabledKey: enable})))
				check(!enable)
			}
		})
	}
}
