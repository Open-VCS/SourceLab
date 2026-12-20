package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"gorm.io/gorm"
)

type suggestionThread struct {
	ID, AuthorID, Base, Head, Path, Side                        string
	StartLine, EndLine                                          int
	Replacement, OriginalSHA, PreparedRevision, AppliedRevision string
}

type suggestionView struct {
	Exists          bool   `json:"exists"`
	Replacement     string `json:"replacement"`
	CanSuggest      bool   `json:"can_suggest"`
	CanApply        bool   `json:"can_apply"`
	AppliedRevision string `json:"applied_revision"`
}

func (s *Server) registerReviewSuggestions(mux *http.ServeMux) {
	const path = "/api/v1/user/work/pulls/{id}/review-threads/{thread}/suggestion"
	mux.HandleFunc("GET "+path, s.getReviewSuggestion)
	mux.HandleFunc("POST "+path, s.createReviewSuggestion)
	mux.HandleFunc("POST "+path+"/apply", s.applyReviewSuggestion)
}

func (s *Server) readSuggestionThread(ctx context.Context, pullID, threadID string) (suggestionThread, bool, error) {
	var row suggestionThread
	result := s.orm.WithContext(ctx).Raw(`SELECT t.id, t.author_id, t.base, t.head, t.file_path AS path, t.side, t.start_line, t.end_line,
		COALESCE(g.replacement,'') AS replacement, COALESCE(g.original_sha,'') AS original_sha,
		COALESCE(g.prepared_revision,'') AS prepared_revision, COALESCE(g.applied_revision,'') AS applied_revision
		FROM pull_review_threads t LEFT JOIN pull_review_suggestions g ON g.thread_id=t.id
		WHERE t.pull_id=? AND t.id=?`, pullID, threadID).Scan(&row)
	return row, result.RowsAffected == 1, result.Error
}

func (s *Server) suggestionContext(w http.ResponseWriter, r *http.Request) (string, *repository, mergePullRecord, suggestionThread, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, true)
	if !ok {
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	pullID, threadID := r.PathValue("id"), r.PathValue("thread")
	if !isUUID(pullID) || !isUUID(threadID) {
		fail(w, r, 404, "review thread not found")
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	var repoID string
	err := s.orm.WithContext(r.Context()).Raw(`SELECT p.repository_id FROM pull_requests p
		JOIN users u ON u.id=? AND u.suspended=FALSE WHERE p.id=? AND p.state <> 'deleted'`, user, pullID).Row().Scan(&repoID)
	if err != nil {
		fail(w, r, 404, "review thread not found")
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	repo, err := s.repositoryForView(r.Context(), repoID, user)
	if err != nil {
		f := normalizeError(err)
		fail(w, r, f.status, f.message)
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	if !repo.PullsEnabled {
		fail(w, r, 404, "review thread not found")
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	pull, found, err := s.readMergePull(r.Context(), repoID, pullID)
	if err != nil || !found {
		fail(w, r, 404, "review thread not found")
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	row, found, err := s.readSuggestionThread(r.Context(), pullID, threadID)
	if err != nil || !found {
		fail(w, r, 404, "review thread not found")
		return "", nil, mergePullRecord{}, suggestionThread{}, false
	}
	return user, repo, pull, row, true
}

func (s *Server) eligibleSuggestion(ctx context.Context, repo *repository, pull mergePullRecord, row suggestionThread) bool {
	mirror, err := s.isMirrorResolution(ctx, pull.ID)
	return err == nil && !mirror && repo.PullsEnabled && !repo.Archived && s.lore != nil && s.remote != "" &&
		repo.LoreRepositoryID != nil && validLoreRemoteName(repo.LoreRemoteName) &&
		fullMergeHash(pull.SourceBranchID, 32) && pull.State == "open" && pull.MergeRevision == "" &&
		row.Side == "head" && fullMergeHash(row.Head, 64) && fullMergeHash(row.Base, 64) &&
		row.Head == pull.HeadRevision && row.Base == pull.BaseRevision
}

func (s *Server) getReviewSuggestion(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, row, ok := s.suggestionContext(w, r)
	if !ok {
		return
	}
	eligible := s.eligibleSuggestion(r.Context(), repo, pull, row)
	view, _ := s.canView(r.Context(), repo, user)
	write, _ := s.hasRepositoryPermission(r.Context(), repo, user, permPushRepository)
	exists := row.OriginalSHA != ""
	writeJSON(w, 200, suggestionView{exists, row.Replacement, eligible && !exists && row.AuthorID == user && view,
		eligible && exists && row.AppliedRevision == "" && write, row.AppliedRevision})
}

func (s *Server) createReviewSuggestion(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, row, ok := s.suggestionContext(w, r)
	if !ok {
		return
	}
	if view, err := s.canView(r.Context(), repo, user); err != nil || !view || row.AuthorID != user {
		fail(w, r, 403, "only the current review thread author can suggest a replacement")
		return
	}
	if !s.eligibleSuggestion(r.Context(), repo, pull, row) || row.OriginalSHA != "" {
		fail(w, r, 409, "this thread already has a suggestion or is not on the current source revision")
		return
	}
	var body struct {
		Replacement *string `json:"replacement"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, suggestionTextLimit*6+128))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || body.Replacement == nil || len(*body.Replacement) > suggestionTextLimit {
		fail(w, r, 422, "provide a replacement of up to 16 KiB")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	select {
	case mergePreparation <- struct{}{}:
		defer func() { <-mergePreparation }()
	default:
		fail(w, r, 503, "another native review operation is running")
		return
	}
	// Published inline threads already passed native hunk validation at
	// creation. Recheck the frozen file and exact line bounds below.
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, 503, "native repository unavailable")
		return
	}
	scratchRoot := s.mirrorWorkspace
	if scratchRoot == "" {
		scratchRoot = s.root
	}
	scratch, err := os.MkdirTemp(scratchRoot, ".suggestion-read-")
	if err != nil {
		fail(w, r, 503, "unable to prepare review suggestion")
		return
	}
	defer os.RemoveAll(scratch)
	token, err := s.accessToken(ctx, user)
	if err != nil || s.verifySuggestionFile(ctx, workspace, scratch, token, row) != nil {
		fail(w, r, 422, "this is not a supported native review text file")
		return
	}
	old, err := s.fileAtSuggestionPin(ctx, workspace, token, scratch, row.Head, row.Path, false)
	if err != nil {
		fail(w, r, 409, "could not read the original pinned file")
		return
	}
	if _, err := replaceSuggestion(old, row.StartLine, row.EndLine, *body.Replacement); err != nil {
		fail(w, r, 422, err.Error())
		return
	}
	result := s.orm.WithContext(ctx).Exec(`INSERT INTO pull_review_suggestions
		(thread_id,replacement,original_sha,prepared_revision,applied_revision)
		SELECT t.id, ?, ?, '', '' FROM pull_review_threads t
		JOIN pull_requests p ON p.id=t.pull_id JOIN repositories r ON r.id=p.repository_id
		JOIN users u ON u.id=t.author_id AND u.suspended=FALSE
		WHERE t.id=? AND t.author_id=? AND t.side='head' AND p.id=? AND r.id=?
		  AND r.archived=FALSE AND r.pulls_enabled=TRUE AND p.state='open'
		  AND COALESCE(p.merge_revision,'')='' AND p.base_revision=t.base AND p.head_revision=t.head
		  AND NOT EXISTS (SELECT 1 FROM pull_review_suggestions g WHERE g.thread_id=t.id)
		  AND `+repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "u.id")+``,
		*body.Replacement, suggestionDigest(old), row.ID, user, pull.ID, repo.ID)
	if result.Error != nil || result.RowsAffected != 1 {
		fail(w, r, 409, "the pull request changed or the suggestion is already present")
		return
	}
	write, _ := s.hasRepositoryPermission(ctx, repo, user, permPushRepository)
	writeJSON(w, 201, suggestionView{Exists: true, Replacement: *body.Replacement, CanApply: write})
}

func (s *Server) suggestionScratch() string {
	return filepath.Join(s.root, ".sourcelab-suggestions")
}

func (s *Server) applyReviewSuggestion(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, row, ok := s.suggestionContext(w, r)
	if !ok {
		return
	}
	if write, err := s.hasRepositoryPermission(r.Context(), repo, user, permPushRepository); err != nil || !write {
		fail(w, r, 403, "repository write access is required to apply a suggestion")
		return
	}
	if row.AppliedRevision != "" {
		writeJSON(w, 200, suggestionView{Exists: true, Replacement: row.Replacement, AppliedRevision: row.AppliedRevision})
		return
	}
	if !s.eligibleSuggestion(r.Context(), repo, pull, row) || !fullMergeHash(row.OriginalSHA, 64) {
		fail(w, r, 409, "the suggestion is unavailable or the reviewed source is stale")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	select {
	case mergePreparation <- struct{}{}:
		defer func() { <-mergePreparation }()
	default:
		fail(w, r, 503, "another native review operation is running")
		return
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		fail(w, r, 503, "native repository unavailable")
		return
	}
	token, err := s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, 503, "native Lore credential unavailable")
		return
	}
	tip, err := s.suggestionBranchTip(ctx, workspace, token, pull.SourceBranchID)
	if err != nil {
		fail(w, r, 503, "could not verify the current native source")
		return
	}
	if row.PreparedRevision != "" && !fullMergeHash(row.PreparedRevision, 64) {
		fail(w, r, 409, "invalid prepared suggestion")
		return
	}
	if tip != row.Head {
		if s.confirmedSuggestion(ctx, workspace, token, tip, pull, row) {
			s.finishSuggestion(w, r, row)
		} else {
			if row.PreparedRevision != "" {
				_ = os.RemoveAll(filepath.Join(s.suggestionScratch(), row.ID+"-"+row.PreparedRevision))
			}
			fail(w, r, 409, "the native source branch changed; this suggestion cannot be applied")
		}
		return
	}
	if row.PreparedRevision == "" {
		if err := os.MkdirAll(s.suggestionScratch(), 0o700); err != nil {
			fail(w, r, 503, "native suggestion scratch is unavailable")
			return
		}
		scratch, err := os.MkdirTemp(s.suggestionScratch(), "prepare-")
		if err != nil {
			fail(w, r, 503, "native suggestion scratch is unavailable")
			return
		}
		defer os.RemoveAll(scratch)
		revision, dir, err := s.makeSuggestionCandidate(ctx, repo, pull, row, workspace, token, scratch)
		if err != nil {
			fail(w, r, 409, "could not prepare this exact replacement; no push was attempted")
			return
		}
		dest := filepath.Join(s.suggestionScratch(), row.ID+"-"+revision)
		if ctx.Err() != nil || os.Rename(dir, dest) != nil {
			fail(w, r, 503, "could not retain the verified replacement")
			return
		}
		var admitted bool
		claimErr := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			// Serialize recording the native publication receipt with pull
			// deletion, using the same pull row fence as merge admission.
			if err := tx.Exec("UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", pull.ID, repo.ID).Error; err != nil {
				return err
			}
			claim := tx.Exec(`UPDATE pull_review_suggestions SET prepared_revision=?
			WHERE thread_id=? AND prepared_revision='' AND applied_revision='' AND EXISTS (
			SELECT 1 FROM pull_requests WHERE id=? AND repository_id=? AND base_revision=? AND head_revision=?
				AND source_branch_id=? AND state='open' AND COALESCE(merge_revision,'')='' AND `+mergeRepoPermission+`)
			`, revision, row.ID, pull.ID, repo.ID, row.Base, row.Head, pull.SourceBranchID, user)
			admitted = claim.RowsAffected == 1
			return claim.Error
		})
		if claimErr != nil || !admitted {
			if claimErr == nil {
				_ = os.RemoveAll(dest)
			}
			fail(w, r, 409, "the review changed while preparing the suggestion")
			return
		}
		row.PreparedRevision = revision
	}

	dir := filepath.Join(s.suggestionScratch(), row.ID+"-"+row.PreparedRevision)
	if !mergeCloneMatches(dir, repo) || !s.verifySuggestionCandidate(ctx, dir, row.PreparedRevision, row) {
		fail(w, r, 409, "the prepared suggestion no longer verifies; no push was attempted")
		return
	}
	events, err := s.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(events, pull.SourceBranchID, row.PreparedRevision) {
		fail(w, r, 409, "the prepared checkout lost its exact source pin")
		return
	}
	token, err = s.accessToken(ctx, user)
	if err != nil {
		fail(w, r, 503, "native Lore credential unavailable")
		return
	}
	tip, err = s.suggestionBranchTip(ctx, workspace, token, pull.SourceBranchID)
	if err != nil || tip != row.Head {
		fail(w, r, 409, "the native source branch changed before the push")
		return
	}
	var allowed bool
	err = s.orm.WithContext(ctx).Raw(`SELECT `+mergeRepoPermission+` FROM pull_requests
		WHERE id=? AND repository_id=? AND base_revision=? AND head_revision=? AND source_branch_id=?
		AND state='open' AND COALESCE(merge_revision,'')='' AND EXISTS (
			SELECT 1 FROM pull_review_suggestions WHERE thread_id=? AND prepared_revision=? AND applied_revision='')`,
		user, pull.ID, repo.ID, row.Base, row.Head, pull.SourceBranchID, row.ID, row.PreparedRevision).Row().Scan(&allowed)
	if err != nil || !allowed {
		fail(w, r, 409, "the review or repository permissions changed before the push")
		return
	}
	// Never force or enable native fast-forward merge. A racing source
	// advance must reject this exact one-parent candidate.
	_ = s.runMirrorTransfer(ctx, dir, token, "push", pull.SourceBranchID)
	tip, err = s.suggestionBranchTip(ctx, workspace, token, pull.SourceBranchID)
	if err != nil || !s.confirmedSuggestion(ctx, workspace, token, tip, pull, row) {
		if err == nil && tip != row.Head {
			_ = os.RemoveAll(dir)
		}
		fail(w, r, 409, "Lore did not confirm this suggestion revision; retry to reconcile")
		return
	}
	s.finishSuggestion(w, r, row)
}

func (s *Server) confirmedSuggestion(ctx context.Context, workspace, token, tip string, pull mergePullRecord, row suggestionThread) bool {
	if row.PreparedRevision == "" {
		return false
	}
	if tip == row.PreparedRevision {
		return true
	}
	events, err := s.runMirrorLore(ctx, workspace, token, false, "--remote", "history",
		"--revision", pull.SourceBranchID+"@"+tip, "--only-branch", "100")
	if err != nil {
		return false
	}
	parent := tip
	for _, event := range events {
		if event.TagName != "revisionHistoryEntry" {
			continue
		}
		var native struct {
			Revision string
			Parent   [2]string
		}
		if json.Unmarshal(event.Data, &native) != nil || parent != native.Revision {
			return false
		}
		if native.Revision == row.PreparedRevision && native.Parent[0] == row.Head {
			return true
		}
		parent = native.Parent[0]
	}
	return false
}

func (s *Server) finishSuggestion(w http.ResponseWriter, r *http.Request, row suggestionThread) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	result := s.orm.WithContext(ctx).Exec(`UPDATE pull_review_suggestions SET applied_revision=?
		WHERE thread_id=? AND prepared_revision=? AND applied_revision=''`,
		row.PreparedRevision, row.ID, row.PreparedRevision)
	if result.Error != nil || result.RowsAffected != 1 {
		fail(w, r, 503, "Lore confirmed the suggestion; retry to record it safely")
		return
	}
	_ = os.RemoveAll(filepath.Join(s.suggestionScratch(), row.ID+"-"+row.PreparedRevision))
	writeJSON(w, 200, suggestionView{Exists: true, Replacement: row.Replacement, AppliedRevision: row.PreparedRevision})
}
