package mirrorjob

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"gorm.io/gorm"
)

func TestScopedPauseDoesNotBlockUnrelatedDueMirror(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "mirror.db"))
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE teams (id TEXT PRIMARY KEY, pause_managed_mirrors BOOLEAN NOT NULL)")
	exec("CREATE TABLE projects (id TEXT PRIMARY KEY, team_id TEXT)")
	exec("CREATE TABLE repositories (id TEXT PRIMARY KEY, project_id TEXT, pause_managed_mirrors BOOLEAN NOT NULL DEFAULT FALSE)")
	exec("INSERT INTO teams VALUES ('team-a', FALSE), ('team-b', FALSE)")
	exec("INSERT INTO projects VALUES ('project-a', 'team-a'), ('project-b', 'team-b')")
	exec("INSERT INTO repositories (id, project_id) VALUES ('repo-a', 'project-a'), ('repo-b', 'project-b'), ('personal', NULL)")
	now := time.Unix(1000, 0)
	add := func(repository string, due time.Time) Job {
		t.Helper()
		j, err := Create(t.Context(), db, Job{RepositoryID: repository, LocalBranch: "main",
			PeerRef: "trusted", PeerBranch: "main", Direction: mirrorpolicy.Push,
			IntervalSeconds: 3600, Enabled: true}, due)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	a := add("repo-a", now.Add(-2*time.Minute))
	b := add("repo-b", now.Add(-time.Minute))
	personal := add("personal", now)
	scopes := []func(*gorm.DB) *gorm.DB{withoutScopedPausedMirrors}
	q := db.WithContext(t.Context())
	var selected Job
	if err := dueMirrors(q, now, scopes).Order("next_due, id").Take(&selected).Error; err != nil || selected.ID != a.ID {
		t.Fatalf("oldest selection = %s, %v", selected.ID, err)
	}
	// A Team owner pauses after the SELECT but before the conditional UPDATE.
	exec("UPDATE teams SET pause_managed_mirrors = TRUE WHERE id = 'team-a'")
	if got, err := acquireDueMirror(q, selected.ID, now, scopes); err != nil || got != nil {
		t.Fatalf("paused between selection and lease: %+v, %v", got, err)
	}
	expect := func(want Job) {
		t.Helper()
		if got, err := claim(t.Context(), db, now, scopes...); err != nil || got == nil || got.ID != want.ID {
			t.Fatalf("claim for %s: %+v, %v", want.RepositoryID, got, err)
		}
	}
	exec("UPDATE repositories SET pause_managed_mirrors = TRUE WHERE id = 'repo-b'")
	expect(personal)
	exec("UPDATE repositories SET pause_managed_mirrors = FALSE WHERE id = 'repo-b'")
	expect(b)
	if got := row(t, db, a.ID); got.NextDue != a.NextDue || got.Status != a.Status || got.LeaseToken != "" {
		t.Fatalf("pause modified checkpoint or lease: %+v", got)
	}
	exec("UPDATE teams SET pause_managed_mirrors = FALSE WHERE id = 'team-a'")
	// Clearing the Team restriction cannot override a repository pause.
	exec("UPDATE repositories SET pause_managed_mirrors = TRUE WHERE id = 'repo-a'")
	if got, err := claim(t.Context(), db, now, scopes...); err != nil || got != nil {
		t.Fatalf("persistently paused repository was claimed: %+v, %v", got, err)
	}
	exec("UPDATE repositories SET pause_managed_mirrors = FALSE WHERE id = 'repo-a'")
	expect(a)
}
