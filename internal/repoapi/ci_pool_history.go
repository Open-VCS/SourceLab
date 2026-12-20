package repoapi

import (
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
)

const ciPoolHistoryPageSize = 30

type ciPoolHistoryPage struct {
	Items          []ciPoolRunView `json:"items"`
	Before         string          `json:"next_before,omitempty"`
	DispatchPaused bool            `json:"dispatch_paused,omitempty"`
}

func (s *Server) listCIPoolRuns(w http.ResponseWriter, r *http.Request) {
	s.writeCIPoolHistory(w, r, false)
}

func (s *Server) listCIPoolRunHistory(w http.ResponseWriter, r *http.Request) {
	s.writeCIPoolHistory(w, r, true)
}

func (s *Server) writeCIPoolHistory(w http.ResponseWriter, r *http.Request, paged bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	query := cijob.PoolRunListing(statusDB(s.orm, r.Context()), time.Now().Unix()).
		Where("repository_id=?", repo.ID)
	if before := r.URL.Query().Get("before"); before != "" && paged {
		created, id, valid := parseCIPoolHistoryCursor(before)
		if !valid {
			fail(w, r, http.StatusBadRequest, "invalid pipeline history cursor")
			return
		}
		query = query.Where("(created < ? OR (created = ? AND id < ?))", created, created, id)
	}
	rows := make([]cijob.PoolRun, 0, ciPoolHistoryPageSize+1)
	if err := query.Order("created DESC,id DESC").Limit(ciPoolHistoryPageSize + 1).Find(&rows).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not list manual pipelines")
		return
	}
	page := ciPoolHistoryPage{DispatchPaused: s.ciRunnerClaimsPaused()}
	if len(rows) > ciPoolHistoryPageSize {
		rows = rows[:ciPoolHistoryPageSize]
		last := rows[len(rows)-1]
		page.Before = base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(last.Created, 10) + ":" + last.ID))
	}
	page.Items = make([]ciPoolRunView, len(rows))
	for i, row := range rows {
		page.Items[i] = ciPoolRunFrom(row)
	}
	if paged {
		writeJSON(w, http.StatusOK, page)
		return
	}
	// Retain the array shape for existing clients, bounded to the latest page.
	writeJSON(w, http.StatusOK, page.Items)
}

func parseCIPoolHistoryCursor(value string) (int64, string, bool) {
	if len(value) > 72 {
		return 0, "", false
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return 0, "", false
	}
	stamp, id, found := strings.Cut(string(decoded), ":")
	created, err := strconv.ParseInt(stamp, 10, 64)
	return created, id, found && err == nil && created >= 0 && created <= 253402300799 && isUUID(id)
}
