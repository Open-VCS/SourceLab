package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestBackfillPullComparisonVersionsRecordsOnlyValidCurrentPairs(t *testing.T) {
	ctx := t.Context()
	db, err := Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("DROP TABLE pull_comparison_versions")
	exec("DELETE FROM app_schema_version WHERE version='pull-comparison-baseline-v1'")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	insert := func(id, b, h string) {
		t.Helper()
		exec(`INSERT INTO pull_requests (id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at,base_revision,head_revision)
			VALUES (?,'repo','owner','Legacy','','merged','feature','main','old time','old time',?,?)`, id, b, h)
	}
	for i := range 130 {
		insert(fmt.Sprintf("legacy-%03d", i), base, head)
	}
	insert("legacy-invalid", "not-a-pin", head)
	insert("legacy-empty", "", "")
	insert("legacy-same", base, base)
	for range 2 {
		if err := Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	var actual int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pull_comparison_versions
		WHERE version_number=1 AND reason='baseline' AND base_revision=? AND head_revision=? AND recorded_at<>'old time'`, base, head).Scan(&actual); err != nil || actual != 130 {
		t.Fatalf("backfill missed a page, duplicated, or fabricated history: count=%d err=%v", actual, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM pull_comparison_versions").Scan(&actual); err != nil || actual != 130 {
		t.Fatalf("backfill recorded invalid pins: count=%d err=%v", actual, err)
	}
}
