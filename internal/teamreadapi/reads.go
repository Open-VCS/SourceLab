package teamreadapi

import (
	"errors"
	"net/http"
	"path"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

// Wrap exposes only the machine reporting endpoints. Bad or out-of-scope Team
// bearers never fall through to a signed-in or anonymous web code path.
func (s *Server) Wrap(next http.Handler) http.Handler {
	mux := http.NewServeMux()
	const root = "/api/v1/teams/{team_id}/automation/repos"
	mux.HandleFunc("GET "+root, s.read(repositoriesRead, nil))
	mux.HandleFunc("GET "+root+"/{repo_id}/issues", s.read(issuesRead, s.options.ListIssues))
	mux.HandleFunc("GET "+root+"/{repo_id}/issues/{issue_id}", s.read(issuesRead, s.options.GetIssue))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := r.Header.Values("Authorization")
		match := false
		for _, value := range headers {
			match = match || strings.Contains(value, Prefix)
		}
		_, pattern := mux.Handler(r)
		if !match && pattern == "" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if len(headers) != 1 || r.Method != http.MethodGet || r.URL.Path != r.URL.EscapedPath() || path.Clean(r.URL.Path) != r.URL.Path || pattern == "" {
			deny(w)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func deny(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	httpjson.WriteError(w, http.StatusUnauthorized, "A valid Team reporting token with the required scope is needed.")
}

func activeTokens(db *gorm.DB, team, id string, now int64) *gorm.DB {
	return db.Table("team_read_tokens AS credential").
		Joins("JOIN memberships m ON m.id=credential.membership_id AND m.team_id=credential.team_id AND m.user_id=credential.user_id AND m.role='owner'").
		Joins("JOIN teams team ON team.id=m.team_id").
		Joins("JOIN users issuer ON issuer.id=credential.user_id AND issuer.suspended=FALSE").
		Where("credential.id=? AND credential.team_id=? AND credential.revoked_at=0 AND credential.expires_at>?", id, team, now)
}

func (s *Server) read(need scope, issues ReadFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		team, repo, issue := r.PathValue("team_id"), r.PathValue("repo_id"), r.PathValue("issue_id")
		scheme, raw, found := strings.Cut(r.Header.Get("Authorization"), " ")
		id, valid := opaquebearer.Parse(Prefix, raw)
		if !found || !strings.EqualFold(scheme, "Bearer") || !valid || !opaquebearer.ValidID(team) ||
			(repo != "" && !opaquebearer.ValidID(repo)) || (issue != "" && !opaquebearer.ValidID(issue)) {
			deny(w)
			return
		}
		if s.db == nil || s.options.Policy == nil || need == issuesRead && issues == nil {
			sendFailure(w, errors.New("reporting unavailable"))
			return
		}
		db := quiet(s.db, r.Context())
		now := s.now().UTC().Unix()
		var token store.TeamReadToken
		err := activeTokens(db, team, id, now).Select("credential.id,credential.team_id,credential.user_id,credential.scope_bits,credential.digest").Take(&token).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (token.ID != id || token.TeamID != team || scope(token.ScopeBits)&need == 0 || !opaquebearer.Matches(raw, token.Digest)) {
			deny(w)
			return
		}
		if err != nil {
			sendFailure(w, err)
			return
		}
		if !s.options.Policy(w, r, token.UserID) {
			return
		}
		// Validate the exact current project, native ID and recorded selection
		// before either querying issue content or returning the limited roster.
		live := activeTokens(db, team, id, s.now().UTC().Unix()).Select("credential.id")
		grants := eligibleRepositories(db, team, token.UserID).
			Joins("JOIN team_read_grants g ON g.repository_id=r.id AND g.project_id=p.id AND g.native_id=r.lore_repository_id").
			Where("g.token_id IN (?)", live)
		if repo == "" {
			result := make([]repoChoice, 0, maxRepositories)
			if err := grants.Select(repoColumns).Order("r.slug ASC,r.id ASC").Limit(maxRepositories).Scan(&result).Error; err != nil {
				sendFailure(w, err)
				return
			}
			httpjson.WriteJSON(w, http.StatusOK, result)
			return
		}
		var row struct{ ID string }
		err = grants.Select("r.id").Where("r.id=?", repo).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && row.ID != repo {
			deny(w)
			return
		}
		if err != nil {
			sendFailure(w, err)
			return
		}
		issues(w, r, token.UserID)
	}
}
