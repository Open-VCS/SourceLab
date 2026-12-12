package main

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
)

func TestOfficialRepositoryUsageWorkerWithScopedLoreAuth(t *testing.T) {
	cli, daemon := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if cli == "" || daemon == "" {
		t.Skip("official stock Lore binaries not supplied")
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	instance := startMirrorInstance(t, cli, daemon)
	repo := instance.create(t, "repository-usage-worker")
	payload := []byte("measured by the automatic instance usage worker")
	revision := instance.seed(t, repo, "fixture.txt", payload)
	db, err := store.Open(t.Context(), "sqlite:"+instance.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Never visit the per-repo Usage endpoint; only the authenticated,
	// repository-scoped automatic worker can supply this private snapshot.
	deadline := time.Now().Add(45 * time.Second)
	for time.Now().Before(deadline) {
		ranking, err := store.ReadRepositoryUsageRanking(t.Context(), db)
		if err != nil {
			t.Fatal(err)
		}
		if len(ranking.TopRepositories) == 1 {
			row := ranking.TopRepositories[0]
			var captured string
			if err := db.QueryRow("SELECT usage_revision FROM repositories WHERE id = ?", repo.ID).Scan(&captured); err != nil {
				t.Fatal(err)
			}
			if ranking.EligibleCount != 1 || ranking.MeasuredCount != 1 || row.ID != repo.ID ||
				row.LogicalBytes != int64(len(payload)) || captured != revision || row.Namespace == "" {
				t.Fatalf("incorrect exact private repository snapshot: %+v, has expected revision: %v", ranking, captured == revision)
			}
			code, payload := instance.owner.request(t, http.MethodGet, "/api/v1/admin/stats", nil)
			var response struct {
				RepositoryUsage store.RepositoryUsageRanking `json:"repository_usage"`
			}
			if code != http.StatusOK || json.Unmarshal(payload, &response) != nil ||
				len(response.RepositoryUsage.TopRepositories) != 1 ||
				response.RepositoryUsage.TopRepositories[0] != row {
				t.Fatalf("administrator API did not publish the measured native row: HTTP %d %s", code, payload)
			}
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("automatic worker did not persist a verified authenticated stock Lore snapshot")
}
