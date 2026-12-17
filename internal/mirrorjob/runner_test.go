package mirrorjob

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type endpoint struct {
	tip        *mirrorbridge.Snapshot
	writes     int
	move       func(*endpoint)
	err        error
	publishErr error
}

func (e *endpoint) Read(context.Context) (*mirrorbridge.Snapshot, error) { return e.tip, e.err }
func (e *endpoint) Publish(_ context.Context, expected string, src mirrorbridge.Snapshot) (string, error) {
	if e.publishErr != nil {
		return "", e.publishErr
	}
	if e.move != nil {
		e.move(e)
	}
	if (e.tip == nil && expected != "") || (e.tip != nil && expected != e.tip.Revision) {
		return "", errors.New("peer changed")
	}
	e.writes++
	e.tip = &mirrorbridge.Snapshot{VCS: "lore", Revision: fmt.Sprintf("published-%d", e.writes), Files: src.Files}
	return e.tip.Revision, nil
}

func snap(id, body string) *mirrorbridge.Snapshot {
	return &mirrorbridge.Snapshot{VCS: "lore", Revision: id, Files: []mirrorbridge.File{{Path: "demo.txt", Data: []byte(body)}}}
}
func openDB(t *testing.T, path string) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	pool, _ := db.DB()
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { pool.Close() })
	if err := db.AutoMigrate(&Job{}); err != nil {
		t.Fatal(err)
	}
	return db
}
func add(t *testing.T, db *gorm.DB, now time.Time, dir mirrorpolicy.Direction, overwrite bool) Job {
	t.Helper()
	job, err := Create(t.Context(), db, Job{RepositoryID: "repo", LocalBranch: "main", PeerRef: "trusted", PeerBranch: "develop",
		Direction: dir, Overwrite: overwrite, IntervalSeconds: 3600, Enabled: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	return job
}
func row(t *testing.T, db *gorm.DB, id string) Job {
	t.Helper()
	var j Job
	if err := db.First(&j, "id = ?", id).Error; err != nil {
		t.Fatal(err)
	}
	return j
}
func run(t *testing.T, r Runner, want bool) {
	t.Helper()
	if got, err := r.ProcessDue(t.Context()); err != nil || got != want {
		t.Fatalf("processed=%v want=%v err=%v", got, want, err)
	}
}

func TestTimerCheckpointSurvivesRestartAndRacedPublish(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mirror.db")
	db := openDB(t, p)
	now := time.Unix(1000, 0)
	job := add(t, db, now, mirrorpolicy.Push, false)
	src, dst := &endpoint{tip: snap("source1", "first")}, &endpoint{}
	r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
		return Session{Local: src, Peer: dst}, nil, nil
	}}
	run(t, r, true)
	run(t, r, false)
	j := row(t, db, job.ID)
	if j.Status != "synced" || j.CommonSnapshot == "" || dst.writes != 1 || j.NextDue != 4600 {
		t.Fatalf("job=%+v writes=%d", j, dst.writes)
	}
	pool, _ := db.DB()
	pool.Close()
	r.DB = openDB(t, p)
	now = now.Add(time.Hour)
	src.tip = snap("source2", "second")
	dst.move = func(e *endpoint) { e.tip = snap("raced", "keep this change") }
	run(t, r, true)
	j2 := row(t, r.DB, job.ID)
	if dst.writes != 1 || dst.tip.Revision != "raced" || j2.Status != "remote_publish_failed" || j2.CommonSnapshot != j.CommonSnapshot || j2.NextDue != 4660 {
		t.Fatalf("job=%+v peer=%+v", j2, dst.tip)
	}
	now = now.Add(time.Minute)
	run(t, r, true)
	if j := row(t, r.DB, job.ID); j.Status != "destination_changed" || j.Failures != 0 {
		t.Fatalf("job=%+v", j)
	}
}

func TestSingleLeaseAndStaleWorkerCannotFinish(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	j := add(t, db, now, mirrorpolicy.Push, false)
	var wg sync.WaitGroup
	results := make(chan *Job, 8)
	for range 8 {
		wg.Go(func() {
			got, err := claim(t.Context(), db, now)
			if err != nil {
				t.Error(err)
			}
			results <- got
		})
	}
	wg.Wait()
	close(results)
	var first *Job
	for got := range results {
		if got != nil {
			if first != nil {
				t.Fatal("double claim")
			}
			first = got
		}
	}
	if first == nil {
		t.Fatal("no claim")
	}
	if ok, err := ScheduleNow(t.Context(), db, j.RepositoryID, j.ID, now); ok || err != nil {
		t.Fatal(ok, err)
	}
	now = now.Add(leaseTime)
	second, err := claim(t.Context(), db, now)
	if err != nil || second == nil || second.LeaseToken == first.LeaseToken {
		t.Fatal(second, err)
	}
	if err := finish(t.Context(), db, *first, checkpoint{status: "stale"}, now, false); !errors.Is(err, ErrLeaseLost) {
		t.Fatal(err)
	}
	if err := finish(t.Context(), db, *second, checkpoint{status: "fresh"}, now, false); err != nil {
		t.Fatal(err)
	}
	if ok, err := ScheduleNow(t.Context(), db, "another-repo", j.ID, now); ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := ScheduleNow(t.Context(), db, j.RepositoryID, j.ID, now); !ok || err != nil {
		t.Fatal(ok, err)
	}
}

type fakeReview struct {
	key, seenPeer, merged string
	calls, created        int
	disabled, nativeMerge bool
	crashNext             bool
	settled               int
}

func (r *fakeReview) Ensure(_ context.Context, c Conflict) (Review, error) {
	r.calls++
	if r.key != c.Key {
		r.key, r.seenPeer = c.Key, c.Peer.Revision
		r.created++
	}
	if r.calls == 1 || r.crashNext {
		r.crashNext = false
		return Review{}, errors.New("simulated crash after PR creation")
	}
	return Review{ID: fmt.Sprintf("pr-%d", r.created), PeerRevision: r.seenPeer}, nil
}

func (r *fakeReview) Find(_ context.Context, key string) (Review, error) {
	if r.key != key {
		return Review{}, nil
	}
	return Review{ID: fmt.Sprintf("pr-%d", r.created), PeerRevision: r.seenPeer}, nil
}
func (r *fakeReview) CanCreate(context.Context) (bool, error) { return !r.disabled, nil }
func (r *fakeReview) SettleNative(_ context.Context, _, _ string, match, allowNativeMerge bool) (bool, error) {
	if match || (allowNativeMerge && r.nativeMerge) {
		r.settled++
		return true, nil
	}
	return false, nil
}
func (r *fakeReview) MergedRevision(context.Context, string) (string, error) { return r.merged, nil }

func TestReviewRetriesReuseOriginalPeerAndNeverOverwriteNewChange(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	j := add(t, db, now, mirrorpolicy.TwoWay, false)
	local, peer := &endpoint{tip: snap("L1", "first")}, &endpoint{tip: snap("P1", "first")}
	review := &fakeReview{}
	r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
		return Session{Local: local, Peer: peer, Reviews: review}, nil, nil
	}}
	run(t, r, true)
	now = now.Add(time.Hour)
	local.tip, peer.tip = snap("L2", "local changes"), snap("P2", "peer changes")
	run(t, r, true)
	now = now.Add(time.Minute)
	peer.tip = snap("P3", "unreviewed changes")
	run(t, r, true)
	if got := row(t, db, j.ID); got.ReviewID != "pr-1" || got.ReviewedPeerRevision != "P2" || review.created != 1 {
		t.Fatalf("review must preserve original peer: %+v, %+v", got, review)
	}
	now = now.Add(time.Hour)
	run(t, r, true)
	if got := row(t, db, j.ID); got.Status != "awaiting_resolution" {
		t.Fatal(got)
	}
	local.tip = snap("L3", "human resolution")
	review.merged = "L3"
	review.disabled = true
	now = now.Add(time.Hour)
	run(t, r, true)
	if got := row(t, db, j.ID); got.Status != "review_disabled" || got.ReviewID != "pr-1" ||
		got.ReviewedPeerRevision != "P2" || review.created != 1 || peer.writes != 0 || local.writes != 0 {
		t.Fatalf("disabled review should retain the previous review anchor without publishing: %+v", got)
	}
	review.disabled = false
	now = now.Add(time.Hour)
	review.crashNext = true
	run(t, r, true)
	if got := row(t, db, j.ID); got.ReviewID != "" || got.IntentLocal != "L3" || got.IntentPeer != "P3" ||
		got.CommonLocalRevision != "L1" || review.created != 2 || peer.writes != 0 || local.writes != 0 {
		t.Fatalf("new intent must replace merged review before external work: %+v", got)
	}
	now = now.Add(time.Hour)
	run(t, r, true)
	if got := row(t, db, j.ID); got.Status != "awaiting_resolution" || got.ReviewID != "pr-2" ||
		got.ReviewedPeerRevision != "P3" || review.created != 2 || peer.writes != 0 || local.writes != 0 {
		t.Fatalf("recover the new pinned review once without touching either tip: %+v", got)
	}
}

func TestClosedTwoWayReviewReplacementIsDurable(t *testing.T) {
	for _, match := range []bool{false, true} {
		name := "diverged"
		if match {
			name = "converged"
		}
		t.Run(name, func(t *testing.T) {
			db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
			now := time.Unix(1000, 0)
			j := add(t, db, now, mirrorpolicy.TwoWay, false)
			local, peer := &endpoint{tip: snap("L1", "mine")}, &endpoint{tip: snap("P1", "theirs")}
			review := &fakeReview{calls: 1}
			closed := ""
			r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
				return Session{Local: local, Peer: peer, Reviews: review, ReplaceClosedReview: func(_ context.Context, job Job, _ string) (bool, string, string, error) {
					return job.ReviewID == closed, "", "", nil
				}}, nil, nil
			}}
			step := func() Job {
				t.Helper()
				run(t, r, true)
				now = now.Add(time.Hour)
				return row(t, db, j.ID)
			}
			original := step()
			if original.Status != "awaiting_resolution" || original.ReviewID == "" {
				t.Fatal(original)
			}
			closed = original.ReviewID
			if match {
				peer.tip = snap("P2", "mine")
				if got := step(); got.Status != "synced" || got.ReviewID != "" || review.created != 1 || review.settled != 1 {
					t.Fatalf("matching tips must settle without a replacement: %+v", got)
				}
			} else {
				review.disabled = true
				if got := step(); got.Status != "review_disabled" || got.ReviewID != closed || review.created != 1 {
					t.Fatalf("disabled PRs must preserve the checkpoint: %+v", got)
				}
				review.disabled = false
				review.crashNext = true
				if got := step(); got.ReviewID != "" || got.IntentKey == original.IntentKey || review.created != 2 {
					t.Fatalf("creation must save a distinct intent before interruption: %+v", got)
				}
				got := step()
				if got.Status != "awaiting_resolution" || got.ReviewID == "" || got.ReviewID == closed ||
					got.IntentLocal != original.IntentLocal || got.ReviewedPeerRevision != original.ReviewedPeerRevision || review.created != 2 {
					t.Fatalf("retry must recover exactly one fresh review at the same pins: %+v", got)
				}
				if retry := step(); retry.ReviewID != got.ReviewID || review.created != 2 {
					t.Fatalf("retry replaced an open request: %+v", retry)
				}
			}
			if local.writes != 0 || peer.writes != 0 {
				t.Fatal("replacement or settlement wrote to a mapped branch")
			}
		})
	}
}

func TestIdenticalSnapshotsAfterReviewSettleDespitePeerRevisionChange(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	j := add(t, db, now, mirrorpolicy.TwoWay, false)
	local, peer := &endpoint{tip: snap("L1", "mine")}, &endpoint{tip: snap("P1", "theirs")}
	review := &fakeReview{calls: 1}
	r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
		return Session{Local: local, Peer: peer, Reviews: review}, nil, nil
	}}
	run(t, r, true)
	local.tip, peer.tip = snap("L2", "merged"), snap("P2", "merged")
	review.merged = "L2"
	now = now.Add(time.Hour)
	run(t, r, true)
	if got := row(t, db, j.ID); got.Status != "synced" || got.ReviewID != "" ||
		got.CommonLocalRevision != "L2" || review.created != 1 || peer.writes != 0 || local.writes != 0 {
		t.Fatalf("equal snapshots should settle without publishing: %+v", got)
	}
}

func TestConfirmedReviewSyncsAndClearsCheckpoint(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	j := add(t, db, now, mirrorpolicy.TwoWay, false)
	local, peer := &endpoint{tip: snap("L1", "mine")}, &endpoint{tip: snap("P1", "theirs")}
	review := &fakeReview{calls: 1}
	r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
		return Session{Local: local, Peer: peer, Reviews: review}, nil, nil
	}}
	run(t, r, true)
	local.tip = snap("L2", "merged")
	review.merged = "L2"
	now = now.Add(time.Hour)
	run(t, r, true)
	got := row(t, db, j.ID)
	if got.Status != "synced" || got.ReviewID != "" || got.CommonLocalRevision != "L2" || peer.writes != 1 {
		t.Fatal(got)
	}
}

func TestLongMirrorRenewsLeaseWhileTransferring(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "long-job.db"))
	var seconds atomic.Int64
	seconds.Store(1000)
	now := func() time.Time { return time.Unix(seconds.Load(), 0) }
	job := add(t, db, now(), mirrorpolicy.Push, false)
	begun, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	r := Runner{DB: db, clock: now, heartbeat: 10 * time.Millisecond, Open: func(ctx context.Context, _ Job) (Session, func(), error) {
		close(begun)
		select {
		case <-release:
			return Session{Local: &endpoint{tip: snap("local", "same")}, Peer: &endpoint{tip: snap("peer", "same")}}, nil, nil
		case <-ctx.Done():
			return Session{}, nil, ctx.Err()
		}
	}}
	go func() { _, err := r.ProcessDue(t.Context()); done <- err }()
	<-begun
	original := row(t, db, job.ID).LeaseUntil
	seconds.Store(original - 10)
	until := time.Now().Add(2 * time.Second)
	for row(t, db, job.ID).LeaseUntil == original {
		if time.Now().After(until) {
			t.Fatal("mirror lease was not renewed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	seconds.Store(original + 1)
	if other, err := claim(t.Context(), db, now()); err != nil || other != nil {
		t.Fatalf("active large mirror could be reclaimed: %v %v", other, err)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := row(t, db, job.ID); got.Status != "synced" || got.LeaseUntil != 0 {
		t.Fatal(got)
	}
}

func TestMirrorReportsAnExplicitNetworkPolicyBlock(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	job := add(t, db, now, mirrorpolicy.Pull, false)
	r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
		return Session{}, nil, mirrorbridge.ErrPublicMirror
	}}
	run(t, r, true)
	if got := row(t, db, job.ID); got.Status != "network_policy_blocked" {
		t.Fatalf("network policy status: %q", got.Status)
	}
}

func TestMirrorFailureReportsSafeStage(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, tc := range []struct {
		name                         string
		open, local, remote, publish error
		want                         string
	}{
		{name: "setup", open: errors.New("do not expose workspace"), want: "mirror_setup_failed"},
		{name: "local", local: errors.New("do not expose local error"), want: "local_read_failed"},
		{name: "remote", remote: errors.New("do not expose remote error"), want: "remote_read_failed"},
		{name: "Git DNS", remote: mirrorbridge.ErrGitDNS, want: "git_dns_failed"},
		{name: "Git LFS DNS", remote: mirrorbridge.ErrLFSDNS, want: "lfs_dns_failed"},
		{name: "LFS", remote: mirrorbridge.ErrLFSOrigin, want: "lfs_origin_required"},
		{name: "LFS endpoint origin", open: mirrorbridge.LFSEndpointOrigin, want: "lfs_endpoint_origin_required"},
		{name: "LFS download origin", remote: mirrorbridge.LFSDownloadOrigin, want: "lfs_download_origin_required"},
		{name: "LFS upload origin", publish: mirrorbridge.LFSUploadOrigin, want: "lfs_upload_origin_required"},
		{name: "LFS verify origin", publish: mirrorbridge.LFSVerifyOrigin, want: "lfs_verify_origin_required"},
		{name: "prepare failed", publish: errors.Join(ErrLocalCandidateFailed, errors.New("private fixture path")), want: "local_publish_candidate_failed"},
		{name: "candidate pin", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidatePinned, errors.New("private fixture path")), want: "local_publish_candidate_pin_failed"},
		{name: "candidate filesystem", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateFiles, errors.New("private fixture path")), want: "local_publish_candidate_fs_failed"},
		{name: "candidate filesystem full", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateFiles, &fs.PathError{Op: "write", Path: "private fixture path", Err: syscall.ENOSPC}), want: "local_publish_candidate_fs_full"},
		{name: "candidate filesystem quota", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateFiles, syscall.EDQUOT), want: "local_publish_candidate_fs_full"},
		{name: "candidate filesystem read-only", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateFiles, syscall.EROFS), want: "local_publish_candidate_fs_denied"},
		{name: "candidate filesystem permissions", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateFiles, &fs.PathError{Op: "mkdir", Path: "private fixture path", Err: fs.ErrPermission}), want: "local_publish_candidate_fs_denied"},
		{name: "candidate stage", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateStage, errors.New("private fixture path")), want: "local_publish_candidate_lore_stage_failed"},
		{name: "candidate commit", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateCommit, errors.New("private fixture path")), want: "local_publish_candidate_commit_failed"},
		{name: "candidate verify", publish: errors.Join(ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidateVerify, errors.New("private fixture path")), want: "local_publish_candidate_verify_failed"},
		{name: "push unconfirmed", publish: ErrLocalPushUnconfirmed, want: "local_publish_push_unconfirmed"},
		{name: "verify failed", publish: ErrLocalPublishUnverified, want: "local_publish_unverified"},
		{name: "target moved", publish: ErrLocalTargetMoved, want: "tips_changed_during_sync"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := openDB(t, filepath.Join(t.TempDir(), "test.db"))
			job := add(t, db, now, mirrorpolicy.Pull, true)
			r := Runner{
				DB: db, clock: func() time.Time { return now },
				Open: func(context.Context, Job) (Session, func(), error) {
					return Session{Local: &endpoint{tip: snap("local", "before"), err: tc.local, publishErr: tc.publish}, Peer: &endpoint{tip: snap("peer", "after"), err: tc.remote}}, nil, tc.open
				},
				ReportFailure: func(jobID, status string, _ mirrorbridge.LoreStageDiagnostic) {
					if jobID != job.ID || status != tc.want {
						t.Errorf("unexpected diagnostic: id %q status %q", jobID, status)
					}
				},
			}
			run(t, r, true)
			got := row(t, db, job.ID)
			if got.Status != tc.want || got.Failures != 1 {
				t.Fatalf("status = %q failures = %d", got.Status, got.Failures)
			}
		})
	}
}

func TestPullReviewSettlesWithoutPeerWrite(t *testing.T) {
	for _, how := range []string{"matching native push", "native merge", "website merge", "upstream advanced before merge"} {
		t.Run(how, func(t *testing.T) {
			db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
			now := time.Unix(1000, 0)
			j := add(t, db, now, mirrorpolicy.Pull, false)
			local, peer := &endpoint{tip: snap("L1", "local")}, &endpoint{tip: snap("P1", "incoming")}
			review := &fakeReview{calls: 1, disabled: true}
			r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
				return Session{Local: local, Peer: peer, Reviews: review}, nil, nil
			}}
			step := func(want string) Job {
				t.Helper()
				run(t, r, true)
				j := row(t, db, j.ID)
				if j.Status != want || peer.writes != 0 || local.writes != 0 {
					t.Fatalf("job=%+v, want %s, wrote local=%d peer=%d", j, want, local.writes, peer.writes)
				}
				now = now.Add(time.Hour)
				return j
			}
			if got := step("review_disabled"); got.IntentKey != "" {
				t.Fatal(got)
			}
			review.disabled = false
			step("awaiting_resolution")
			if got := step("awaiting_resolution"); got.ReviewID == "" || review.created != 1 {
				t.Fatal(got)
			}
			local.tip = snap("L2", "renamed or independently resolved")
			step("awaiting_resolution")
			switch how {
			case "matching native push":
				peer.tip = snap("P2", "renamed or independently resolved")
				if got := step("synced"); got.ReviewID != "" || got.CommonSnapshot == "" || review.settled != 1 {
					t.Fatal(got)
				}
			case "native merge", "website merge", "upstream advanced before merge":
				if how == "native merge" {
					review.nativeMerge = true
				} else {
					review.merged = "L2"
				}
				if how == "upstream advanced before merge" {
					peer.tip = snap("P2", "later upstream work")
				}
				if got := step("reviewed"); got.ReviewID != "" || got.AcceptedPullPeerSnapshot == "" || got.CommonSnapshot != "" {
					t.Fatal(got)
				}
				if how != "upstream advanced before merge" {
					step("reviewed")
					peer.tip = snap("P2", "later upstream work")
				}
				if got := step("awaiting_resolution"); got.ReviewedPeerRevision != "P2" || review.created != 2 {
					t.Fatal(got)
				}
			}
		})
	}
}

func TestPolicyPausePreservesDueJobAndInterruptedLease(t *testing.T) {
	for _, policy := range []struct {
		name string
		err  error
	}{{"instance", ErrInstancePaused}, {"team", ErrTeamPaused}, {"repository", ErrRepositoryPaused}} {
		t.Run(policy.name, func(t *testing.T) { testPausePreservesDueJob(t, policy.err) })
	}
}

func testPausePreservesDueJob(t *testing.T, policyPaused error) {
	t.Helper()
	for _, direction := range []mirrorpolicy.Direction{mirrorpolicy.Pull, mirrorpolicy.Push, mirrorpolicy.TwoWay} {
		t.Run(string(direction), func(t *testing.T) {
			db := openDB(t, filepath.Join(t.TempDir(), "mirrors.db"))
			now := time.Unix(1000, 0)
			job := add(t, db, now, direction, false)
			paused := true
			openCalls := 0
			failures := 0
			src := &endpoint{tip: snap("same", "already equal")}
			runner := Runner{DB: db, clock: func() time.Time { return now }, Paused: func() bool { return paused },
				ReportFailure: func(string, string, mirrorbridge.LoreStageDiagnostic) { failures++ }, Open: func(context.Context, Job) (Session, func(), error) {
					openCalls++
					if openCalls == 1 {
						paused = true // Pause races with the already claimed job.
						return Session{}, nil, policyPaused
					}
					return Session{Local: src, Peer: src}, nil, nil
				}}
			run(t, runner, false)
			if persisted := row(t, db, job.ID); persisted != job || openCalls != 0 {
				t.Fatalf("pause changed the job or opened a peer: %+v", persisted)
			}
			paused = false
			run(t, runner, true)
			if persisted := row(t, db, job.ID); persisted != job || openCalls != 1 || failures != 0 {
				t.Fatalf("pause while claimed changed schedule or failure history: %+v", persisted)
			}
			paused = false
			run(t, runner, true)
			if persisted := row(t, db, job.ID); persisted.LastRun != now.Unix() || openCalls != 2 || failures != 0 {
				t.Fatalf("resume did not process the preserved job: %+v", persisted)
			}
		})
	}
}

type commitPolicyReview struct {
	fakeReview
	blocked bool
}

func (r *commitPolicyReview) Ensure(ctx context.Context, c Conflict) (Review, error) {
	if r.blocked {
		return Review{}, errors.Join(ErrReviewCommitPolicy, errors.New("private verification diagnostic"))
	}
	return r.fakeReview.Ensure(ctx, c)
}

func TestMirrorCommitPolicyReportsSafeStatusAndPreservesIntent(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "jobs.db"))
	now := time.Unix(1000, 0)
	job := add(t, db, now, mirrorpolicy.TwoWay, false)
	local, peer := &endpoint{tip: snap("L1", "first")}, &endpoint{tip: snap("P1", "first")}
	review := &commitPolicyReview{fakeReview: fakeReview{calls: 1}, blocked: true}
	r := Runner{DB: db, clock: func() time.Time { return now }, Open: func(context.Context, Job) (Session, func(), error) {
		return Session{Local: local, Peer: peer, Reviews: review}, nil, nil
	}}
	run(t, r, true)
	baseline := row(t, db, job.ID)
	now = now.Add(time.Hour)
	local.tip, peer.tip = snap("L2", "local changes"), snap("P2", "peer changes")
	run(t, r, true)
	blocked := row(t, db, job.ID)
	if blocked.Status != "resolution_commit_policy" || blocked.IntentKey == "" || blocked.ReviewID != "" ||
		blocked.CommonLocalRevision != baseline.CommonLocalRevision || local.writes+peer.writes != 0 {
		t.Fatalf("policy rejection changed the sync checkpoint or stayed unexplained: %+v", blocked)
	}
	now = now.Add(time.Hour)
	review.blocked = false
	run(t, r, true)
	accepted := row(t, db, job.ID)
	if accepted.IntentKey != blocked.IntentKey || accepted.Status != "awaiting_resolution" || accepted.ReviewID != "pr-1" ||
		accepted.CommonLocalRevision != baseline.CommonLocalRevision || local.writes+peer.writes != 0 {
		t.Fatalf("recovery did not reuse the paused conflict: %+v", accepted)
	}
}
