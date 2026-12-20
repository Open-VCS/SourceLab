package mirrorjob

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
)

func TestNativePushOnlyWakesDueOutboundMappingAndDoesNotTransfer(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "mirror.db"))
	ctx := t.Context()
	native, branch := strings.Repeat("a", 32), strings.Repeat("b", 32)
	exec := func(raw string, args ...any) {
		t.Helper()
		if err := db.Exec(raw, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE teams (id TEXT PRIMARY KEY, pause_managed_mirrors BOOLEAN NOT NULL)")
	exec("CREATE TABLE projects (id TEXT PRIMARY KEY, team_id TEXT)")
	exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, project_id TEXT, lore_repository_id TEXT, archived BOOLEAN, provisioning_state TEXT, pause_managed_mirrors BOOLEAN)")
	exec("INSERT INTO teams VALUES ('t',FALSE); INSERT INTO projects VALUES ('p','t')")
	exec("INSERT INTO repositories VALUES ('r','p',?,FALSE,'active',FALSE)", native)
	now := time.Unix(12000, 0)
	job, err := Create(ctx, db, Job{RepositoryID: "r", LocalBranch: branch, Actor: "operator", PeerRef: "trusted", PeerBranch: "main", Direction: mirrorpolicy.Push, IntervalSeconds: 7200, Enabled: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	wake := make(chan struct{}, 1)
	paused := false
	opens := 0
	local, peer := &endpoint{tip: snap("authoritative", "content")}, &endpoint{}
	r := Runner{DB: db, Wake: wake, RespectScopedPause: true, Paused: func() bool { return paused }, clock: func() time.Time { return now },
		Open: func(_ context.Context, j Job) (Session, func(), error) {
			opens++
			if j.Actor != "operator" || j.PeerRef != "trusted" || j.LocalBranch != branch {
				t.Errorf("wrong mapping: %+v", j)
			}
			return Session{Local: local, Peer: peer}, func() {}, nil
		}}
	hint := func(n, b string, want bool) {
		t.Helper()
		before := row(t, db, job.ID)
		r.NotifyNativePush(ctx, n, b)
		if got := row(t, db, job.ID); got != before {
			t.Fatalf("hint mutated schedule/checkpoint: before=%+v after=%+v", before, got)
		}
		select {
		case <-wake:
			if !want {
				t.Fatal("ineligible job woke scheduler")
			}
		default:
			if want {
				t.Fatal("eligible job did not wake scheduler")
			}
		}
	}
	hint(strings.Repeat("f", 32), branch, false)
	hint(native, strings.Repeat("e", 32), false)
	paused = true
	hint(native, branch, false)
	paused = false
	for _, c := range []struct{ name, on, off string }{
		{"repository pause", "UPDATE repositories SET pause_managed_mirrors=TRUE", "UPDATE repositories SET pause_managed_mirrors=FALSE"},
		{"team pause", "UPDATE teams SET pause_managed_mirrors=TRUE", "UPDATE teams SET pause_managed_mirrors=FALSE"},
		{"inactive", "UPDATE repositories SET provisioning_state='failed'", "UPDATE repositories SET provisioning_state='active'"},
		{"archived", "UPDATE repositories SET archived=TRUE", "UPDATE repositories SET archived=FALSE"},
		{"disabled", "UPDATE repository_mirror_jobs SET enabled=FALSE", "UPDATE repository_mirror_jobs SET enabled=TRUE"},
		{"pull only", "UPDATE repository_mirror_jobs SET direction='pull'", "UPDATE repository_mirror_jobs SET direction='push'"},
		{"lease", "UPDATE repository_mirror_jobs SET lease_until=12345, lease_token='owned'", "UPDATE repository_mirror_jobs SET lease_until=0, lease_token=''"},
		{"backoff", "UPDATE repository_mirror_jobs SET failures=2,next_due=12100", "UPDATE repository_mirror_jobs SET failures=0,next_due=12000"},
	} {
		t.Run(c.name, func(t *testing.T) { exec(c.on); defer exec(c.off); hint(native, branch, false) })
	}
	exec("UPDATE repository_mirror_jobs SET direction='two_way'")
	hint(native, branch, true)
	exec("UPDATE repository_mirror_jobs SET direction='push'")
	for i := 0; i < 10; i++ {
		r.NotifyNativePush(ctx, native, branch)
	}
	if len(wake) != 1 || opens != 0 || peer.writes != 0 {
		t.Fatal("burst started work or stacked wakes")
	}
	<-wake
	run(t, r, true)
	if opens != 1 || peer.writes != 1 || peer.tip == nil || string(peer.tip.Files[0].Data) != "content" {
		t.Fatal("ordinary runner did not verify and transfer current authorized content")
	}
	hint(native, branch, false)
	now = now.Add(time.Hour)
	hint(native, branch, false)
	now = now.Add(time.Hour)
	hint(native, branch, true)
	if got := row(t, db, job.ID); got.NextDue != now.Unix() {
		t.Fatal("operator interval replaced")
	}
}
