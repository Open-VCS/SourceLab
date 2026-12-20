package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const ciArtifactUploadGrace = 5 * 60
const ciArtifactDeleteRetry = 60

type dagArtifactScope func(*gorm.DB, int64) (cijob.PoolRun, error)

// Publish only a named DAG attempt's artifact, without moving any legacy
// output. Durably reserve and bound staging first, transfer without DB locks,
// then recheck scope and link the exact-object receipt atomically.
func (s *Server) publishDAGArtifact(ctx context.Context, db *gorm.DB, body []byte, scope dagArtifactScope) error {
	if len(body) == 0 || int64(len(body)) > dagOutputLimit("artifact") {
		return &apiError{http.StatusRequestEntityTooLarge, "invalid job artifact size"}
	}
	sum := sha256.Sum256(body)
	digest, size := hex.EncodeToString(sum[:]), int64(len(body))
	store := s.ciArtifactS3
	var reservation cijob.ArtifactObject
	err := db.Transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		job, err := scope(tx, now)
		if err != nil {
			return err
		}
		same, err := matchesCIArtifactOutput(tx, job, digest)
		if same || err != nil {
			return err
		}
		if err := requireCIArtifactCapacity(tx, job.RepositoryID, size, now, true); err != nil {
			return err
		}
		reservation = cijob.ArtifactObject{
			ID: uuid.NewString(), Scope: store.Scope(), RepositoryID: job.RepositoryID, JobID: job.ID,
			Lease: job.Lease, SizeBytes: size, KeepUntil: now + ciArtifactUploadGrace, State: "pending",
		}
		return tx.Create(&reservation).Error
	})
	if err != nil || reservation.ID == "" {
		return err
	}
	if err := store.PublishBytes(ctx, reservation.ID, body); err != nil {
		// Even an error may follow an acknowledged S3 write. Only the receipt
		// reaper removes it, after this bounded transfer can no longer run.
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		job, err := scope(tx, now)
		if err != nil {
			return err
		}
		if job.ID != reservation.JobID || job.RepositoryID != reservation.RepositoryID || job.Lease != reservation.Lease {
			return errStatusScope
		}
		same, err := matchesCIArtifactOutput(tx, job, digest)
		if same || err != nil {
			return err
		}
		if err := requireCIArtifactCapacity(tx, job.RepositoryID, size, now, false); err != nil {
			return err
		}
		updated := tx.Model(&cijob.ArtifactObject{}).
			Where("id=? AND repository_id=? AND scope=? AND state='pending' AND keep_until>?", reservation.ID, job.RepositoryID, store.Scope(), now).
			Updates(map[string]any{"state": "attached", "keep_until": now})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return &apiError{http.StatusConflict, "job artifact publication is no longer available"}
		}
		return tx.Create(&cijob.Output{JobID: job.ID, Kind: "artifact", RepositoryID: job.RepositoryID,
			Lease: job.Lease, SizeBytes: size, Digest: digest, ExpiresAt: now + ciOutputTTL,
			ObjectID: reservation.ID, StorageScope: reservation.Scope, Content: []byte{},
		}).Error
	})
}

func matchesCIArtifactOutput(tx *gorm.DB, job cijob.PoolRun, digest string) (bool, error) {
	var old cijob.Output
	err := tx.Select("digest,repository_id,lease").Where("job_id=? AND kind='artifact'", job.ID).Take(&old).Error
	if err == nil {
		if old.RepositoryID == job.RepositoryID && old.Lease == job.Lease && old.Digest == digest {
			return true, nil
		}
		return false, &apiError{http.StatusConflict, "this lease already published different output"}
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return false, err
}

func requireCIArtifactCapacity(tx *gorm.DB, repository string, added, now int64, staging bool) error {
	var used int64
	if err := tx.Model(&cijob.Output{}).Where("repository_id=? AND expires_at>?", repository, now).
		Select("COALESCE(SUM(size_bytes),0)").Scan(&used).Error; err != nil {
		return err
	}
	if staging {
		var reserved int64
		// Receipt-only bytes include failed or ambiguous uploads until cleanup,
		// preventing retries against an unavailable store growing unbounded.
		if err := tx.Model(&cijob.ArtifactObject{}).Where("repository_id=? AND state<>'attached'", repository).
			Select("COALESCE(SUM(size_bytes),0)").Scan(&reserved).Error; err != nil {
			return err
		}
		used += reserved
	}
	if used+added > ciOutputRepositoryQuota {
		return &apiError{http.StatusRequestEntityTooLarge, "repository job output quota reached"}
	}
	return nil
}

func (s *Server) readDAGArtifact(ctx context.Context, output *cijob.Output) error {
	if output.Kind != "artifact" || s.ciArtifactS3 == nil || output.StorageScope != s.ciArtifactS3.Scope() {
		return errors.New("job artifact storage is unavailable")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	raw, err := s.ciArtifactS3.ReadVerifiedBytes(ctx, output.ObjectID, output.SizeBytes, dagOutputLimit("artifact"), output.Digest)
	if err == nil {
		output.Content = raw
	}
	return err
}

func (s *Server) authorizeDownloadedDAGArtifact(ctx context.Context, db *gorm.DB, out cijob.Output, job cijob.PoolRun, run, name string) bool {
	now := time.Now().Unix()
	var worker cijob.SharedPoolRunner
	if err := db.Where("id=? AND revoked_at=0 AND expires_at>?", job.RunnerID, now).Take(&worker).Error; err != nil {
		return false
	}
	if _, _, err := s.ciSharedRunScope(ctx, db, worker, job, "", false); err != nil {
		return false
	}
	var count int64
	return db.Model(&cijob.Output{}).
		Where("job_id=? AND lease=? AND kind='artifact' AND repository_id=? AND object_id=? AND expires_at>?",
			job.ID, job.Lease, out.RepositoryID, out.ObjectID, now).
		Where(`EXISTS (SELECT 1 FROM ci_pool_runs j JOIN ci_pool_runs p ON p.id=j.dag_parent JOIN ci_shared_pool_runners r ON r.id=j.runner_id
			WHERE j.id=ci_job_outputs.job_id AND j.repository_id=ci_job_outputs.repository_id
			AND j.lease=ci_job_outputs.lease AND j.finished>0 AND j.state IN ('success','failure')
			AND j.dag_role='job' AND j.dag_parent=? AND j.dag_job=? AND p.repository_id=j.repository_id AND p.dag_role=?
 AND r.revoked_at=0 AND r.expires_at>?)`, run, name, ciDAGRoot, now).
		Count(&count).Error == nil && count == 1
}

func (s *Server) retireDAGArtifacts(ctx context.Context, db *gorm.DB, now int64) {
	store := s.ciArtifactS3
	if store == nil {
		return
	}
	// Never enumerate bucket names or infer ownership from an object key.
	// Both the pending-versus-attached check and cleanup claim are on the
	// database receipt; an upload cannot attach a receipt being deleted.
	orphaned := func(q *gorm.DB) *gorm.DB {
		return q.Where("scope=? AND keep_until<=?", store.Scope(), now).
			Where("NOT EXISTS (SELECT 1 FROM ci_job_outputs o WHERE o.object_id=ci_artifact_objects.id)")
	}
	var ids []string
	if err := orphaned(db.Model(&cijob.ArtifactObject{})).Order("keep_until,id").Limit(32).Pluck("id", &ids).Error; err != nil {
		return
	}
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		claim := orphaned(db.Model(&cijob.ArtifactObject{})).Where("id=?", id).
			Updates(map[string]any{"state": "deleting", "keep_until": now + ciArtifactDeleteRetry})
		if claim.Error != nil || claim.RowsAffected != 1 {
			continue
		}
		transfer, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := store.Delete(transfer, id)
		cancel()
		if err == nil {
			_ = db.Where("id=? AND scope=? AND state='deleting'", id, store.Scope()).Delete(&cijob.ArtifactObject{}).Error
		}
	}
}
