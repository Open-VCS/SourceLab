package main

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/personalapi"
	"github.com/Open-VCS/SourceLab/internal/repoapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func registerPersonalAPITokens(mux *http.ServeMux, db *sql.DB, manager *instanceconfig.Manager, webUser func(*http.Request) (string, error),
	repos *repoapi.Server, issues *issueapi.RepositoryReads) func(http.Handler) http.Handler {
	orm, _ := store.OpenGORMFromDB(db)
	server := personalapi.Register(mux, orm, webUser, authapi.WriteError, repoapi.CanIssuePersonalAPIRead,
		func(tx *gorm.DB, actor, repo, action string) error {
			return tx.Create(&store.RepositoryAuditEvent{ID: uuid.NewString(), RepositoryID: repo,
				ActorID: actor, Action: action, OccurredAt: time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")}).Error
		})
	return func(next http.Handler) http.Handler {
		return server.WrapReads(next, personalapi.Reads{
			Repository: repos.ReadPersonalAPIRepository, PullRequests: repos.ReadPersonalAPIPulls,
			Issues: issues.List, Issue: issues.Get,
		}, func(w http.ResponseWriter, r *http.Request, actor string) bool {
			policy := manager.WebPolicy()
			if policy.Required {
				return checkWebPolicy(w, r, orm, actor, policy.Revision)
			}
			return true
		})
	}
}
