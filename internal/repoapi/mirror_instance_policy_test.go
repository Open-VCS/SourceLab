package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
)

func TestInstancePauseBlocksMirrorMutationAndDispatchButKeepsRecovery(t *testing.T) {
	t.Run("instance", func(t *testing.T) { testMirrorPolicyPause(t, "instance") })
	t.Run("owning Team", func(t *testing.T) { testMirrorPolicyPause(t, "team") })
	t.Run("repository", func(t *testing.T) { testMirrorPolicyPause(t, "repository") })
}

func testMirrorPolicyPause(t *testing.T, scope string) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "config.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	pausedField, reason := "instance_paused", "paused by an instance administrator"
	if scope == "team" {
		pausedField, reason = "team_paused", "paused by the owning Team"
	}
	if scope == "repository" {
		pausedField, reason = "repository_paused", "paused for this repository"
	}
	enabled := func(value string) {
		t.Helper()
		if scope == "team" {
			if _, err := db.Exec("UPDATE teams SET pause_managed_mirrors = ? WHERE id = ?", value == "false", seed.TeamNamespaceID); err != nil {
				t.Fatal(err)
			}
			return
		}
		if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.ManagedMirrorsEnabledKey: json.RawMessage(value)}); err != nil {
			t.Fatal(err)
		}
	}
	var worker mirrorjob.Runner
	mux := http.NewServeMux()
	server := RegisterWithOptions(mux, db, testUserID, nil, Options{
		MirrorWorkspace: t.TempDir(), MirrorSecretKey: []byte("fixture key"),
		Configuration: cfg, SetMirrorRunner: func(r mirrorjob.Runner) { worker = r },
	})
	base := "/api/v1/repos/" + repo + "/mirrors"
	expect := func(verb, path string, body any, status int, detail string) string {
		t.Helper()
		rec := request(t, mux, verb, path, seed.OwnerID, body)
		if rec.Code != status || !strings.Contains(rec.Body.String(), detail) {
			t.Fatalf("%s %s = %d %s; expected %d %q", verb, path, rec.Code, rec.Body, status, detail)
		}
		return rec.Body.String()
	}
	peerData := map[string]any{"kind": "git", "label": "Approved Git", "url": "https://git.example.test/test/project.git"}
	peerRes := expect("POST", base+"/peers", peerData, 201, "")
	var advertised mirrorPeerView
	if err := json.Unmarshal([]byte(peerRes), &advertised); err != nil {
		t.Fatal(err)
	}
	peer, ok := server.mirrorPeer(t.Context(), repo, advertised.ID)
	if !ok {
		t.Fatal("peer not available")
	}
	peer, ok = mapMirrorBranch(peer, "main")
	if !ok {
		t.Fatal("peer branch not available")
	}
	job, err := mirrorjob.Create(t.Context(), worker.DB, mirrorjob.Job{
		RepositoryID: repo, Actor: seed.OwnerID, LocalBranch: strings.Repeat("a", 32), PeerRef: peer.ID, PeerBranch: "main",
		PeerKey: mirrorPeerKey(peer), Direction: mirrorpolicy.Pull, IntervalSeconds: 60, Enabled: true,
	}, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	mapping := base + "/" + job.ID
	if scope == "repository" {
		expect("PUT", base+"/policy", map[string]string{"policy": "paused"}, 204, "")
		expect("PUT", base+"/policy", map[string]string{"policy": "paused"}, 204, "")
	} else {
		enabled("false")
	}
	payload := expect("GET", base, nil, 200, `"`+pausedField+`":true`)
	if !strings.Contains(payload, job.ID) || !strings.Contains(payload, peer.ID) {
		t.Fatal("paused listing hid stored recovery controls")
	}
	for _, route := range []string{base, base + "/peers", mapping + "/run"} {
		expect("POST", route, map[string]any{}, 403, reason)
	}
	expect("PATCH", mapping, map[string]any{"enabled": true}, 403, reason)
	if _, _, err := worker.Open(t.Context(), job); err == nil || !strings.Contains(err.Error(), reason) {
		t.Fatalf("worker opened a paused repository: %v", err)
	}
	if processed, err := worker.ProcessDue(t.Context()); processed || err != nil {
		t.Fatalf("paused worker dispatched: %v %v", processed, err)
	}
	var preserved mirrorjob.Job
	if err := worker.DB.First(&preserved, "id=?", job.ID).Error; err != nil || preserved != job {
		t.Fatalf("paused dispatch changed saved job: %+v (%v)", preserved, err)
	}
	if scope == "repository" {
		// A reset removes only this restriction. It cannot bypass either parent.
		for _, parent := range []struct {
			field, reason string
			pause         func(bool)
		}{
			{"team_paused", "paused by the owning Team", func(paused bool) {
				if _, err := db.Exec("UPDATE teams SET pause_managed_mirrors = ? WHERE id = ?", paused, seed.TeamNamespaceID); err != nil {
					t.Fatal(err)
				}
			}},
			{"instance_paused", "paused by an instance administrator", func(paused bool) {
				enabled(map[bool]string{true: "false", false: "true"}[paused])
			}},
		} {
			parent.pause(true)
			expect("PUT", base+"/policy", map[string]string{"policy": "inherit"}, 204, "")
			expect("GET", base, nil, 200, `"`+parent.field+`":true`)
			expect("GET", base, nil, 200, `"repository_paused":false`)
			expect("POST", mapping+"/run", nil, 403, parent.reason)
			parent.pause(false)
			expect("PUT", base+"/policy", map[string]string{"policy": "paused"}, 204, "")
		}
		expect("PUT", base+"/policy", map[string]string{"policy": "inherit"}, 204, "")
		if err := worker.DB.First(&preserved, "id=?", job.ID).Error; err != nil || preserved != job {
			t.Fatalf("reset changed mapping, lease or recovery state: %+v (%v)", preserved, err)
		}
		expect("POST", mapping+"/run", nil, 202, "")
		expect("PUT", base+"/policy", map[string]string{"policy": "enabled"}, 422, "choose inherit or paused")
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM repository_audit_events WHERE repository_id = ? AND action = 'pause_managed_mirrors'", repo).Scan(&count); err != nil || count != 3 {
			t.Fatalf("expected 3 audited changes but no repeat events for a no-op: %d, %v", count, err)
		}
		expect("PUT", base+"/policy", map[string]string{"policy": "paused"}, 204, "")
	}
	expect("PATCH", mapping, map[string]any{"enabled": false}, 200, `"enabled":false`)
	expect("DELETE", mapping, nil, 204, "")
	expect("DELETE", base+"/peers/"+peer.ID, nil, 204, "")
	if scope == "repository" {
		expect("PUT", base+"/policy", map[string]string{"policy": "inherit"}, 204, "")
	} else {
		enabled("true")
	}
	expect("GET", base, nil, 200, `"`+pausedField+`":false`)
	expect("POST", base+"/peers", peerData, 201, "")
}

func TestRepositoryMirrorPolicyRestrictsChangesAndHonorsDeployment(t *testing.T) {
	t.Setenv("SOURCELAB_MANAGED_MIRRORS_ENABLED", "false")
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "public")
	configPath := filepath.Join(t.TempDir(), "sourcelab.toml")
	cfg, err := instanceconfig.Open(configPath, instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v1/repos/" + repo + "/mirrors"
	handler := func(cfg *instanceconfig.Manager) *http.ServeMux {
		mux := http.NewServeMux()
		RegisterWithOptions(mux, db, testUserID, nil, Options{
			MirrorWorkspace: t.TempDir(), MirrorSecretKey: []byte("fixture key"), Configuration: cfg,
		})
		return mux
	}
	mux := handler(cfg)
	check := func(method, suffix, actor, choice string, want int, content string) {
		t.Helper()
		var body any
		if choice != "" {
			body = map[string]string{"policy": choice}
		}
		got := request(t, mux, method, base+suffix, actor, body)
		if got.Code != want || !strings.Contains(got.Body.String(), content) {
			t.Fatalf("%s %s: got %d %s, want %d containing %q", method, suffix, got.Code, got.Body, want, content)
		}
	}
	check("PUT", "/policy", seed.OutsiderID, "paused", 403, "")
	check("GET", "", seed.OwnerID, "", 200, `"repository_paused":false`)
	check("PUT", "/policy", seed.OwnerID, "paused", 204, "")
	check("PUT", "/policy", seed.OwnerID, "inherit", 204, "")
	check("GET", "", seed.OwnerID, "", 200, `"instance_paused":true`)
	check("POST", "/peers", seed.OwnerID, "", 403, "paused by an instance administrator")

	if _, err := db.Exec("UPDATE repositories SET archived = TRUE WHERE id = ?", repo); err != nil {
		t.Fatal(err)
	}
	check("GET", "", seed.OwnerID, "", 200, `"can_change_policy":false`)
	check("PUT", "/policy", seed.OwnerID, "paused", 409, "archived repository")
	if _, err := db.Exec("UPDATE repositories SET archived = FALSE WHERE id = ?", repo); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SOURCELAB_READ_ONLY", "true")
	readOnly, err := instanceconfig.Open(configPath, instanceconfig.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	mux = handler(readOnly)
	check("GET", "", seed.OwnerID, "", 200, `"can_change_policy":false`)
	check("PUT", "/policy", seed.OwnerID, "paused", 403, "read-only mode")
	check("GET", "", seed.OwnerID, "", 200, `"repository_paused":false`)
}
