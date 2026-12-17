package personalapi

import (
	"errors"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"gorm.io/gorm"
)

// ReadFunc takes the token owner's ID explicitly. It is not a session resolver.
// The concrete read handler must continue to check repository ACLs and feature
// switches before returning any data.
type ReadFunc func(w http.ResponseWriter, r *http.Request, actor string)

type Reads struct {
	Repository, Issues, Issue, PullRequests ReadFunc
}

// WrapReads recognises the separate PAT credential family and dispatches
// only explicitly registered read routes. No cookie-authenticated routes
// receive a PAT identity. This wrapper goes outside the browser auth gate;
// the required web policy is checked after verifying the active PAT owner.
func (s *Server) WrapReads(next http.Handler, read Reads, checkPolicy func(http.ResponseWriter, *http.Request, string) bool) http.Handler {
	mux := http.NewServeMux()
	const root = "/api/v1/repos/{repo_id}"
	mux.HandleFunc("GET "+root, s.authorizeRead(RepositoryRead, read.Repository, checkPolicy))
	mux.HandleFunc("GET "+root+"/issues", s.authorizeRead(IssuesRead, read.Issues, checkPolicy))
	mux.HandleFunc("GET "+root+"/issues/{issue_id}", s.authorizeRead(IssuesRead, read.Issue, checkPolicy))
	mux.HandleFunc("GET "+root+"/pulls", s.authorizeRead(PullRequestsRead, read.PullRequests, checkPolicy))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Values("Authorization")
		personal := false
		for _, v := range header {
			personal = personal || strings.Contains(v, Prefix)
		}
		if !personal {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Method != http.MethodGet || len(header) != 1 || r.URL.EscapedPath() != r.URL.Path || path.Clean(r.URL.Path) != r.URL.Path {
			deny(w)
			return
		}
		_, pattern := mux.Handler(r)
		if pattern == "" {
			deny(w)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func deny(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	httpjson.WriteError(w, http.StatusUnauthorized, "Valid personal API token and scope required.")
}

func (s *Server) authorizeRead(scope Scope, read ReadFunc, policy func(http.ResponseWriter, *http.Request, string) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		repo := r.PathValue("repo_id")
		issue := r.PathValue("issue_id")
		scheme, raw, found := strings.Cut(r.Header.Get("Authorization"), " ")
		id, valid := opaquebearer.Parse(Prefix, raw)
		if !found || !strings.EqualFold(scheme, "Bearer") || !valid || !opaquebearer.ValidID(repo) ||
			(issue != "" && !opaquebearer.ValidID(issue)) {
			deny(w)
			return
		}
		if s.db == nil || read == nil || policy == nil {
			unavailable(w)
			return
		}
		var token Credential
		err := quiet(s.db, r.Context()).Table("personal_api_tokens AS t").
			Select("t.user_id, t.grants, t.digest").
			Joins("JOIN users u ON u.id=t.user_id AND u.suspended=?", false).
			Where("t.id=? AND t.repository_id=? AND t.revoked_at=0 AND t.expires_at>?", id, repo, time.Now().UTC().Unix()).
			Take(&token).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil &&
			(!opaquebearer.Matches(raw, token.Digest) || !token.Grants.allows(scope)) {
			deny(w)
			return
		}
		if err != nil {
			unavailable(w)
			return
		}
		if policy(w, r, token.UserID) {
			read(w, r, token.UserID)
		}
	}
}

func unavailable(w http.ResponseWriter) {
	httpjson.WriteError(w, http.StatusServiceUnavailable, "Personal API tokens are temporarily unavailable.")
}
