package store

import (
	"testing"

	"github.com/Open-VCS/SourceLab/internal/cijob"
)

func TestSerialApprovalMigrationDoesNotTrustHistoricalRuns(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	orm, err := OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, "ALTER TABLE ci_pool_runs DROP COLUMN serial_approval_policy"); err != nil {
		t.Fatal(err)
	}

	queued := cijob.PoolRun{ID: "queued", State: "queued", Revision: "old"}
	running := cijob.PoolRun{ID: "running", State: "running", Revision: "old", Lease: "existing-lease", LeaseUntil: 42}
	for _, row := range []cijob.PoolRun{queued, running} {
		if err := orm.Omit("SerialApprovalPolicy").Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	for _, original := range []cijob.PoolRun{queued, running} {
		var got cijob.PoolRun
		if err := orm.Where("id=?", original.ID).Take(&got).Error; err != nil {
			t.Fatal(err)
		}
		if got != original {
			t.Fatalf("historical row changed: got %+v, want %+v", got, original)
		}
	}
	checked := cijob.PoolRun{ID: "checked", State: "queued", Revision: "checked", SerialApprovalPolicy: 1}
	if err := orm.Create(&checked).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	var got cijob.PoolRun
	if err := orm.Where("id=?", checked.ID).Take(&got).Error; err != nil {
		t.Fatal(err)
	}
	if got != checked {
		t.Fatalf("verification marker was not preserved: got %+v, want %+v", got, checked)
	}
}
