package mirrorjob

import (
	"context"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
)

// Run drains due work on a polling interval until SourceLab shuts down. It
// waits between database errors so a disconnected database cannot spin it.
func (r Runner) Run(ctx context.Context, onDatabaseError func(error)) {
	for ctx.Err() == nil {
		processed, err := r.ProcessDue(ctx)
		if err != nil && ctx.Err() == nil && onDatabaseError != nil {
			onDatabaseError(err)
		}
		if processed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
		case <-r.Wake:
		case <-time.After(15 * time.Second):
		}
	}
}

// NotifyNativePush nudges the ordinary scheduler for an already due outbound
// mapping only. A hook never overrides a configured interval, a retry
// deadline, a lease or a pause, and never opens a session or transfers data.
func (r Runner) NotifyNativePush(ctx context.Context, nativeID, branchID string) {
	if r.Wake == nil || r.DB == nil || r.Open == nil || (r.Paused != nil && r.Paused()) {
		return
	}
	db := r.DB.WithContext(ctx)
	repos := db.Table("repositories").Select("id").Where("lore_repository_id = ? AND archived = ? AND provisioning_state = ?", nativeID, false, "active")
	q := dueMirrors(db.Model(&Job{}), r.now(), nil).
		Where("repository_id IN (?) AND local_branch = ? AND direction IN ?", repos, branchID, []mirrorpolicy.Direction{mirrorpolicy.Push, mirrorpolicy.TwoWay})
	if r.RespectScopedPause {
		q = q.Scopes(withoutScopedPausedMirrors)
	}
	var match []string
	if err := q.Limit(1).Pluck("id", &match).Error; err != nil || len(match) == 0 {
		return
	}
	select {
	case r.Wake <- struct{}{}:
	default:
	}
}
