package repoapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	labelBotPrefix     = "sl_issue_bot_"
	maxActiveLabelBots = 16
	maxSavedLabelBots  = 64
	maxLabelBotDays    = 90
)

var validLabelBotName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

var (
	errLabelBotCredential = &apiError{http.StatusUnauthorized, "A current label bot key is required."}
	errLabelBotTarget     = &apiError{http.StatusNotFound, "An allowed issue and label were not found in the selected repository."}
	errLabelBotNotReady   = &apiError{http.StatusConflict, "Label bots require an active, unarchived Lore repository with issues enabled."}
	errLabelBotReadOnly   = &apiError{http.StatusForbidden, "This SourceLab instance is read-only."}
)

// LabelBotCapabilityRoute is an exact method-and-path exception to the browser
// gate. The matching handler never consumes any browser or native credentials.
func LabelBotCapabilityRoute(r *http.Request) bool {
	if r.Method != http.MethodPut {
		return false
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v1/repos/")
	parts := strings.SplitN(path, "/", 7)
	return ok && len(parts) == 6 && parts[1] == "automation" && parts[2] == "issues" && parts[4] == "labels" &&
		opaquebearer.ValidID(parts[0]) && opaquebearer.ValidID(parts[3]) && opaquebearer.ValidID(parts[5])
}

func (s *Server) registerLabelBots(mux *http.ServeMux) {
	if s.orm == nil {
		return
	}
	const repo = "/api/v1/repos/{repo_id}"
	mux.HandleFunc("GET "+repo+"/label-bots", s.listLabelBots)
	mux.HandleFunc("POST "+repo+"/label-bots", s.createLabelBot)
	mux.HandleFunc("DELETE "+repo+"/label-bots/{bot_id}", s.revokeLabelBot)
	mux.HandleFunc("PUT "+repo+"/automation/issues/{issue_id}/labels/{label_id}", s.addBotIssueLabel)
}

type labelBotView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	LabelID   string `json:"label_id"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
	RevokedAt int64  `json:"revoked_at"`
}

func presentLabelBot(bot store.IssueLabelBot) labelBotView {
	return labelBotView{bot.ID, bot.Name, bot.LabelID, bot.CreatedAt, bot.ExpiresAt, bot.RevokedAt}
}

func eligibleLabelBotRepo(repo *repository) bool {
	return repo.isUserVisible() && !repo.Archived && repo.IssuesEnabled &&
		repo.LoreRepositoryID != nil && *repo.LoreRepositoryID != ""
}

func labelBotDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

func labelBotError(w http.ResponseWriter, r *http.Request, err error) {
	var api *apiError
	if errors.As(err, &api) {
		if api.status == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Bearer realm="SourceLab label bots"`)
		}
		fail(w, r, api.status, api.message)
		return
	}
	fail(w, r, http.StatusServiceUnavailable, "Label bots are temporarily unavailable. Retry the request.")
}

// Every bot write begins on the repository row. This shares the write boundary
// with canonical repository settings and ACL changes and also serializes writes
// under SQLite, which does not implement SELECT FOR UPDATE.
func (s *Server) labelBotTransaction(ctx context.Context, repoID string, change func(*Server, *repository) error) error {
	if s.configuration.ReadOnlyMode() {
		return errLabelBotReadOnly
	}
	db := labelBotDB(ctx, s.orm)
	var options []*sql.TxOptions
	if db.Dialector.Name() == "mysql" {
		options = append(options, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE repositories SET id=id WHERE id=?", repoID).Error; err != nil {
			return err
		}
		scoped := &Server{orm: tx}
		repo, err := scoped.findRepository(ctx, repoID)
		if err != nil {
			return err
		}
		if repo == nil || !repo.isUserVisible() {
			return &apiError{http.StatusNotFound, "repository not found"}
		}
		return change(scoped, repo)
	}, options...)
}

// A bot is a separate actor, but its issuing administrator must still be
// active, hold a current explicit administration grant and accept live terms.
// Locking the authority records keeps suspension and membership updates from
// crossing a successful mutation. Collaborators share the repo writer lock.
func (s *Server) labelBotSponsor(scoped *Server, repo *repository, actor string) (bool, error) {
	ctx := scoped.orm.Statement.Context
	var user userRow
	err := scoped.orm.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
		Where("id=? AND suspended=FALSE", actor).Take(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if actor != repo.OwnerID {
		team, err := scoped.projectOrg(ctx, repo.ProjectID)
		if err != nil {
			return false, err
		}
		var locked membershipRow
		err = scoped.orm.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
			Where("team_id=? AND user_id=?", team, actor).Take(&locked).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	}
	if ok, err := scoped.canAdmin(ctx, repo, actor); err != nil || !ok {
		return ok, err
	}
	policy := s.configuration.WebPolicy()
	if policy.Required {
		return authapi.HasWebPolicyAcceptance(ctx, scoped.orm, actor, policy.Revision)
	}
	return true, nil
}

func (s *Server) listLabelBots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var rows []store.IssueLabelBot
	if err := labelBotDB(r.Context(), s.orm).Select("id", "name", "label_id", "created_at", "expires_at", "revoked_at").
		Where("repository_id=?", repo.ID).Order("created_at DESC, id DESC").Limit(maxSavedLabelBots).Find(&rows).Error; err != nil {
		labelBotError(w, r, err)
		return
	}
	items := make([]labelBotView, 0, len(rows))
	for _, row := range rows {
		items = append(items, presentLabelBot(row))
	}
	writeJSON(w, http.StatusOK, struct {
		Items     []labelBotView `json:"items"`
		CanCreate bool           `json:"can_create"`
		ReadOnly  bool           `json:"read_only"`
		MaxDays   int            `json:"max_expiry_days"`
	}{items, eligibleLabelBotRepo(repo) && !s.configuration.ReadOnlyMode(), s.configuration.ReadOnlyMode(), maxLabelBotDays})
}

func (s *Server) createLabelBot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var in struct {
		Name    string `json:"name"`
		LabelID string `json:"label_id"`
		Expires int    `json:"expires_in_days"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, http.StatusBadRequest, "Invalid label bot request.")
		return
	}
	if !validLabelBotName.MatchString(in.Name) || !opaquebearer.ValidID(in.LabelID) || in.Expires < 1 || in.Expires > maxLabelBotDays {
		fail(w, r, http.StatusUnprocessableEntity, "Choose an existing label, a name of 1–48 lowercase letters, digits, hyphens or underscores, and an expiry of 1–90 days.")
		return
	}
	id, secret, digest, err := opaquebearer.Issue(labelBotPrefix)
	if err != nil {
		labelBotError(w, r, err)
		return
	}
	record := store.IssueLabelBot{ID: id, RepositoryID: repo.ID, IssuerID: actor,
		Name: in.Name, LabelID: in.LabelID, Digest: digest}
	err = s.labelBotTransaction(r.Context(), repo.ID, func(tx *Server, current *repository) error {
		if ok, err := s.labelBotSponsor(tx, current, actor); err != nil {
			return err
		} else if !ok {
			return &apiError{http.StatusForbidden, "Current repository administration authority is required."}
		}
		if !eligibleLabelBotRepo(current) {
			return errLabelBotNotReady
		}
		if err := issueapi.LockRepositoryLabel(tx.orm, current.ID, in.LabelID); err != nil {
			if errors.Is(err, issueapi.ErrExactIssueNotFound) {
				return errLabelBotTarget
			}
			return err
		}
		record.NativeID = *current.LoreRepositoryID
		record.CreatedAt = time.Now().Unix()
		record.ExpiresAt = record.CreatedAt + int64(in.Expires)*86400
		if err := trimLabelBotHistory(tx.orm, record); err != nil {
			return err
		}
		if err := tx.orm.Create(&record).Error; err != nil {
			return err
		}
		return appendRepositoryAudit(tx.orm, actor, current.ID, "create_label_bot")
	})
	if err != nil {
		labelBotError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		labelBotView
		Token string `json:"token"`
	}{presentLabelBot(record), secret})
}

func trimLabelBotHistory(db *gorm.DB, pending store.IssueLabelBot) error {
	active := func() *gorm.DB {
		return db.Model(&store.IssueLabelBot{}).Where("repository_id=? AND revoked_at=0 AND expires_at>?", pending.RepositoryID, pending.CreatedAt)
	}
	var count int64
	if err := active().Count(&count).Error; err != nil {
		return err
	}
	if count >= maxActiveLabelBots {
		return &apiError{http.StatusConflict, "Revoke an active bot before creating another. A repository can have up to 16 active label bots."}
	}
	if err := active().Where("name=?", pending.Name).Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return &apiError{http.StatusConflict, "An active label bot already uses that name."}
	}
	if err := db.Model(&store.IssueLabelBot{}).Where("repository_id=?", pending.RepositoryID).Count(&count).Error; err != nil {
		return err
	}
	if count < maxSavedLabelBots {
		return nil
	}
	var expired []string
	if err := db.Model(&store.IssueLabelBot{}).Where("repository_id=? AND (revoked_at>0 OR expires_at<=?)", pending.RepositoryID, pending.CreatedAt).
		Order("created_at, id").Limit(int(count)-maxSavedLabelBots+1).Pluck("id", &expired).Error; err != nil {
		return err
	}
	return db.Where("repository_id=? AND id IN ?", pending.RepositoryID, expired).Delete(&store.IssueLabelBot{}).Error
}

func (s *Server) revokeLabelBot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("bot_id")
	if !opaquebearer.ValidID(id) {
		fail(w, r, http.StatusNotFound, "Label bot not found.")
		return
	}
	err := s.labelBotTransaction(r.Context(), repo.ID, func(tx *Server, current *repository) error {
		if ok, err := s.labelBotSponsor(tx, current, actor); err != nil {
			return err
		} else if !ok {
			return &apiError{http.StatusForbidden, "Current repository administration authority is required."}
		}
		var row store.IssueLabelBot
		err := tx.orm.Select("id", "revoked_at").Where("repository_id=? AND id=?", current.ID, id).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{http.StatusNotFound, "Label bot not found."}
		}
		if err != nil || row.RevokedAt != 0 {
			return err
		}
		if err := tx.orm.Model(&row).UpdateColumn("revoked_at", time.Now().Unix()).Error; err != nil {
			return err
		}
		return appendRepositoryAudit(tx.orm, actor, current.ID, "revoke_label_bot")
	})
	if err != nil {
		labelBotError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func activeLabelBot(db *gorm.DB, repo, id, key string) (store.IssueLabelBot, error) {
	var row store.IssueLabelBot
	err := db.Where("repository_id=? AND id=? AND revoked_at=0 AND expires_at>?", repo, id, time.Now().Unix()).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !opaquebearer.Matches(key, row.Digest)) {
		return store.IssueLabelBot{}, errLabelBotCredential
	}
	return row, err
}

func (s *Server) addBotIssueLabel(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	headers := r.Header.Values("Authorization")
	if !LabelBotCapabilityRoute(r) || len(headers) != 1 {
		labelBotError(w, r, errLabelBotCredential)
		return
	}
	scheme, key, found := strings.Cut(headers[0], " ")
	id, valid := opaquebearer.Parse(labelBotPrefix, key)
	if !found || !strings.EqualFold(scheme, "Bearer") || !valid {
		labelBotError(w, r, errLabelBotCredential)
		return
	}
	if r.ContentLength != 0 || r.URL.RawQuery != "" {
		fail(w, r, http.StatusBadRequest, "The label bot request does not accept a body or query parameters.")
		return
	}
	repoID, issueID, labelID := r.PathValue("repo_id"), r.PathValue("issue_id"), r.PathValue("label_id")
	ctx := r.Context()
	if _, err := activeLabelBot(labelBotDB(ctx, s.orm), repoID, id, key); err != nil {
		labelBotError(w, r, err)
		return
	}
	err := s.labelBotTransaction(ctx, repoID, func(tx *Server, repo *repository) error {
		bot, err := activeLabelBot(tx.orm, repoID, id, key)
		if err != nil {
			return err
		}
		if !eligibleLabelBotRepo(repo) || bot.NativeID != *repo.LoreRepositoryID {
			return errLabelBotCredential
		}
		if ok, err := s.labelBotSponsor(tx, repo, bot.IssuerID); err != nil {
			return err
		} else if !ok {
			return errLabelBotCredential
		}
		if labelID != bot.LabelID {
			return errLabelBotTarget
		}
		changed, err := issueapi.AddBotIssueLabel(tx.orm, repoID, issueID, labelID)
		if errors.Is(err, issueapi.ErrExactIssueNotFound) {
			return errLabelBotTarget
		}
		if err != nil || !changed {
			return err
		}
		return writeRepositoryAudit(tx.orm, store.RepositoryAuditEvent{
			RepositoryID: repoID, ActorID: bot.ID, ActorKind: "bot", ActorLabel: bot.Name,
			Action: "apply_bot_issue_label", IssueID: &issueID, LabelID: &labelID,
		})
	})
	if err != nil {
		labelBotError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
