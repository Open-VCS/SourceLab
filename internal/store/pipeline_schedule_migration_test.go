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
	if _, err := db.ExecContext(ctx, "ALTER TABLE ci_pipeline_schedules DROP COLUMN cache_enabled"); err != nil {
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
	var parallel, cache bool
	var interval, next, until int
	var lease string
	if err := db.QueryRowContext(ctx, "SELECT parallel, cache_enabled, interval_minutes, next_at, lease, lease_until FROM ci_pipeline_schedules WHERE repository_id='repo'").
		Scan(&parallel, &cache, &interval, &next, &lease, &until); err != nil {
		t.Fatal(err)
	}
	if parallel || cache || interval != 15 || next != 100 || lease != "active-lease" || until != 200 {
		t.Fatal("migration changed an existing serial schedule or lease")
	}
	// Upgrade the previous parallel-capable schema without granting cache access.
	if _, err := db.ExecContext(ctx, "ALTER TABLE ci_pipeline_schedules DROP COLUMN cache_enabled"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE ci_pipeline_schedules SET parallel=true WHERE repository_id='repo'"); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT parallel, cache_enabled, lease, lease_until FROM ci_pipeline_schedules WHERE repository_id='repo'").
		Scan(&parallel, &cache, &lease, &until); err != nil {
		t.Fatal(err)
	}
	if !parallel || cache || lease != "active-lease" || until != 200 {
		t.Fatal("migration changed an existing parallel schedule, cache opt-in, or lease")
	}
}
