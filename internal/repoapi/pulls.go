package repoapi

import (
	"encoding/json"
	"errors"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"
)

type pullBranch struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
	Latest   string `json:"latest"`
	Archived bool   `json:"archived"`
}

func (b pullBranch) label() string {
	if b.Category == "" {
		return b.Name
	}
	return b.Category + "/" + b.Name
}

func pullBranches(events []loreEvent) []pullBranch {
	branches := make([]pullBranch, 0)
	for _, event := range events {
		if event.TagName != "branchListEntry" {
			continue
		}
		var branch pullBranch
		if json.Unmarshal(event.Data, &branch) != nil || branch.Archived ||
			branch.ID == "" || branch.Name == "" || len(branch.label()) > 255 ||
			len(branch.Latest) != 64 || !isRevisionHash(branch.Latest) ||
			strings.Trim(branch.Latest, "0") == "" {
			continue
		}
		branches = append(branches, branch)
	}
	return branches
}

func (s *Server) pullAuthorRepository(w http.ResponseWriter, r *http.Request) (string, *repository, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, ok := s.caller(w, r, true)
	if !ok {
		return "", nil, false
	}
	if repoID := r.PathValue("repo_id"); !isUUID(repoID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return "", nil, false
	}
	repo, err := s.repositoryForView(r.Context(), r.PathValue("repo_id"), id)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return "", nil, false
	}
	canPush, err := s.hasRepositoryPermission(r.Context(), repo, id, permPushRepository)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to check repository permissions")
		return "", nil, false
	}
	if !canPush || !repo.PullsEnabled || repo.Archived || repo.ProvisioningState != "active" {
		fail(w, r, http.StatusForbidden, "pull requests cannot be created for this repository by this account")
		return "", nil, false
	}
	return id, repo, true
}

func (s *Server) readPullBranches(w http.ResponseWriter, r *http.Request, id string, repo *repository) ([]pullBranch, bool) {
	path, err := s.repositoryWorkspace(r.Context(), repo)
	if err != nil || !s.requireLore(w, r) {
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to open repository storage")
		}
		return nil, false
	}
	args := []string{"branch", "list"}
	offline := s.remote == ""
	if !offline {
		token, err := s.accessToken(r.Context(), id)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "native Lore credential unavailable")
			return nil, false
		}
		args = []string{"--remote", "branch", "list"}
		if token != "" {
			args = append([]string{"--access-token", token}, args...)
		}
	}
	events, err := s.runLore(r.Context(), path, offline, args...)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "unable to read the repository's Lore branches")
		return nil, false
	}
	return pullBranches(events), true
}

func (s *Server) listPullBranches(w http.ResponseWriter, r *http.Request) {
	id, repo, ok := s.pullAuthorRepository(w, r)
	if !ok {
		return
	}
	branches, ok := s.readPullBranches(w, r, id, repo)
	if ok {
		writeJSON(w, http.StatusOK, branches)
	}
}

// A deleted pull remains a receipt so an old browser retry cannot resurrect
// it; only a new request ID can create another pull for these branches.
func pullCreateReceipt(db *gorm.DB, id, repoID, actor string) (bool, error) {
	var states []string
	err := db.Table("pull_requests").Where("id=? AND repository_id=? AND author_id=?", id, repoID, actor).Pluck("state", &states).Error
	if err != nil || len(states) == 0 {
		return false, err
	}
	if states[0] == "deleted" {
		return false, &apiError{http.StatusConflict, "this request previously created a deleted pull request; start a new pull request"}
	}
	return true, nil
}

func (s *Server) createPull(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		Source      string `json:"source"`
		Target      string `json:"target"`
		Draft       bool   `json:"draft"`
		RequestID   string `json:"request_id"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 80<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&request); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "invalid pull request payload")
		return
	}
	request.Title = strings.TrimSpace(request.Title)
	if request.RequestID != "" && !isUUID(request.RequestID) {
		fail(w, r, http.StatusUnprocessableEntity, "request_id must be a UUID")
		return
	}
	if request.Title == "" || utf8.RuneCountInString(request.Title) > 255 ||
		len(request.Description) > 32000 || request.Source == "" || request.Target == "" || request.Source == request.Target {
		fail(w, r, http.StatusUnprocessableEntity, "provide a title and two different Lore branches")
		return
	}
	id, repo, ok := s.pullAuthorRepository(w, r)
	if !ok {
		return
	}

	pullID, now := uuid.NewString(), nowTimestamp()
	// These fields are immutable for a retry and scoped to the authenticated
	// actor and repository. The exact first committed request owns this ID.
	if request.RequestID != "" {
		pullID = uuid.NewSHA1(uuid.NameSpaceOID, []byte("sourcelab-web-pull:"+repo.ID+":"+id+":"+strings.ToLower(request.RequestID))).String()
		// A completed retry does not need to re-resolve current branch tips.
		found, err := pullCreateReceipt(s.orm.WithContext(r.Context()), pullID, repo.ID, id)
		if err != nil {
			var api *apiError
			if errors.As(err, &api) {
				fail(w, r, api.status, api.message)
			} else {
				fail(w, r, http.StatusInternalServerError, "unable to check the pull request")
			}
			return
		}
		if found {
			writeJSON(w, http.StatusOK, map[string]string{"id": pullID})
			return
		}
	}

	branches, ok := s.readPullBranches(w, r, id, repo)
	if !ok {
		return
	}
	var source, target pullBranch
	for _, branch := range branches {
		if branch.ID == request.Source {
			source = branch
		}
		if branch.ID == request.Target {
			target = branch
		}
	}
	var commitCount verifiedPullCommitCount
	var preflightErr error
	if source.ID == "" || target.ID == "" {
		preflightErr = &apiError{http.StatusUnprocessableEntity, "pick two available Lore branches with different revisions"}
	} else {
		commitCount, preflightErr = s.verifyNewPullCommits(r.Context(), repo, id, &source, &target)
	}
	if preflightErr != nil && request.RequestID == "" {
		api := normalizeError(preflightErr)
		fail(w, r, api.status, api.message)
		return
	}
	sendWebhook := s.nativePullHooks(r.Context(), repo)
	created := false
	err := s.orm.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		// Serialize keyed retries on DBs offering row locks. SQLite's
		// single writer also prevents a second commit.
		if request.RequestID != "" {
			var row repositoryRow
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", repo.ID).Take(&row).Error; err != nil {
				return err
			}
			if found, err := pullCreateReceipt(tx, pullID, repo.ID, id); err != nil || found {
				return err
			}
		}
		if preflightErr != nil {
			return preflightErr
		}
		number, err := slstore.ReserveRepositoryWorkNumber(tx, repo.ID, slstore.PullRequestNumber)
		if err != nil {
			return err
		}
		if err := s.admitPullCommitCount(tx, repo.ID, commitCount); err != nil {
			return err
		}
		// Recheck permission after native verification; observations do not
		// authorize writes after archive, deletion, or collaborator revocation.
		result := tx.Exec(`
			INSERT INTO pull_requests
				(id, repository_id, work_number, author_id, title, description, state, source_branch, target_branch, created_at, updated_at, base_revision, head_revision, source_branch_id, target_branch_id, draft)
			SELECT ?, r.id, ?, ?, ?, ?, 'open', ?, ?, ?, ?, ?, ?, ?, ?, ?
			FROM repositories r JOIN users actor ON actor.id=? AND actor.suspended=FALSE
			WHERE r.id = ? AND r.archived = FALSE AND r.pulls_enabled = TRUE AND r.provisioning_state = 'active'
				AND `+repositoryacl.Canonical.SQL(repositoryacl.PushRepository, "r", "actor.id")+`
		`, pullID, number, id, request.Title, request.Description, source.label(), target.label(), now, now, target.Latest, source.Latest, source.ID, target.ID, request.Draft, id, repo.ID)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{http.StatusForbidden, "repository permissions or settings changed"}
		}
		if err := pullversion.Start(tx, pullID, target.Latest, source.Latest, now); err != nil {
			return err
		}
		created = true
		if !sendWebhook {
			return nil
		}
		return s.enqueuePullWebhook(tx, repo, repositoryhook.PullOpened, repositoryhook.Pull{
			ID: pullID, Draft: request.Draft, SourceBranchID: source.ID, SourceRevision: source.Latest,
			TargetBranchID: target.ID, TargetRevision: target.Latest,
		})
	})
	if err != nil {
		var response *apiError
		if errors.As(err, &response) {
			fail(w, r, response.status, response.message)
		} else {
			fail(w, r, http.StatusInternalServerError, "unable to create the pull request")
		}
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, map[string]string{"id": pullID})
}
