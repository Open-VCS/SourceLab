package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestRepositoryUsageRankingPersistsAndSorts(t *testing.T) {
	url := "sqlite:" + filepath.Join(t.TempDir(), "usage.db")
	db, err := Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	seed := func(i int, state string, bytes any, observed time.Time, archived bool) {
		t.Helper()
		id := fmt.Sprintf("repo-%02d", i)
		if _, err := db.Exec(`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility,
			lore_remote_name, provisioning_state, created_at, archived, usage_logical_bytes, usage_observed_at)
			VALUES (?, 'project', ?, 'owner', ?, 'private', ?, ?, '', ?, ?, ?)`,
			id, id, id, "owner/"+id, state, archived, bytes, observed.UnixMilli()); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 12; i++ {
		seed(i, "active", int64(i/2), now.Add(-time.Minute), i == 10)
	}
	seed(12, "active", 999, now.Add(-25*time.Hour), false)
	seed(13, "active", nil, time.Time{}, false)
	seed(14, "failed", 999, now.Add(-time.Minute), false)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ranking, err := readRepositoryUsageRankingAt(t.Context(), db, now)
	if err != nil {
		t.Fatal(err)
	}
	if ranking.EligibleCount != 14 || ranking.MeasuredCount != 12 || ranking.StaleCount != 1 ||
		len(ranking.TopRepositories) != 10 || ranking.TopRepositories[0].ID != "repo-10" ||
		ranking.TopRepositories[1].ID != "repo-11" || !ranking.TopRepositories[0].Archived ||
		ranking.TopRepositories[9].ID != "repo-03" ||
		ranking.TopRepositories[0].MeasuredAt != "2026-12-10T07:59:00Z" {
		t.Fatalf("wrong ranking: %+v", ranking)
	}
	if _, err := db.Exec("DELETE FROM repositories"); err != nil {
		t.Fatal(err)
	}
	ranking, err = readRepositoryUsageRankingAt(t.Context(), db, now)
	if err != nil || ranking.EligibleCount != 0 || ranking.MeasuredCount != 0 || ranking.StaleCount != 0 ||
		ranking.TopRepositories == nil || len(ranking.TopRepositories) != 0 {
		t.Fatalf("wrong empty ranking: %+v %v", ranking, err)
	}
}
