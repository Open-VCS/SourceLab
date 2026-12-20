package main

import (
	"database/sql"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/authapi"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamreadapi"
)

func registerTeamReportingTokens(mux *http.ServeMux, db *sql.DB, manager *instanceconfig.Manager, user func(*http.Request) (string, error),
	issues *issueapi.RepositoryReads) func(http.Handler) http.Handler {
	orm, _ := store.OpenGORMFromDB(db)
	options := teamreadapi.Options{User: user, AuthError: authapi.WriteError,
		Policy: func(w http.ResponseWriter, r *http.Request, actor string) bool {
			policy := manager.WebPolicy()
			return !policy.Required || checkWebPolicy(w, r, orm, actor, policy.Revision)
		},
	}
	if issues != nil {
		options.ListIssues = issues.List
		options.GetIssue = issues.Get
	}
	return teamreadapi.Register(mux, orm, options).Wrap
}
