package store

import "testing"

func TestPipelineScheduleParallelMigrationPreservesActiveSerialLease(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "ALTER TABLE ci_pipeline_schedules DROP COLUMN parallel"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO ci_pipeline_schedules
		(repository_id,native_id,actor_id,branch,interval_minutes,next_at,lease,lease_until,last_at,last_run,last_result)
		VALUES ('repo','native','actor','branch',15,100,'active-lease',200,90,'run','queued')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var parallel bool
	var interval, next, until int
	var lease string
	if err := db.QueryRowContext(ctx, "SELECT parallel, interval_minutes, next_at, lease, lease_until FROM ci_pipeline_schedules WHERE repository_id='repo'").
		Scan(&parallel, &interval, &next, &lease, &until); err != nil {
		t.Fatal(err)
	}
	if parallel || interval != 15 || next != 100 || lease != "active-lease" || until != 200 {
		t.Fatal("migration changed an existing serial schedule or lease")
	}
}
