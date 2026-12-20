package issueapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const projectBoardLimit = 100
const teamBoardOwner = teamBoardMembership + " AND m.role='owner'"

// issueCardPredicate only serves live issues within the board's team. The same
// repository ACL used by repository issue boards applies independently.
const issueCardScope = "r.provisioning_state='active' AND r.issues_enabled=TRUE"

type teamProjectBoardView struct {
	Revision    int64           `json:"revision"`
	CanEdit     bool            `json:"can_edit"`
	Limit       int             `json:"limit"`
	Unavailable int64           `json:"unavailable"`
	Cards       []teamBoardCard `json:"cards"`
}

var errProjectBoardOwner = errors.New("only active team owners can edit the project board")

func (s *sqlStore) readTeamProjectBoard(ctx context.Context, team, actor string) (teamProjectBoardView, error) {
	db := s.orm.WithContext(ctx)
	var result teamProjectBoardView
	q := db.Raw(`SELECT COALESCE(b.revision,0), EXISTS (`+teamBoardOwner+`)
 FROM teams t LEFT JOIN team_project_boards b ON b.team_id=t.id
 WHERE t.id=? AND EXISTS (`+teamBoardMembership+`)`, actor, team, team, actor, team)
	if err := q.Row().Scan(&result.Revision, &result.CanEdit); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return result, errNotFound
		}
		return result, err
	}
	type cardRow struct {
		Card                            boardCard `gorm:"embedded"`
		RepositoryOwner, RepositorySlug string
	}
	var rows []cardRow
	err := db.Table("team_project_board_cards c").
		Select("c.issue_id, i.title, i.state, c.lane, c.position, repo_owner.username AS repository_owner, r.slug AS repository_slug").
		Joins("JOIN repositories r ON r.id=c.repository_id").
		Joins("JOIN issues i ON i.repository_id=r.id AND i.id=c.issue_id").
		Joins("JOIN projects p ON p.id=r.project_id AND p.team_id=c.team_id").
		Joins("JOIN users repo_owner ON repo_owner.id=r.owner_id").
		Where("c.team_id=? AND "+issueCardScope, team).
		Where("EXISTS ("+teamBoardMembership+")", actor, team).
		Where("(r.visibility='public' OR "+boardGrant(permViewRepository)+")", actor).
		Order("c.position,c.issue_id").Limit(projectBoardLimit).Scan(&rows).Error
	if err != nil {
		return result, err
	}
	if result.CanEdit {
		err := projectBoardUnavailable(db, team, actor).Count(&result.Unavailable).Error
		if err != nil {
			return teamProjectBoardView{}, err
		}
	}

	result.Limit = projectBoardLimit
	result.Cards = make([]teamBoardCard, 0, len(rows))
	for _, row := range rows {
		result.Cards = append(result.Cards, teamBoardCard{row.Card, row.RepositoryOwner, row.RepositorySlug})
	}
	return result, nil
}

// Allow an owner to clear unavailable placements explicitly without seeing an
// issue ID, title or former repository. Inactive issues are not deleted here.
func projectBoardUnavailable(db *gorm.DB, team, actor string) *gorm.DB {
	return db.Model(&slstore.TeamProjectBoardCard{}).Where("team_id=?", team).
		Where("EXISTS ("+teamBoardOwner+")", actor, team).
		Where(`NOT EXISTS (SELECT 1 FROM issues i JOIN repositories r ON r.id=i.repository_id JOIN projects p ON p.id=r.project_id
		  WHERE i.id=team_project_board_cards.issue_id AND r.id=team_project_board_cards.repository_id AND p.team_id=? AND `+issueCardScope+
			" AND (r.visibility='public' OR "+boardGrant(permViewRepository)+"))", team, actor)
}

func (s *sqlStore) pruneTeamProjectBoard(ctx context.Context, team, actor string, revision int64) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
			return err
		}
		var allowed bool
		if err := tx.Raw("SELECT EXISTS ("+teamBoardOwner+")", actor, team).Row().Scan(&allowed); err != nil {
			return err
		}
		if !allowed {
			return errProjectBoardOwner
		}
		claim := tx.Model(&slstore.TeamProjectBoard{}).Where("team_id=? AND revision=?", team, revision).
			Where("EXISTS ("+teamBoardOwner+")", actor, team).
			UpdateColumn("revision", gorm.Expr("revision+1"))
		if claim.Error != nil {
			return claim.Error
		}
		if claim.RowsAffected != 1 {
			return errBoardChanged
		}
		prune := projectBoardUnavailable(tx, team, actor).Delete(&slstore.TeamProjectBoardCard{})
		if prune.Error != nil {
			return prune.Error
		}
		if prune.RowsAffected == 0 {
			return errBoardChanged
		}
		return nil
	})
}

func (s *sqlStore) changeTeamProjectBoard(ctx context.Context, team, actor string, change boardChange) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
			return err
		}
		var owner bool
		if err := tx.Raw("SELECT EXISTS ("+teamBoardOwner+")", actor, team).Row().Scan(&owner); err != nil {
			return err
		}
		if !owner {
			return errProjectBoardOwner
		}
		var repoID string
		err := tx.Raw(`SELECT r.id FROM issues i
 JOIN repositories r ON r.id=i.repository_id JOIN projects p ON p.id=r.project_id
 WHERE i.id=? AND p.team_id=? AND `+issueCardScope+" AND (r.visibility='public' OR "+boardGrant(permViewRepository)+")", change.IssueID, team, actor).Row().Scan(&repoID)
		if errors.Is(err, sql.ErrNoRows) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		// Lock the canonical issue row against removal before inserting its card.
		var issue issueRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=? AND repository_id=?", change.IssueID, repoID).Take(&issue).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errBoardChanged
			}
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&slstore.TeamProjectBoard{TeamID: team}).Error; err != nil {
			return err
		}
		guard := tx.Model(&slstore.TeamProjectBoard{}).Where("team_id=? AND revision=?", team, *change.Revision).
			Where("EXISTS ("+teamBoardOwner+")", actor, team).
			Where(`EXISTS (SELECT 1 FROM issues i JOIN repositories r ON r.id=i.repository_id JOIN projects p ON p.id=r.project_id
			  WHERE i.id=? AND r.id=? AND p.team_id=? AND `+issueCardScope+" AND (r.visibility='public' OR "+boardGrant(permViewRepository)+"))", change.IssueID, repoID, team, actor).
			UpdateColumn("revision", gorm.Expr("revision+1"))
		if guard.Error != nil {
			return guard.Error
		}
		if guard.RowsAffected != 1 {
			return errBoardChanged
		}
		cards := func() *gorm.DB { return tx.Model(&slstore.TeamProjectBoardCard{}).Where("team_id=?", team) }
		target := func() *gorm.DB { return cards().Where("issue_id=? AND repository_id=?", change.IssueID, repoID) }
		var existing int64
		if err := target().Count(&existing).Error; err != nil {
			return err
		}
		if change.Operation == "add" {
			if existing != 0 {
				return errBoardDuplicate
			}
			var count int64
			if err := cards().Count(&count).Error; err != nil {
				return err
			}
			if count >= projectBoardLimit {
				return errBoardLimit
			}
		} else if existing == 0 {
			return errBoardChanged
		}
		if change.Operation == "remove" {
			return target().Delete(&slstore.TeamProjectBoardCard{}).Error
		}
		var last int64
		if err := cards().Where("lane=?", change.Lane).Select("COALESCE(MAX(position),0)").Row().Scan(&last); err != nil {
			return err
		}
		if change.Operation == "move" {
			return target().UpdateColumns(map[string]any{"lane": change.Lane, "position": last + 1}).Error
		}
		return tx.Create(&slstore.TeamProjectBoardCard{TeamID: team, IssueID: change.IssueID, RepositoryID: repoID, Lane: change.Lane, Position: last + 1}).Error
	})
}

type teamProjectIssueCandidate struct {
	IssueID         string `json:"issue_id"`
	Title           string `json:"title"`
	RepositoryOwner string `json:"repository_owner"`
	RepositorySlug  string `json:"repository_slug"`
}

func (s *sqlStore) searchTeamProjectIssues(ctx context.Context, team, actor, query string) ([]teamProjectIssueCandidate, error) {
	db := s.orm.WithContext(ctx)
	var allowed bool
	if err := db.Raw("SELECT EXISTS ("+teamBoardOwner+")", actor, team).Row().Scan(&allowed); err != nil {
		return nil, err
	}
	if !allowed {
		return nil, errProjectBoardOwner
	}
	result := []teamProjectIssueCandidate{}
	like := worksearch.Pattern(query)
	err := db.Table("issues i").Select("i.id AS issue_id,i.title, repo_owner.username AS repository_owner,r.slug AS repository_slug").
		Joins("JOIN repositories r ON r.id=i.repository_id").
		Joins("JOIN projects p ON p.id=r.project_id").
		Joins("JOIN users repo_owner ON repo_owner.id=r.owner_id").
		Where("p.team_id=? AND "+issueCardScope, team).
		Where("EXISTS ("+teamBoardOwner+")", actor, team).
		Where("(r.visibility='public' OR "+boardGrant(permViewRepository)+")", actor).
		Where("LOWER(i.title) LIKE ? ESCAPE '!'", like).
		Where("NOT EXISTS (SELECT 1 FROM team_project_board_cards c WHERE c.team_id=? AND c.issue_id=i.id)", team).
		Order("i.title,i.id").Limit(30).Scan(&result).Error
	return result, err
}

func registerTeamProjectBoard(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error)) {
	h := &handler{userID: userID}
	handle := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		actor, ok := h.authenticate(w, r)
		if !ok {
			return
		}
		team := r.PathValue("team_id")
		if !validUUID(team) {
			writeStoreError(w, errNotFound)
			return
		}
		if r.Method == http.MethodPatch {
			var change boardChange
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
			d.DisallowUnknownFields()
			if d.Decode(&change) != nil || !errors.Is(d.Decode(new(any)), io.EOF) {
				writeError(w, http.StatusUnprocessableEntity, "invalid project board edit")
				return
			}
			var err error
			if change.Operation == "remove_unavailable" && change.Revision != nil && *change.Revision >= 0 && change.IssueID == "" && change.Lane == "" {
				err = s.pruneTeamProjectBoard(r.Context(), team, actor, *change.Revision)
			} else if validBoardChange(change) && change.Operation != "up" && change.Operation != "down" {
				err = s.changeTeamProjectBoard(r.Context(), team, actor, change)
			} else {
				writeError(w, http.StatusUnprocessableEntity, "choose add, move, remove, or remove_unavailable and supply the board revision")
				return
			}
			if err != nil {
				switch {
				case errors.Is(err, errProjectBoardOwner):
					writeError(w, http.StatusForbidden, err.Error())
				case errors.Is(err, errBoardChanged), errors.Is(err, errBoardDuplicate), errors.Is(err, errBoardLimit):
					writeError(w, http.StatusConflict, err.Error())
				default:
					writeStoreError(w, err)
				}
				return
			}
		}
		view, err := s.readTeamProjectBoard(r.Context(), team, actor)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, view)
	}
	const path = "/api/v1/teams/{team_id}/project-board"
	mux.HandleFunc("GET "+path, handle)
	mux.HandleFunc("PATCH "+path, handle)
	mux.HandleFunc("GET "+path+"/issues", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		actor, ok := h.authenticate(w, r)
		if !ok {
			return
		}
		team := r.PathValue("team_id")
		if !validUUID(team) {
			writeStoreError(w, errNotFound)
			return
		}
		query := strings.TrimSpace(r.URL.Query().Get("q"))
		if query == "" || len(query) > worksearch.MaxBytes {
			writeError(w, http.StatusBadRequest, "enter an issue title within 256 bytes")
			return
		}
		issues, err := s.searchTeamProjectIssues(r.Context(), team, actor, query)
		if errors.Is(err, errProjectBoardOwner) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, issues)
	})
}
