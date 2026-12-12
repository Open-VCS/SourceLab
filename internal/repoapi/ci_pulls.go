package repoapi

import (
	"context"
	"errors"
	"time"

	"github.com/Open-VCS/VersionLab/internal/cijob"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ciPullPin struct {
	ID             string
	SourceBranchID string
	HeadRevision   string
}

func ciOpenPulls(tx *gorm.DB, row cijob.Runner) *gorm.DB {
	return tx.Table("pull_requests AS p").Where("p.repository_id=? AND p.target_branch_id=? AND p.state='open' AND COALESCE(p.merge_revision,'')=''", row.RepositoryID, row.Branch)
}

func (s *Server) scanCIPull(ctx context.Context, db *gorm.DB, repo *repository, row cijob.Runner, scanLease string) {
	var pin ciPullPin
	next := func(cursor string) error {
		return ciOpenPulls(db, row).Select("p.id,p.source_branch_id,p.head_revision").
			Where("p.id>? AND length(p.source_branch_id)=32 AND length(p.head_revision)=64 AND NOT EXISTS (SELECT 1 FROM ci_runner_jobs j WHERE j.runner_id=? AND j.revision=p.head_revision)", cursor, row.ID).
			Order("p.id").Take(&pin).Error
	}
	err := next(row.PullCursor)
	if errors.Is(err, gorm.ErrRecordNotFound) && row.PullCursor != "" {
		err = next("")
	}
	if err != nil {
		return
	}
	// Only a stored same-repository PR's exact active source pin can enter the
	// queue. Do not use the current branch tip as a replacement.
	verified := false
	if isUUID(pin.ID) && fullMergeHash(pin.SourceBranchID, 32) && fullMergeHash(pin.HeadRevision, 64) {
		verified, _ = s.verifyStatusRevision(ctx, repo, row.ActorID, pin.SourceBranchID, pin.HeadRevision, true)
	}
	_ = db.Transaction(func(tx *gorm.DB) error {
		if _, err := s.ciScope(ctx, tx, row, true); err != nil {
			return err
		}
		now := time.Now().Unix()
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND pull_requests=TRUE AND scan_lease=? AND revoked_at=0 AND expires_at>?", row.ID, scanLease, now).Take(&row).Error; err != nil {
			return err
		}
		if err := tx.Model(&row).Update("pull_cursor", pin.ID).Error; err != nil {
			return err
		}
		if !verified {
			return nil
		}
		var open int64
		if err := ciOpenPulls(tx, row).Where("p.id=? AND p.source_branch_id=? AND p.head_revision=?", pin.ID, pin.SourceBranchID, pin.HeadRevision).Count(&open).Error; err != nil || open != 1 {
			return err
		}
		return enqueueCIPin(tx, row, pin.SourceBranchID, pin.ID, pin.HeadRevision, now)
	})
}
