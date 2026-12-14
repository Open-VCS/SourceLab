package issueapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
)

const teamBoardPageSize = 60

type teamBoardCard struct {
	boardCard
	RepositoryOwner string `json:"repository_owner"`
	RepositorySlug  string `json:"repository_slug"`
}

type teamBoardPage struct {
	Cards   []teamBoardCard `json:"cards"`
	HasMore bool            `json:"has_more"`
}

const teamBoardMembership = `SELECT 1 FROM memberships m JOIN users u ON u.id=m.user_id
 WHERE m.user_id=? AND m.team_id=? AND u.suspended=FALSE`

func (s *sqlStore) readTeamBoard(ctx context.Context, team, actor string, offset int) (teamBoardPage, error) {
	db := s.orm.WithContext(ctx)
	var allowed int
	if err := db.Raw(teamBoardMembership, actor, team).Row().Scan(&allowed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return teamBoardPage{}, errNotFound
		}
		return teamBoardPage{}, err
	}
	// Apply membership and repository visibility again in the same statement
	// that reads card data; neither membership nor a public board grants new access.
	type cardRow struct {
		Card                            boardCard `gorm:"embedded"`
		RepositoryOwner, RepositorySlug string
	}
	var rows []cardRow
	err := db.Table("issue_board_cards c").
		Select("c.issue_id, i.title, i.state, c.lane, c.position, repo_owner.username AS repository_owner, r.slug AS repository_slug").
		Joins("JOIN repositories r ON r.id=c.repository_id").
		Joins("JOIN issues i ON i.repository_id=r.id AND i.id=c.issue_id").
		Joins("JOIN projects p ON p.id=r.project_id").
		Joins("JOIN users repo_owner ON repo_owner.id=r.owner_id").
		Where("p.team_id=? AND r.issues_enabled=TRUE AND r.provisioning_state='active'", team).
		Where("EXISTS ("+teamBoardMembership+")", actor, team).
		Where("(r.visibility='public' OR "+boardGrant(permViewRepository)+")", actor).
		Order("c.position, r.id, c.issue_id").Limit(teamBoardPageSize + 1).Offset(offset).Scan(&rows).Error
	if err != nil {
		return teamBoardPage{}, err
	}
	cards := make([]teamBoardCard, 0, len(rows))
	for _, row := range rows {
		cards = append(cards, teamBoardCard{row.Card, row.RepositoryOwner, row.RepositorySlug})
	}
	more := len(cards) > teamBoardPageSize
	if more {
		cards = cards[:teamBoardPageSize]
	}
	return teamBoardPage{Cards: cards, HasMore: more}, nil
}

func registerTeamIssueBoard(mux *http.ServeMux, s *sqlStore, userID func(*http.Request) (string, error)) {
	h := &handler{userID: userID}
	mux.HandleFunc("GET /api/v1/teams/{team_id}/issue-board", func(w http.ResponseWriter, r *http.Request) {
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
		p, err := parsePagination(r)
		if err != nil || p.page > 10000 {
			writeError(w, http.StatusBadRequest, "invalid page")
			return
		}
		result, err := s.readTeamBoard(r.Context(), team, actor, (p.page-1)*teamBoardPageSize)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}
