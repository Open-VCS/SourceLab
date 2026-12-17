package teamreadapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type summary struct {
	ID           string       `json:"id"`
	Name         string       `json:"name"`
	Scopes       []string     `json:"scopes"`
	Repositories []repoChoice `json:"repositories"`
	IssuerID     string       `json:"issuer_id"`
	CreatedAt    int64        `json:"created_at"`
	ExpiresAt    int64        `json:"expires_at"`
	RevokedAt    int64        `json:"revoked_at"`
}

func tokenSummary(t store.TeamReadToken, repos []repoChoice) summary {
	if repos == nil {
		repos = []repoChoice{}
	}
	return summary{t.ID, t.Name, scope(t.ScopeBits).names(), repos, t.UserID, t.CreatedAt, t.ExpiresAt, t.RevokedAt}
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	team, actor, ok := s.management(w, r)
	if !ok {
		return
	}
	db := quiet(s.db, r.Context())
	if _, err := owner(db, team, actor, false); err != nil {
		sendFailure(w, err)
		return
	}
	var records []store.TeamReadToken
	err := db.Select("id,name,user_id,scope_bits,created_at,expires_at,revoked_at").
		Where("team_id=?", team).Order("created_at DESC,id DESC").Limit(maxRetained).Find(&records).Error
	if err != nil {
		sendFailure(w, err)
		return
	}
	items := make([]summary, 0, len(records))
	if len(records) == 0 {
		httpjson.WriteJSON(w, http.StatusOK, items)
		return
	}
	ids := make([]string, 0, len(records))
	for _, rec := range records {
		ids = append(ids, rec.ID)
	}
	var rows []struct {
		Choice  repoChoice `gorm:"embedded"`
		TokenID string
	}
	err = eligibleRepositories(db, team, actor).
		Joins("JOIN team_read_grants g ON g.repository_id=r.id AND g.project_id=p.id AND g.native_id=r.lore_repository_id").
		Where("g.token_id IN ?", ids).Select(repoColumns + ", g.token_id").Order("r.slug ASC,r.id ASC").Scan(&rows).Error
	if err != nil {
		sendFailure(w, err)
		return
	}
	grants := make(map[string][]repoChoice, len(records))
	for _, row := range rows {
		grants[row.TokenID] = append(grants[row.TokenID], row.Choice)
	}
	for _, rec := range records {
		items = append(items, tokenSummary(rec, grants[rec.ID]))
	}
	httpjson.WriteJSON(w, http.StatusOK, items)
}

func (s *Server) choices(w http.ResponseWriter, r *http.Request) {
	team, actor, ok := s.management(w, r)
	if !ok {
		return
	}
	db := quiet(s.db, r.Context())
	if _, err := owner(db, team, actor, false); err != nil {
		sendFailure(w, err)
		return
	}
	const limit = 20
	candidates := eligibleRepositories(db, team, actor).Select(repoColumns).Order("r.id ASC").Limit(limit + 1)
	term, after := strings.TrimSpace(r.URL.Query().Get("q")), r.URL.Query().Get("after")
	if len(term) > 100 || !utf8.ValidString(term) || strings.ContainsRune(term, 0) || after != "" && !opaquebearer.ValidID(after) {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid repository search or page cursor.")
		return
	}
	if term != "" {
		pattern := worksearch.Pattern(term)
		candidates = candidates.Where("(LOWER(r.slug) LIKE ? ESCAPE '!' OR LOWER(p.slug) LIKE ? ESCAPE '!')", pattern, pattern)
	}
	if after != "" {
		candidates = candidates.Where("r.id>?", after)
	}
	result := struct {
		Items []repoChoice `json:"items"`
		Next  string       `json:"next_after"`
	}{Items: make([]repoChoice, 0, limit)}
	if err := candidates.Scan(&result.Items).Error; err != nil {
		sendFailure(w, err)
		return
	}
	if len(result.Items) > limit {
		result.Items = result.Items[:limit]
		result.Next = result.Items[limit-1].ID
	}
	httpjson.WriteJSON(w, http.StatusOK, result)
}

type issueRequest struct {
	Name         string   `json:"name"`
	Repositories []string `json:"repository_ids"`
	Scopes       []string `json:"scopes"`
	Days         int      `json:"expires_in_days"`
	ReplaceID    string   `json:"replace_token_id,omitempty"`
}

func (s *Server) issue(w http.ResponseWriter, r *http.Request) {
	team, actor, ok := s.management(w, r)
	if !ok {
		return
	}
	var in issueRequest
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid Team reporting token request.")
		return
	}
	bits, valid := parseScopes(in.Scopes)
	in.Name = strings.TrimSpace(in.Name)
	if !valid || in.Name == "" || utf8.RuneCountInString(in.Name) > 100 || strings.ContainsFunc(in.Name, unicode.IsControl) ||
		in.Days < 1 || in.Days > maxLifetime || len(in.Repositories) < 1 || len(in.Repositories) > maxRepositories ||
		in.ReplaceID != "" && !opaquebearer.ValidID(in.ReplaceID) {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "Provide a name, 1 to 20 existing repositories, read scopes, and a lifetime from 1 to 90 days.")
		return
	}
	slices.Sort(in.Repositories)
	for i, id := range in.Repositories {
		if !opaquebearer.ValidID(id) || i > 0 && in.Repositories[i-1] == id {
			httpjson.WriteError(w, http.StatusUnprocessableEntity, "Choose up to 20 distinct repository IDs.")
			return
		}
	}
	id, secret, digest, err := opaquebearer.Issue(Prefix)
	if err != nil {
		sendFailure(w, err)
		return
	}
	now := s.now().UTC()
	rec := store.TeamReadToken{ID: id, TeamID: team, UserID: actor, Name: in.Name, ScopeBits: uint8(bits), Digest: digest,
		CreatedAt: now.Unix(), ExpiresAt: now.AddDate(0, 0, in.Days).Unix()}
	registered := make([]repoChoice, 0, len(in.Repositories))
	err = s.mutate(r.Context(), team, actor, func(tx *gorm.DB, membership string) error {
		// Archive and transfers invalidate grants under the same repository lock.
		for _, repo := range in.Repositories {
			if err := tx.Exec("UPDATE repositories SET id=id WHERE id=? AND project_id IN (SELECT id FROM projects WHERE team_id=?)", repo, team).Error; err != nil {
				return err
			}
		}
		var rows []repoRow
		if err := eligibleRepositories(tx, team, actor).Clauses(clause.Locking{Strength: "UPDATE"}).Where("r.id IN ?", in.Repositories).Select(repoColumns).Order("r.id ASC").Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) != len(in.Repositories) {
			return errRepository
		}
		for i, row := range rows {
			if row.Choice.ID != in.Repositories[i] {
				return errRepository
			}
		}

		if in.ReplaceID != "" {
			old, err := managedToken(tx, team, in.ReplaceID)
			if err != nil {
				return err
			}
			if old.RevokedAt != 0 || old.ExpiresAt <= now.Unix() {
				return errRotate
			}
			if err := revokeToken(tx, old, actor, now); err != nil {
				return err
			}
		}
		var active int64
		if err := tx.Model(&store.TeamReadToken{}).Where("team_id=? AND revoked_at=0 AND expires_at>?", team, now.Unix()).Count(&active).Error; err != nil {
			return err
		}
		if active >= maxActive {
			return errQuota
		}
		if err := prune(tx, team, now.Unix()); err != nil {
			return err
		}
		rec.MembershipID = membership
		if err := tx.Create(&rec).Error; err != nil {
			return err
		}
		grants := make([]store.TeamReadGrant, 0, len(rows))
		for _, row := range rows {
			grants = append(grants, store.TeamReadGrant{TokenID: id, RepositoryID: row.Choice.ID, ProjectID: row.ProjectID, NativeID: row.NativeID})
			registered = append(registered, row.Choice)
		}
		if err := tx.Create(&grants).Error; err != nil {
			return err
		}
		return audit(tx, actor, in.Repositories, "grant_team_reporting_token", now)
	})
	if err != nil {
		sendFailure(w, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusCreated, struct {
		summary
		Token string `json:"token"`
	}{tokenSummary(rec, registered), secret})
}

func prune(tx *gorm.DB, team string, now int64) error {
	var old []string
	if err := tx.Model(&store.TeamReadToken{}).
		Where("team_id=? AND (revoked_at<>0 OR expires_at<=?)", team, now).
		Order("created_at DESC,id DESC").Limit(maxRetained).Offset(maxRetained-maxActive-1).
		Pluck("id", &old).Error; err != nil {
		return err
	}
	if len(old) == 0 {
		return nil
	}
	return store.DeleteTeamReadTokenHistory(tx, team, old)
}

func managedToken(tx *gorm.DB, team, id string) (store.TeamReadToken, error) {
	var out store.TeamReadToken
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id,team_id,revoked_at,expires_at").Where("team_id=? AND id=?", team, id).Take(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (out.TeamID != team || out.ID != id) {
		return out, errToken
	}
	return out, err
}

func revokeToken(tx *gorm.DB, rec store.TeamReadToken, actor string, now time.Time) error {
	if rec.RevokedAt != 0 {
		return nil
	}
	result := tx.Model(&store.TeamReadToken{}).Where("id=? AND revoked_at=0", rec.ID).Update("revoked_at", now.Unix())
	if result.Error != nil || result.RowsAffected == 0 {
		return result.Error
	}
	var ids []string
	if err := tx.Model(&store.TeamReadGrant{}).Where("token_id=?", rec.ID).Pluck("repository_id", &ids).Error; err != nil {
		return err
	}
	return audit(tx, actor, ids, "revoke_team_reporting_token", now)
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	s.revokeSelected(w, r, false)
}

func (s *Server) revokeGrant(w http.ResponseWriter, r *http.Request) {
	s.revokeSelected(w, r, true)
}

func (s *Server) revokeSelected(w http.ResponseWriter, r *http.Request, single bool) {
	team, actor, ok := s.management(w, r)
	if !ok {
		return
	}
	id, repo := r.PathValue("token_id"), r.PathValue("repo_id")
	if !opaquebearer.ValidID(id) || single && !opaquebearer.ValidID(repo) {
		sendFailure(w, errToken)
		return
	}
	now := s.now().UTC()
	err := s.mutate(r.Context(), team, actor, func(tx *gorm.DB, _ string) error {
		rec, err := managedToken(tx, team, id)
		if err != nil {
			return err
		}
		if !single {
			return revokeToken(tx, rec, actor, now)
		}
		res := tx.Where("token_id=? AND repository_id=?", id, repo).Delete(&store.TeamReadGrant{})
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		return audit(tx, actor, []string{repo}, "revoke_team_reporting_grant", now)
	})
	if err != nil {
		sendFailure(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func audit(tx *gorm.DB, actor string, repos []string, action string, now time.Time) error {
	if len(repos) == 0 {
		return nil
	}
	rows := make([]store.RepositoryAuditEvent, 0, len(repos))
	for _, repo := range repos {
		rows = append(rows, store.RepositoryAuditEvent{ID: uuid.NewString(), RepositoryID: repo, ActorID: actor, Action: action,
			OccurredAt: now.UTC().Format("2006-01-02T15:04:05.000000000Z")})
	}
	return tx.Create(&rows).Error
}
