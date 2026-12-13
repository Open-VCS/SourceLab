package mirrorjob

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
)

// TestTearMirrorQueueHost runs only when launched by the model test. Each
// process owns a fresh SQLite database and exposes only scheduling operations.
func TestTearMirrorQueueHost(t *testing.T) {
	if os.Getenv("SOURCELAB_TEAR_MIRROR_HOST") != "1" {
		t.Skip("driven by tools/tear")
	}
	type snapshot struct {
		Leased bool `json:"leased"`
		Due    bool `json:"due"`
	}
	type response struct {
		Changed  []bool   `json:"changed"`
		Snapshot snapshot `json:"snapshot"`
	}
	ctx := t.Context()
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	job := add(t, db, now, mirrorpolicy.Push, false)
	enc := json.NewEncoder(os.Stdout)
	observe := func() snapshot {
		j := row(t, db, job.ID)
		return snapshot{Leased: j.LeaseUntil > now.Unix(), Due: j.NextDue <= now.Unix()}
	}
	if err := enc.Encode(observe()); err != nil {
		t.Fatal(err)
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var actions []string
		if err := json.Unmarshal(in.Bytes(), &actions); err != nil {
			t.Fatal(err)
		}
		if len(actions) == 0 || len(actions) > 2 {
			t.Fatal("expected one or two actions")
		}
		before := row(t, db, job.ID)
		changed, errs := make([]bool, len(actions)), make([]error, len(actions))
		var wg sync.WaitGroup
		for i, action := range actions {
			wg.Go(func() {
				switch action {
				case "inspect":
					return
				case "claim":
					locked, err := claim(ctx, db, now)
					changed[i], errs[i] = locked != nil, err
				case "finish":
					if before.LeaseToken == "" {
						return
					}
					err := finish(ctx, db, before, checkpoint{status: "synced"}, now, false)
					changed[i] = err == nil
					if !errors.Is(err, ErrLeaseLost) {
						errs[i] = err
					}
				case "schedule":
					changed[i], errs[i] = ScheduleNow(ctx, db, job.RepositoryID, job.ID, now)
				default:
					errs[i] = errors.New("unknown mirror job action")
				}
			})
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := enc.Encode(response{Changed: changed, Snapshot: observe()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := in.Err(); err != nil {
		t.Fatal(err)
	}
}
