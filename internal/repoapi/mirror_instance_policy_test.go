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
	t.Run("instance", func(t *testing.T) { testMirrorPolicyPause(t, false) })
	t.Run("owning Team", func(t *testing.T) { testMirrorPolicyPause(t, true) })
}

func testMirrorPolicyPause(t *testing.T, team bool) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "config.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	pausedField, reason := "instance_paused", "paused by an instance administrator"
	if team {
		pausedField, reason = "team_paused", "paused by the owning Team"
	}
	enabled := func(value string) {
		t.Helper()
		if team {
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
	enabled("false")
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
	expect("PATCH", mapping, map[string]any{"enabled": false}, 200, `"enabled":false`)
	expect("DELETE", mapping, nil, 204, "")
	expect("DELETE", base+"/peers/"+peer.ID, nil, 204, "")
	enabled("true")
	expect("GET", base, nil, 200, `"`+pausedField+`":false`)
	expect("POST", base+"/peers", peerData, 201, "")
}
