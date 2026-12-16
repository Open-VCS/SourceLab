package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"gorm.io/gorm"
)

type mirrorView struct {
	ID              string                 `json:"id"`
	LocalBranch     string                 `json:"local_branch"`
	PeerRef         string                 `json:"peer_ref"`
	PeerBranch      string                 `json:"peer_branch"`
	Direction       mirrorpolicy.Direction `json:"direction"`
	Overwrite       bool                   `json:"overwrite"`
	Replay          bool                   `json:"replay"`
	IntervalMinutes int64                  `json:"interval_minutes"`
	Enabled         bool                   `json:"enabled"`
	Status          string                 `json:"status"`
	LastRun         int64                  `json:"last_run"`
	NextDue         int64                  `json:"next_due"`
	ReviewID        string                 `json:"review_id"`
	Running         bool                   `json:"running"`
}

type mirrorPeerView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Kind        string `json:"kind"`
	Branch      string `json:"branch"`
	Managed     bool   `json:"managed,omitempty"`
	Unavailable bool   `json:"unavailable,omitempty"`
}

func (s *Server) mirrorPolicyPaused() bool {
	return instanceconfig.ManagedMirrorsPaused(s.configuration)
}

func (s *Server) checkMirrorPolicy(ctx context.Context, repositoryID string) error {
	if s.mirrorPolicyPaused() {
		return mirrorjob.ErrInstancePaused
	}
	paused, err := mirrorjob.TeamPaused(ctx, s.orm, repositoryID)
	if err != nil {
		return err
	}
	if paused {
		return mirrorjob.ErrTeamPaused
	}
	return nil
}

func (s *Server) requireMirrorPolicy(w http.ResponseWriter, r *http.Request, repositoryID string) bool {
	err := s.checkMirrorPolicy(r.Context(), repositoryID)
	switch {
	case err == nil:
		return true
	case errors.Is(err, mirrorjob.ErrInstancePaused), errors.Is(err, mirrorjob.ErrTeamPaused):
		fail(w, r, http.StatusForbidden, err.Error())
	default:
		fail(w, r, http.StatusInternalServerError, "could not load mirror policy")
	}
	return false
}

func (s *Server) wakeMirror() {
	select {
	case s.mirrorWake <- struct{}{}:
	default:
	}
}

func (s *Server) registerMirrors(mux *http.ServeMux) {
	const base = "/api/v1/repos/{repo_id}/mirrors"
	mux.HandleFunc("GET "+base, s.listMirrors)
	mux.HandleFunc("POST "+base, s.createMirror)
	mux.HandleFunc("PATCH "+base+"/{mirror_id}", s.updateMirror)
	mux.HandleFunc("DELETE "+base+"/{mirror_id}", s.deleteMirror)
	mux.HandleFunc("POST "+base+"/{mirror_id}/run", s.runMirror)
	mux.HandleFunc("POST "+base+"/peers", s.createManagedMirrorPeer)
	mux.HandleFunc("DELETE "+base+"/peers/{peer_id}", s.deleteManagedMirrorPeer)
}

func (s *Server) currentMirrorManifest() *mirrorconfig.Config {
	if s.mirrorManifest != nil {
		return s.mirrorManifest()
	}
	return s.mirrors
}

func (s *Server) mirrorPeer(ctx context.Context, repoID, id string) (mirrorconfig.Peer, bool) {
	if manifest := s.currentMirrorManifest(); manifest != nil {
		for _, p := range manifest.Peers {
			if p.RepositoryID == repoID && p.ID == id {
				return p, true
			}
		}
	}
	if s.mirrorWorkspace != "" && strings.HasPrefix(id, managedPrefix) {
		row, err := s.fetchManagedPeer(ctx, repoID, id)
		if err == nil && s.managedMirrorPeerAvailable(row) {
			return fromManagedPeer(row), true
		}
	}
	return mirrorconfig.Peer{}, false
}

func (s *Server) hasMirrorWorker() bool {
	return s.mirrorWorkspace != "" || s.currentMirrorManifest() != nil
}

func mirrorPeerKey(p mirrorconfig.Peer) string {
	identity := []string{p.RepositoryID, p.Kind, p.URL, p.AllowedOrigin, p.Branch, p.NativeID}
	if p.LFSURL != "" {
		identity = append(identity, p.LFSURL)
	}
	input, _ := json.Marshal(identity)
	return fmt.Sprintf("%x", sha256.Sum256(input))
}

// mapMirrorBranch resolves a browser-managed Git branch without changing the
// stored destination. Operator-managed peers and native Lore stay pinned.
func mapMirrorBranch(peer mirrorconfig.Peer, branch string) (mirrorconfig.Peer, bool) {
	if branch == "" {
		branch = peer.Branch
	}
	if peer.Kind == "git" && strings.HasPrefix(peer.ID, managedPrefix) {
		if !mirrorconfig.ValidGitBranch(branch) {
			return mirrorconfig.Peer{}, false
		}
		peer.Branch = branch
	} else if branch == "" || branch != peer.Branch {
		return mirrorconfig.Peer{}, false
	}
	return peer, true
}

func (s *Server) mirrorJobPeer(ctx context.Context, job mirrorjob.Job) (mirrorconfig.Peer, bool) {
	peer, ok := s.mirrorPeer(ctx, job.RepositoryID, job.PeerRef)
	if !ok {
		return mirrorconfig.Peer{}, false
	}
	peer, ok = mapMirrorBranch(peer, job.PeerBranch)
	return peer, ok && mirrorPeerKey(peer) == job.PeerKey
}

func (s *Server) mirrorView(ctx context.Context, job mirrorjob.Job) mirrorView {
	status := job.Status
	if _, ok := s.mirrorJobPeer(ctx, job); !ok {
		status = "peer_unavailable"
	} else if status == "awaiting_resolution" && job.ReviewID != "" {
		// Closing or reopening a pull request changes the view immediately,
		// without changing its pins or the worker's saved checkpoint.
		var closed bool
		err := s.orm.WithContext(ctx).Raw(`SELECT EXISTS (
			SELECT 1 FROM pull_requests p JOIN mirror_resolution_reviews r ON r.pull_id=p.id
			WHERE p.id=? AND p.repository_id=? AND p.target_branch_id=? AND p.state='closed'
		)`, job.ReviewID, job.RepositoryID, job.LocalBranch).Row().Scan(&closed)
		if err == nil && closed {
			status = "review_closed"
		}
	}
	return mirrorView{job.ID, job.LocalBranch, job.PeerRef, job.PeerBranch, job.Direction, job.Overwrite, job.Replay,
		job.IntervalSeconds / 60, job.Enabled, status, job.LastRun, job.NextDue, job.ReviewID, job.LeaseUntil > time.Now().Unix()}
}

func (s *Server) listMirrors(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	peers := []mirrorPeerView{}
	if !repo.Archived {
		if manifest := s.currentMirrorManifest(); manifest != nil {
			for _, p := range manifest.Peers {
				if p.RepositoryID == repo.ID {
					peers = append(peers, mirrorPeerView{ID: p.ID, Label: p.Label, Kind: p.Kind, Branch: p.Branch})
				}
			}
		}
		if s.mirrorWorkspace != "" {
			var rows []mirrorconfig.ManagedPeer
			err := s.orm.WithContext(r.Context()).Select("id", "label", "kind", "branch", "url", "allowed_origin", "restricted", "lfs_origins").Where("repository_id=?", repo.ID).Order("label,id").Find(&rows).Error
			if err != nil {
				fail(w, r, http.StatusInternalServerError, "could not load mirror destinations")
				return
			}
			for _, row := range rows {
				view := managedPeerView(row)
				view.Unavailable = !s.managedMirrorPeerAvailable(row)
				peers = append(peers, view)
			}
		}
	}
	var jobs []mirrorjob.Job
	if err := s.orm.WithContext(r.Context()).Where("repository_id = ?", repo.ID).Order("local_branch").Find(&jobs).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load mirror settings")
		return
	}
	views := make([]mirrorView, 0, len(jobs))
	for _, j := range jobs {
		views = append(views, s.mirrorView(r.Context(), j))
	}
	paused := s.mirrorPolicyPaused()
	teamPaused, err := mirrorjob.TeamPaused(r.Context(), s.orm, repo.ID)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load mirror policy")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": s.hasMirrorWorker() && !repo.Archived && !paused && !teamPaused, "instance_paused": paused, "team_paused": teamPaused, "can_manage_peers": !repo.Archived && s.canManageMirrorPeers(), "can_add_lore_peer": !repo.Archived && s.canManageMirrorPeers() && len(s.trustedLoreMirrorOrigins()) > 0, "peers": peers, "mirrors": views, "commit_replay_allowed": s.mirrorReplayAllowed()})
}

type mirrorChanges struct {
	Direction       *mirrorpolicy.Direction `json:"direction"`
	Overwrite       *bool                   `json:"overwrite"`
	Replay          *bool                   `json:"replay"`
	IntervalMinutes *int64                  `json:"interval_minutes"`
	Enabled         *bool                   `json:"enabled"`
}

func applyMirrorChanges(job mirrorjob.Job, in mirrorChanges) (mirrorjob.Job, error) {
	if in.Direction != nil {
		job.Direction = *in.Direction
	}
	if in.Replay != nil {
		job.Replay = *in.Replay
	}
	if in.Overwrite != nil {
		job.Overwrite = *in.Overwrite
	}
	if in.IntervalMinutes != nil {
		if *in.IntervalMinutes < 1 || *in.IntervalMinutes > 43200 {
			return job, errors.New("mirror interval must be 1–43200 minutes")
		}
		job.IntervalSeconds = *in.IntervalMinutes * 60
	}
	if in.Enabled != nil {
		job.Enabled = *in.Enabled
	}
	_, err := mirrorpolicy.Plan(mirrorpolicy.Request{Direction: job.Direction, Overwrite: job.Overwrite})
	return job, err
}

func decodeMirror(w http.ResponseWriter, r *http.Request, in any) bool {
	return decodeMirrorBody(w, r, in, 4096)
}

func decodeMirrorBody(w http.ResponseWriter, r *http.Request, in any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if dec.Decode(in) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid mirror settings")
		return false
	}
	return true
}

func (s *Server) createMirror(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.requireMirrorPolicy(w, r, repo.ID) {
		return
	}

	var in struct {
		LocalBranch string `json:"local_branch"`
		PeerRef     string `json:"peer_ref"`
		PeerBranch  string `json:"peer_branch"`
		mirrorChanges
	}
	if !decodeMirror(w, r, &in) {
		return
	}
	peer, ok := s.mirrorPeer(r.Context(), repo.ID, in.PeerRef)
	if !ok || repo.Archived || repo.ProvisioningState != "active" || s.remote == "" {
		fail(w, r, http.StatusConflict, "mirror peer is not approved for this repository")
		return
	}
	peer, ok = mapMirrorBranch(peer, in.PeerBranch)
	if !ok {
		fail(w, r, http.StatusUnprocessableEntity, "enter a valid Git branch name or use the configured remote branch")
		return
	}
	if !fullMergeHash(in.LocalBranch, 32) {
		fail(w, r, http.StatusUnprocessableEntity, "select an existing local Lore branch")
		return
	}
	job, err := applyMirrorChanges(mirrorjob.Job{
		RepositoryID: repo.ID, Actor: actor, LocalBranch: in.LocalBranch, PeerRef: peer.ID, PeerBranch: peer.Branch,
		PeerKey: mirrorPeerKey(peer), Direction: mirrorpolicy.Pull, IntervalSeconds: 3600,
	}, in.mirrorChanges)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, "invalid direction, overwrite or interval")
		return
	}
	if err := s.validateMirrorReplay(job, peer); err != nil {
		fail(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	if job.Direction == mirrorpolicy.TwoWay && !repo.PullsEnabled {
		fail(w, r, http.StatusConflict, "enable pull requests before using two-way mirroring")
		return
	}
	e := localMirrorEndpoint{server: s, repositoryID: repo.ID, branch: job.LocalBranch, actor: actor, binary: s.mirrorBinary}
	pinCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if _, dir, token, err := e.access(pinCtx, false); err != nil {
		fail(w, r, http.StatusConflict, "local Lore branch is unavailable")
		return
	} else if _, err := s.mirrorBranchTip(pinCtx, dir, token, job.LocalBranch); err != nil {
		fail(w, r, http.StatusConflict, "local Lore branch is unavailable or has no commits")
		return
	}
	job, err = mirrorjob.Create(r.Context(), s.orm, job, time.Now())
	if err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			fail(w, r, http.StatusConflict, "local branch already has a mirror")
		} else {
			fail(w, r, http.StatusInternalServerError, "could not create mirror")
		}
		return
	}
	if job.Enabled {
		s.wakeMirror()
	}
	writeJSON(w, http.StatusCreated, s.mirrorView(r.Context(), job))
}

func (s *Server) loadMirror(w http.ResponseWriter, r *http.Request) (*repository, mirrorjob.Job, bool) {
	repo, _, ok := s.loadAdminRepository(w, r)
	var job mirrorjob.Job
	if !ok {
		return nil, job, false
	}
	id := r.PathValue("mirror_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "mirror not found")
		return nil, job, false
	}
	err := s.orm.WithContext(r.Context()).Where("id = ? AND repository_id = ?", id, repo.ID).Take(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "mirror not found")
		return nil, job, false
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load mirror")
		return nil, job, false
	}
	return repo, job, true
}

func (s *Server) updateMirror(w http.ResponseWriter, r *http.Request) {
	repo, job, ok := s.loadMirror(w, r)
	if !ok {
		return
	}
	var in mirrorChanges
	if !decodeMirror(w, r, &in) {
		return
	}
	next, err := applyMirrorChanges(job, in)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, "invalid direction, overwrite or interval")
		return
	}
	// Only an explicit disable remains writable while mirroring is
	// paused by policy. Reading configuration and removal are always available.
	if in.Enabled == nil || *in.Enabled || in.Direction != nil || in.Overwrite != nil || in.Replay != nil || in.IntervalMinutes != nil {
		if !s.requireMirrorPolicy(w, r, repo.ID) {
			return
		}
	}
	peer, peerOK := s.mirrorJobPeer(r.Context(), next)
	if next.Replay && (next.Enabled || !job.Replay || next.Direction != job.Direction || next.Overwrite != job.Overwrite) {
		if err := s.validateMirrorReplay(next, peer); err != nil {
			fail(w, r, http.StatusUnprocessableEntity, err.Error())
			return
		}
	}
	if next.Enabled {
		if !peerOK ||
			repo.Archived || next.Direction == mirrorpolicy.TwoWay && !repo.PullsEnabled {
			fail(w, r, http.StatusConflict, "mirror repository settings or peer approval no longer allow this job")
			return
		}
	}
	now := time.Now().Unix()
	replayChanged := job.Replay != next.Replay || job.Replay && job.Direction != next.Direction
	if replayChanged && (job.ReplayCandidate != "" || job.IntentKey != "" || job.ReviewID != "") {
		fail(w, r, http.StatusConflict, "finish verifying the last mirror operation before changing replay mode")
		return
	}
	if job.LeaseUntil > now || (job.IntentKey != "" && (job.Direction != next.Direction || job.Overwrite != next.Overwrite)) {
		fail(w, r, http.StatusConflict, "mirror job is running or awaiting review")
		return
	}
	if job.Direction == next.Direction && job.Overwrite == next.Overwrite && job.Replay == next.Replay &&
		job.IntervalSeconds == next.IntervalSeconds && job.Enabled == next.Enabled {
		writeJSON(w, http.StatusOK, s.mirrorView(r.Context(), job))
		return
	}
	next.NextDue = now
	changes := map[string]any{"direction": next.Direction, "overwrite": next.Overwrite, "interval_seconds": next.IntervalSeconds,
		"enabled": next.Enabled, "next_due": next.NextDue, "replay": next.Replay}
	if replayChanged {
		changes["replay_peer"] = ""
	}
	if job.Direction != next.Direction || job.Overwrite != next.Overwrite {
		changes["accepted_pull_peer_snapshot"] = ""
	}
	result := s.orm.WithContext(r.Context()).Model(&mirrorjob.Job{}).
		Where("id=? AND repository_id=? AND lease_until<=? AND intent_key=? AND direction=? AND overwrite=? AND interval_seconds=? AND enabled=? AND replay=? AND replay_candidate=?",
			job.ID, repo.ID, now, job.IntentKey, job.Direction, job.Overwrite, job.IntervalSeconds, job.Enabled, job.Replay, job.ReplayCandidate).
		Updates(changes)
	if result.Error != nil {
		fail(w, r, http.StatusInternalServerError, "could not save mirror")
		return
	}
	if result.RowsAffected != 1 {
		fail(w, r, http.StatusConflict, "mirror changed; refresh its settings")
		return
	}
	if next.Enabled {
		s.wakeMirror()
	}
	writeJSON(w, http.StatusOK, s.mirrorView(r.Context(), next))
}

func (s *Server) deleteMirror(w http.ResponseWriter, r *http.Request) {
	repo, job, ok := s.loadMirror(w, r)
	if !ok {
		return
	}
	result := s.orm.WithContext(r.Context()).
		Where("id=? AND repository_id=? AND lease_until<=?", job.ID, repo.ID, time.Now().Unix()).Delete(&mirrorjob.Job{})
	if result.Error != nil {
		fail(w, r, http.StatusInternalServerError, "could not remove mirror configuration")
		return
	}
	if result.RowsAffected != 1 {
		fail(w, r, http.StatusConflict, "mirror is running or its settings changed")
		return
	}
	// Removing a schedule never deletes a repository, branch or pull request.
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) runMirror(w http.ResponseWriter, r *http.Request) {
	repo, job, ok := s.loadMirror(w, r)
	if !ok {
		return
	}
	if !s.requireMirrorPolicy(w, r, repo.ID) {
		return
	}

	_, approved := s.mirrorJobPeer(r.Context(), job)
	if !job.Enabled || repo.Archived || !approved {
		fail(w, r, http.StatusConflict, "enable a mirror with an approved peer before running it")
		return
	}
	if _, err := mirrorjob.ScheduleNow(r.Context(), s.orm, repo.ID, job.ID, time.Now()); err != nil {
		fail(w, r, http.StatusInternalServerError, "could not schedule the mirror")
		return
	}
	s.wakeMirror()
	writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}

func (s *Server) mirrorPermission(ctx context.Context, job mirrorjob.Job) error {
	repo, err := s.findRepository(ctx, job.RepositoryID)
	if err != nil || repo == nil || repo.Archived || repo.ProvisioningState != "active" || job.Direction == mirrorpolicy.TwoWay && !repo.PullsEnabled {
		return errors.New("repository no longer allows mirror operation")
	}
	var active int64
	if s.orm.WithContext(ctx).Table("users").Where("id = ? AND suspended = FALSE", job.Actor).Count(&active).Error != nil || active != 1 {
		return errors.New("mirror operator no longer active")
	}
	if allowed, err := s.canAdmin(ctx, repo, job.Actor); err != nil || !allowed {
		return errors.New("mirror operator no longer has repository administration")
	}
	return nil
}

type guardedMirrorEndpoint struct {
	mirrorjob.Endpoint
	check func(context.Context) error
}

func (e guardedMirrorEndpoint) Read(ctx context.Context) (*mirrorbridge.Snapshot, error) {
	if err := e.check(ctx); err != nil {
		return nil, err
	}
	return e.Endpoint.Read(ctx)
}
func (e guardedMirrorEndpoint) Publish(ctx context.Context, expected string, snapshot mirrorbridge.Snapshot) (string, error) {
	if err := e.check(ctx); err != nil {
		return "", err
	}
	return e.Endpoint.Publish(ctx, expected, snapshot)
}

type guardedMirrorReviews struct {
	mirrorjob.Reviews
	check func(context.Context) error
}

func (r guardedMirrorReviews) Ensure(ctx context.Context, conflict mirrorjob.Conflict) (mirrorjob.Review, error) {
	if err := r.check(ctx); err != nil {
		return mirrorjob.Review{}, err
	}
	return r.Reviews.Ensure(ctx, conflict)
}

func (r guardedMirrorReviews) SettleNative(ctx context.Context, reviewID, revision string, match, allowNativeMerge bool) (bool, error) {
	if err := r.check(ctx); err != nil {
		return false, err
	}
	return r.Reviews.SettleNative(ctx, reviewID, revision, match, allowNativeMerge)
}

func (s *Server) openMirror(ctx context.Context, job mirrorjob.Job) (mirrorjob.Session, func(), error) {
	if err := s.checkMirrorPolicy(ctx, job.RepositoryID); err != nil {
		return mirrorjob.Session{}, nil, err
	}
	peer, ok := s.mirrorJobPeer(ctx, job)
	if !ok {
		return mirrorjob.Session{}, nil, errors.New("mirror peer has changed or is no longer configured")
	}
	if err := s.validateMirrorReplay(job, peer); err != nil {
		return mirrorjob.Session{}, nil, err
	}
	managed := strings.HasPrefix(peer.ID, managedPrefix)
	check := func(ctx context.Context) error {
		if err := s.checkMirrorPolicy(ctx, job.RepositoryID); err != nil {
			return err
		}
		if err := s.validateMirrorReplay(job, peer); err != nil {
			return err
		}
		if _, ok := s.mirrorJobPeer(ctx, job); !ok {
			return errors.New("mirror destination approval changed")
		}
		return s.mirrorPermission(ctx, job)
	}
	if err := check(ctx); err != nil {
		return mirrorjob.Session{}, nil, err
	}
	var secret, root string
	var err error
	var guardOutbound bool
	if managed {
		row, fetchErr := s.fetchManagedPeer(ctx, job.RepositoryID, peer.ID)
		if fetchErr != nil || !s.managedMirrorPeerAvailable(row) {
			return mirrorjob.Session{}, nil, errors.New("mirror destination is no longer configured")
		}
		if !row.Restricted {
			if err := checkLegacyManagedDNS(ctx, peer); err != nil {
				return mirrorjob.Session{}, nil, err
			}
		}
		guardOutbound = row.Restricted && row.Kind == "git"
		root = s.mirrorWorkspace
		secret, err = s.managedMirrorSecret(ctx, job.RepositoryID, peer.ID)
	} else {
		if manifest := s.currentMirrorManifest(); manifest != nil {
			root = manifest.WorkspaceRoot
		}
		secret, err = peer.ReadSecret()
	}
	if err != nil || root == "" {
		return mirrorjob.Session{}, nil, errors.New("mirror credentials or workspace unavailable")
	}
	if err := check(ctx); err != nil {
		return mirrorjob.Session{}, nil, err
	}
	remote, cleanup, err := s.openMirrorPeer(ctx, root, peer, secret, guardOutbound)
	if err != nil {
		return mirrorjob.Session{}, cleanup, err
	}
	workspace, err := os.MkdirTemp(root, "local-")
	if err != nil {
		return mirrorjob.Session{}, cleanup, errors.New("could not open local mirror scratch")
	}
	local := localMirrorEndpoint{server: s, repositoryID: job.RepositoryID, branch: job.LocalBranch, actor: job.Actor, binary: s.mirrorBinary, workspace: workspace, beforePublish: check}
	session := mirrorjob.Session{
		Local: guardedMirrorEndpoint{local, check}, Peer: guardedMirrorEndpoint{remote, check},
		Reviews: guardedMirrorReviews{localMirrorReviews{local}, check},
	}
	if job.Direction == mirrorpolicy.TwoWay {
		session.RecoverClosedReview = func(ctx context.Context, recorded mirrorjob.Job, current string) (string, string, error) {
			if err := check(ctx); err != nil {
				return "", "", err
			}
			reviews := localMirrorReviews{local}
			return reviews.recoverClosedFollowup(ctx, recorded, current)
		}
	}
	if job.Replay && job.Direction == mirrorpolicy.Pull {
		session.Replay = local.replayPullPipeline(remote, check)
	} else if job.Replay {
		session.Replay = &mirrorjob.ReplayPipeline{
			Range: local.replayRange,
			Prepare: func(ctx context.Context, expected string, revisions []mirrorjob.ReplayRevision) (string, string, error) {
				return mirrorjob.PrepareReplay(ctx, remote, expected, revisions, local.replaySnapshot, check)
			},
			Publish: func(ctx context.Context, expected, candidate string, count int) error {
				if err := check(ctx); err != nil {
					return err
				}
				return mirrorjob.PublishReplay(ctx, remote, expected, candidate, count)
			},
		}
	}
	return session, func() {
		_ = os.RemoveAll(workspace)
		if cleanup != nil {
			cleanup()
		}
	}, nil
}

func (s *Server) openMirrorPeer(ctx context.Context, root string, p mirrorconfig.Peer, secret string, guardOutbound bool) (mirrorjob.Endpoint, func(), error) {
	switch p.Kind {
	case "git":
		return mirrorjob.OpenGitEndpoint(ctx, root, mirrorbridge.GitHTTPSRemote{
			URL: p.URL, AllowedOrigin: p.AllowedOrigin, Branch: p.Branch, Username: p.Username, Password: secret, CAFile: p.CAFile, LFSURL: p.LFSURL, LFSAllowedOrigins: p.LFSAllowedOrigins, GuardOutbound: guardOutbound,
			TrustPrivate: func(address string) bool { return s.trustsPrivateGitOrigin("https://" + address) },
		})
	case "lore":
		return s.openLoreMirror(ctx, root, p, secret)
	default:
		return nil, nil, errors.New("unsupported mirror transport")
	}
}
