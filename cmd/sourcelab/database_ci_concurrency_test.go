package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Runs against the actual disposable database selected by TestDatabaseMatrix.
// Competing transactions use independent connections, not a mocked lock.
func databaseMatrixCIConcurrency(t *testing.T, db *sql.DB, databaseURL, engine string) {
	t.Helper()
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	orm = orm.WithContext(ctx)
	peer, err := store.OpenGORM(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	peerDB, err := peer.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer peerDB.Close()
	peer = peer.WithContext(ctx)

	repo, runner, old := uuid.NewString(), uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		// This fixture shares the matrix database with the HTTP audit and
		// job paging cases. Retire only the rows created by this subtest.
		testDB := orm.WithContext(context.Background())
		for _, item := range []struct {
			model     any
			query, id string
		}{
			{&cijob.Job{}, "runner_id=?", runner},
			{&cijob.PoolRun{}, "repository_id=?", repo},
			{&cijob.Runner{}, "id=?", runner},
			{&cijob.RepositoryConcurrency{}, "repository_id=?", repo},
		} {
			if err := testDB.Where(item.query, item.id).Delete(item.model).Error; err != nil {
				t.Error(err)
			}
		}
	})

	now := time.Now().Unix()
	if err := orm.Create(&cijob.Runner{ID: runner, RepositoryID: repo, ExpiresAt: now + 600}).Error; err != nil {
		t.Fatal(err)
	}
	if err := orm.Create(&cijob.Job{ID: old, RunnerID: runner, State: "running", LeaseUntil: now + 90}).Error; err != nil {
		t.Fatal(err)
	}

	// An initial save materializes the fence and changes its cap before
	// committing. A claimant that started while the policy was uncommitted
	// must observe the new cap or receive a retryable SQLite lock error.
	locked, contending, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	setDone, claimDone := make(chan error, 1), make(chan error, 1)
	go func() {
		setDone <- orm.Transaction(func(tx *gorm.DB) error {
			row, err := cijob.LockRepositoryConcurrency(tx, repo)
			if err != nil {
				return err
			}
			if err = tx.Model(&row).Update("max_active", 1).Error; err != nil {
				return err
			}
			close(locked)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}, cijob.RepositoryAdmissionOptions(orm, true)...)
	}()
	select {
	case <-locked:
	case e := <-setDone:
		t.Fatal(e)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	admit := func(tx *gorm.DB) error {
		ok, err := cijob.RepositoryHasCapacity(tx, repo, now)
		if ok && err == nil {
			return errors.New("claim missed newly enforced cap")
		}
		return err
	}
	go func() {
		claimDone <- peer.Transaction(func(tx *gorm.DB) error {
			close(contending)
			// Existing pooled paths may have established a consistent
			// snapshot before reaching admission; emulate that here.
			var count int64
			if err := tx.Model(&cijob.Job{}).Where("id=?", old).Count(&count).Error; err != nil {
				return err
			}
			return admit(tx)
		}, cijob.RepositoryAdmissionOptions(peer, true)...)
	}()
	select {
	case <-contending:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	time.Sleep(75 * time.Millisecond)
	close(release)
	if err := <-setDone; err != nil {
		t.Fatal(err)
	}
	if err := <-claimDone; err != nil {
		if engine != "sqlite" || !sqliteAdmissionBusy(err) {
			t.Fatal(err)
		}
		if err = orm.Transaction(admit, cijob.RepositoryAdmissionOptions(orm, true)...); err != nil {
			t.Fatal(err)
		}
	}

	if err := orm.Model(&cijob.Job{}).Where("id=?", old).Update("lease_until", now-1).Error; err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	type verdict struct {
		admitted bool
		err      error
	}
	results := make(chan verdict, 2)
	for _, legacy := range []bool{false, true} {
		go func() {
			<-start
			var ok bool
			claim := func(tx *gorm.DB) error {
				var err error
				ok, err = cijob.RepositoryHasCapacity(tx, repo, now)
				if err != nil || !ok {
					return err
				}
				if legacy {
					return tx.Create(&cijob.Job{ID: uuid.NewString(), RunnerID: runner, Revision: "legacy-fixture", State: "running", LeaseUntil: now + 90}).Error
				}
				return tx.Create(&cijob.PoolRun{ID: uuid.NewString(), RepositoryID: repo, DAGRole: "job", State: "running", LeaseUntil: now + 90}).Error
			}
			pool := orm
			if legacy {
				pool = peer
			}
			err := pool.Transaction(claim, cijob.RepositoryAdmissionOptions(pool, true)...)
			if engine == "sqlite" && sqliteAdmissionBusy(err) {
				err = pool.Transaction(claim, cijob.RepositoryAdmissionOptions(pool, true)...)
			}
			results <- verdict{ok, err}
		}()
	}
	close(start)
	count := 0
	for range 2 {
		out := <-results
		if out.err != nil {
			t.Fatal(out.err)
		}
		if out.admitted {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one admission from two competing job protocols, got %d", count)
	}
}

func sqliteAdmissionBusy(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "sqlite_busy")
}
