// Package teamreadapi manages explicitly selected read-only reporting grants.
// Neither its bearer nor its issuing user is installed as a session principal.
package teamreadapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const (
	Prefix          = "sl_team_report_"
	maxRepositories = 20
	maxLifetime     = 90
	maxActive       = 16
	maxRetained     = 64
)

type scope uint8

const (
	repositoriesRead scope = 1 << iota
	issuesRead
)

var scopes = []struct {
	name string
	bit  scope
}{
	{"team:repositories:read", repositoriesRead},
	{"team:issues:read", issuesRead},
}

func parseScopes(names []string) (scope, bool) {
	var out scope
	for _, name := range names {
		var bit scope
		for _, candidate := range scopes {
			if candidate.name == name {
				bit = candidate.bit
				break
			}
		}
		if bit == 0 || out&bit != 0 {
			return 0, false
		}
		out |= bit
	}
	return out, out != 0
}

func (s scope) names() []string {
	out := make([]string, 0, len(scopes))
	for _, claim := range scopes {
		if s&claim.bit != 0 {
			out = append(out, claim.name)
		}
	}
	return out
}

type ReadFunc func(http.ResponseWriter, *http.Request, string)

type Options struct {
	User                 func(*http.Request) (string, error)
	AuthError            func(http.ResponseWriter, error)
	Policy               func(http.ResponseWriter, *http.Request, string) bool
	ListIssues, GetIssue ReadFunc
}

type Server struct {
	db      *gorm.DB
	options Options
	now     func() time.Time
}

func Register(mux *http.ServeMux, db *gorm.DB, options Options) *Server {
	s := &Server{db: db, options: options, now: time.Now}
	const root = "/api/v1/teams/{team_id}/access-tokens"
	mux.HandleFunc("GET "+root, s.list)
	mux.HandleFunc("POST "+root, s.issue)
	mux.HandleFunc("GET "+root+"/repositories", s.choices)
	mux.HandleFunc("DELETE "+root+"/{token_id}", s.revoke)
	mux.HandleFunc("DELETE "+root+"/{token_id}/repositories/{repo_id}", s.revokeGrant)
	return s
}

type failure struct {
	status  int
	message string
}

var (
	errAuthority  = &failure{http.StatusForbidden, "Current Team owner access is required."}
	errRepository = &failure{http.StatusNotFound, "A selected repository is not an eligible repository in this Team."}
	errToken      = &failure{http.StatusNotFound, "Team reporting token not found."}
	errQuota      = &failure{http.StatusConflict, "Revoke an active token before issuing another. This Team can have 16 active reporting tokens."}
	errRotate     = &failure{http.StatusConflict, "This token is no longer active; choose the repositories again to issue a new token."}
)

func (f *failure) Error() string { return f.message }

func sendFailure(w http.ResponseWriter, err error) {
	var f *failure
	if errors.As(err, &f) {
		httpjson.WriteError(w, f.status, f.message)
	} else {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Team reporting tokens are temporarily unavailable.")
	}
}

func quiet(db *gorm.DB, ctx context.Context) *gorm.DB {
	return db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
}

func owners(db *gorm.DB, team, actor string) *gorm.DB {
	return db.Table("memberships AS m").
		Joins("JOIN teams team ON team.id=m.team_id").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("team.id=? AND u.id=? AND m.role='owner'", team, actor)
}

func owner(db *gorm.DB, team, actor string, lock bool) (string, error) {
	var row struct{ ID string }
	q := owners(db, team, actor).Select("m.id")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", errAuthority
	}
	return row.ID, err
}

func (s *Server) management(w http.ResponseWriter, r *http.Request) (team, actor string, ok bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	team = r.PathValue("team_id")
	if !opaquebearer.ValidID(team) {
		sendFailure(w, errAuthority)
		return "", "", false
	}
	actor, err := s.options.User(r)
	if err != nil {
		s.options.AuthError(w, err)
		return "", "", false
	}
	if actor == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "Sign in to manage Team reporting tokens.")
		return "", "", false
	}
	if s.db == nil {
		sendFailure(w, errors.New("no store"))
		return "", "", false
	}
	return team, actor, true
}

// Start with writes on both authority rows: that also works on SQLite and
// serializes issuer changes with Team membership and suspension transactions.
func (s *Server) mutate(ctx context.Context, team, actor string, change func(*gorm.DB, string) error) error {
	db := quiet(s.db, ctx)
	if _, err := owner(db, team, actor, false); err != nil {
		return err
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", team).Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE users SET id=id WHERE id=?", actor).Error; err != nil {
			return err
		}
		membership, err := owner(tx, team, actor, true)
		if err != nil {
			return err
		}
		return change(tx, membership)
	})
}

type repoChoice struct {
	ID         string `json:"id"`
	Slug       string `json:"slug"`
	Project    string `json:"project"`
	Visibility string `json:"visibility"`
}

type repoRow struct {
	Choice    repoChoice `gorm:"embedded"`
	ProjectID string
	NativeID  string
}

const repoColumns = "r.id, r.slug, p.slug AS project, r.visibility, r.project_id, r.lore_repository_id AS native_id"

// Apply exact Team membership and current repository admin rights even to public
// candidates; public visibility must never count as delegation authority.
func eligibleRepositories(db *gorm.DB, team, actor string) *gorm.DB {
	return db.Table("repositories AS r").Joins("JOIN projects p ON p.id=r.project_id").
		Joins("JOIN memberships membership ON membership.team_id=p.team_id AND membership.role='owner'").
		Joins("JOIN users actor ON actor.id=membership.user_id AND actor.suspended=FALSE AND actor.id=?", actor).
		Where("p.team_id=? AND r.archived=FALSE AND r.provisioning_state='active' AND r.lore_repository_id<>''", team).
		Where(repositoryacl.Canonical.SQL(repositoryacl.AdministerRepository, "r", "actor.id"))
}
