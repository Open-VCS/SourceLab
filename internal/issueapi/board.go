package issueapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const issueBoardLimit = 100

type boardCard struct {
	IssueID  string `json:"issue_id"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Lane     string `json:"lane"`
	Position int64  `json:"position"`
}

type boardStatus struct {
	Revision int64       `json:"revision"`
	Enabled  bool        `json:"enabled"`
	Archived bool        `json:"archived"`
	CanEdit  bool        `json:"can_edit"`
	Limit    int         `json:"limit"`
	Cards    []boardCard `json:"cards"`
}

type boardChange struct {
	Revision  *int64 `json:"revision"`
	Operation string `json:"operation"`
	IssueID   string `json:"issue_id"`
	Lane      string `json:"lane"`
}

// The tables, aliases and authorization predicates are fixed. Values and
// role sets are bound through GORM. Use the issue package's existing role
// map, including its compatible legacy collaborator aliases.
const boardActorAllows = `EXISTS (SELECT 1 FROM users actor WHERE actor.id = ? AND actor.suspended = FALSE
 AND (r.owner_id = actor.id OR EXISTS (
 SELECT 1 FROM repository_collaborators c WHERE c.repository_id = r.id AND c.user_id = actor.id AND c.role IN ?
 ) OR EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
 WHERE p.id = r.project_id AND m.user_id = actor.id AND m.role IN ?)))`

func boardRoleArgs(actor string, need permission) []any {
	var direct, membership []string
	for _, role := range []string{"read", "viewer", "write", "developer", "admin", "maintainer", "owner"} {
		if collaboratorAllows(role, need) {
			direct = append(direct, role)
		}
	}
	for _, role := range []string{"guest", "reporter", "developer", "maintainer", "owner"} {
		if roleAllows(role, need) {
			membership = append(membership, role)
		}
	}
	return []any{actor, direct, membership}
}

func (s *sqlStore) readBoard(ctx context.Context, repoID, actor string) (boardStatus, error) {
	type row struct {
		Revision                   int64
		Enabled, Archived, CanEdit bool
		Card                       boardCard `gorm:"embedded"`
	}
	args := boardRoleArgs(actor, permWriteRepository)
	args = append(args, repoID)
	args = append(args, boardRoleArgs(actor, permViewRepository)...)
	var rows []row
	err := s.orm.WithContext(ctx).Raw(`SELECT COALESCE(b.revision,0) AS revision, r.issues_enabled AS enabled, r.archived,
 (r.issues_enabled=TRUE AND r.archived=FALSE AND `+boardActorAllows+`) AS can_edit,
 COALESCE(i.id,'') AS issue_id, COALESCE(i.title,'') AS title, COALESCE(i.state,'') AS state,
 COALESCE(c.lane,'') AS lane, COALESCE(c.position,0) AS position
 FROM repositories r
 LEFT JOIN issue_boards b ON b.repository_id=r.id
 LEFT JOIN issue_board_cards c ON c.repository_id=r.id AND r.issues_enabled=TRUE
 LEFT JOIN issues i ON i.repository_id=r.id AND i.id=c.issue_id
 WHERE r.id=? AND r.provisioning_state='active' AND (r.visibility='public' OR `+boardActorAllows+`)
 ORDER BY c.lane, c.position, c.issue_id`, args...).Scan(&rows).Error
	if err != nil {
		return boardStatus{}, err
	}
	if len(rows) == 0 {
		return boardStatus{}, errNotFound
	}
	first := rows[0]
	out := boardStatus{Revision: first.Revision, Enabled: first.Enabled, Archived: first.Archived, CanEdit: first.CanEdit, Limit: issueBoardLimit, Cards: make([]boardCard, 0, len(rows))}
	for _, row := range rows {
		if row.Card.IssueID != "" {
			out.Cards = append(out.Cards, row.Card)
		}
	}
	return out, nil
}

var errBoardChanged = errors.New("The board or issue changed. Reload the board and try again.")
var errBoardLimit = errors.New("This board has 100 cards. Remove a card before adding another issue.")
var errBoardDuplicate = errors.New("This issue already has a card on the board.")

func validLane(lane string) bool {
	return lane == "todo" || lane == "in_progress" || lane == "done"
}

func validBoardChange(change boardChange) bool {
	if !validUUID(change.IssueID) || change.Revision == nil || *change.Revision < 0 {
		return false
	}
	switch change.Operation {
	case "add", "move":
		return validLane(change.Lane)
	case "up", "down", "remove":
		return change.Lane == ""
	default:
		return false
	}
}

func (s *sqlStore) changeBoard(ctx context.Context, repoID, actor string, change boardChange) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// A rollback also discards newly initialized boards. The version
		// claim locks this board and validates current ACL and issue scope.
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&slstore.IssueBoard{RepositoryID: repoID}).Error; err != nil {
			return err
		}
		binds := []any{repoID, *change.Revision, change.IssueID}
		binds = append(binds, boardRoleArgs(actor, permWriteRepository)...)
		res := tx.Exec(`UPDATE issue_boards SET revision=revision+1 WHERE repository_id=? AND revision=?
		 AND EXISTS (SELECT 1 FROM repositories r JOIN issues i ON i.repository_id=r.id AND i.id=?
		  WHERE r.id=issue_boards.repository_id AND r.provisioning_state='active'
		    AND r.issues_enabled=TRUE AND r.archived=FALSE AND `+boardActorAllows+`)`, binds...)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errBoardChanged
		}
		var issue issueRow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id=? AND repository_id=?", change.IssueID, repoID).Take(&issue).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errBoardChanged
		}
		if err != nil {
			return err
		}
		return applyBoardCard(tx, repoID, change)
	})
}

func boardCards(tx *gorm.DB, repoID string) *gorm.DB {
	return tx.Model(&slstore.IssueBoardCard{}).Where("repository_id=?", repoID)
}

func boardNextPosition(tx *gorm.DB, repoID, lane string) (int64, error) {
	var highest int64
	err := boardCards(tx, repoID).Where("lane=?", lane).Select("COALESCE(MAX(position),0)").Row().Scan(&highest)
	return highest + 1, err
}

func applyBoardCard(tx *gorm.DB, repoID string, change boardChange) error {
	var card slstore.IssueBoardCard
	err := boardCards(tx, repoID).Where("issue_id=?", change.IssueID).Take(&card).Error
	found := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	switch change.Operation {
	case "add":
		if found {
			return errBoardDuplicate
		}
		var count int64
		if err := boardCards(tx, repoID).Count(&count).Error; err != nil {
			return err
		}
		if count >= issueBoardLimit {
			return errBoardLimit
		}
		position, err := boardNextPosition(tx, repoID, change.Lane)
		if err != nil {
			return err
		}
		return tx.Create(&slstore.IssueBoardCard{RepositoryID: repoID, IssueID: change.IssueID, Lane: change.Lane, Position: position}).Error
	case "move":
		if !found || card.Lane == change.Lane {
			return errBoardChanged
		}
		position, err := boardNextPosition(tx, repoID, change.Lane)
		if err != nil {
			return err
		}
		return boardCards(tx, repoID).Where("issue_id=?", change.IssueID).Updates(map[string]any{"lane": change.Lane, "position": position}).Error
	case "remove":
		if !found {
			return errBoardChanged
		}
		return tx.Delete(&card).Error
	case "up", "down":
		if !found {
			return errBoardChanged
		}
		var neighbor slstore.IssueBoardCard
		q := boardCards(tx, repoID).Where("lane=?", card.Lane)
		if change.Operation == "up" {
			q = q.Where("position < ?", card.Position).Order("position DESC")
		} else {
			q = q.Where("position > ?", card.Position).Order("position ASC")
		}
		if err := q.Take(&neighbor).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errBoardChanged
			}
			return err
		}
		return boardCards(tx, repoID).Where("issue_id IN ?", []string{card.IssueID, neighbor.IssueID}).
			UpdateColumn("position", gorm.Expr("CASE WHEN issue_id=? THEN ? ELSE ? END", card.IssueID, neighbor.Position, card.Position)).Error
	default:
		return errBoardChanged
	}
}

func registerIssueBoard(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error)) {
	h := &handler{userID: userID}
	const path = "/api/v1/repos/{repo_id}/issue-board"
	read := func(w http.ResponseWriter, r *http.Request, actor string) (boardStatus, bool) {
		w.Header().Set("Cache-Control", "private, no-store")
		repo := r.PathValue("repo_id")
		if !validUUID(repo) {
			writeError(w, 422, "invalid repository ID")
			return boardStatus{}, false
		}
		result, err := s.readBoard(r.Context(), repo, actor)
		if err != nil {
			writeStoreError(w, err)
			return boardStatus{}, false
		}
		return result, true
	}
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		if result, ok := read(w, r, h.optionalCaller(r)); ok {
			writeJSON(w, 200, result)
		}
	})
	mux.HandleFunc("PATCH "+path, func(w http.ResponseWriter, r *http.Request) {
		actor, ok := h.authenticate(w, r)
		if !ok {
			return
		}
		var change boardChange
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&change) != nil || !errors.Is(decoder.Decode(new(any)), io.EOF) || !validBoardChange(change) {
			writeError(w, 422, "invalid issue board change")
			return
		}
		current, ok := read(w, r, actor)
		if !ok {
			return
		}
		if !current.Enabled || current.Archived {
			writeError(w, 409, "The board is unavailable for changes.")
			return
		}
		if !current.CanEdit {
			writeError(w, 403, "Repository write access is required to edit this board.")
			return
		}
		err := s.changeBoard(r.Context(), r.PathValue("repo_id"), actor, change)
		if err != nil {
			switch {
			case errors.Is(err, errBoardChanged), errors.Is(err, errBoardLimit), errors.Is(err, errBoardDuplicate):
				writeError(w, 409, err.Error())
			default:
				writeStoreError(w, err)
			}
			return
		}
		if result, ok := read(w, r, actor); ok {
			writeJSON(w, 200, result)
		}
	})
}
