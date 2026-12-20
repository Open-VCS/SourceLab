package repoapi

import (
	"net/http"
)

type repositoryOpenCounts struct {
	Issues       *int64 `json:"open_issues"`
	PullRequests *int64 `json:"open_pull_requests"`
}

func (s *Server) repositoryNavigationCounts(w http.ResponseWriter, r *http.Request) {
	_, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	db := s.orm.WithContext(r.Context())
	var counts repositoryOpenCounts
	if repo.IssuesEnabled {
		var count int64
		if err := db.Table("issues").Where("repository_id = ? AND state = ?", repo.ID, "open").Count(&count).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to count open issues")
			return
		}
		counts.Issues = &count
	}
	if repo.PullsEnabled {
		var count int64
		if err := db.Table("pull_requests").Where("repository_id = ? AND state = ?", repo.ID, "open").Count(&count).Error; err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to count open pull requests")
			return
		}
		counts.PullRequests = &count
	}
	writeJSON(w, http.StatusOK, counts)
}
