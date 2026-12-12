package pullversion_test

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/pullversion"
	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
)

func TestComparisonCapCountsUnrecordedLegacyBaselineAndLeavesItIntact(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "legacy-cap.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	base, head, next := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	const now = "2026-12-11T00:00:00Z"
	if _, err := db.ExecContext(ctx, `INSERT INTO pull_requests (id, repository_id, author_id, title, description, state, source_branch, target_branch, created_at, updated_at, base_revision, head_revision)
		VALUES ('legacy','repo','owner','Example','','open','feature','main',?,?,?,?)`, now, now, base, head); err != nil {
		t.Fatal(err)
	}
	advance := func(candidate string, cap int64) error {
		return orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("UPDATE pull_requests SET head_revision=? WHERE id='legacy'", candidate).Error; err != nil {
				return err
			}
			return pullversion.Advance(tx, "legacy", base, head, candidate, pullversion.SourceUpdated, now, cap)
		})
	}
	var rejection *pullversion.LimitError
	if err := advance(next, 1); !errors.As(err, &rejection) || rejection.Limit != 1 {
		t.Fatalf("unrecorded baseline should use one slot; got %v", err)
	}
	var initial string
	if err := db.QueryRowContext(ctx, "SELECT head_revision FROM pull_requests WHERE id='legacy'").Scan(&initial); err != nil || initial != head {
		t.Fatalf("denied write committed a new pin: %q, %v", initial, err)
	}
	if err := advance(head, 1); err != nil {
		t.Fatalf("same-pin operation at cap: %v", err)
	}
	if err := advance(next, 2); err != nil {
		t.Fatalf("raised live cap should permit refresh: %v", err)
	}
	var versions []pullversion.Version
	if err := orm.Where("pull_id = ?", "legacy").Order("version_number").Find(&versions).Error; err != nil ||
		len(versions) != 2 || versions[0].Head != head || versions[0].Reason != pullversion.Baseline || versions[1].Head != next {
		t.Fatalf("unexpected versions: %+v, %v", versions, err)
	}
}
