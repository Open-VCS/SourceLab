package workqueue

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/Open-VCS/VersionLab/internal/pullversion"
)

const pullVersionPageSize = 30

func (h handler) comparisonVersions(w http.ResponseWriter, r *http.Request) {
	user := h.signedIn(w, r)
	if user == "" {
		return
	}
	pull := r.PathValue("id")
	query := r.URL.Query()
	var before int64
	if raw, specified := query["before"]; specified {
		if len(raw) == 1 {
			before, _ = strconv.ParseInt(raw[0], 10, 64)
		}
		if before < 1 {
			writeError(w, http.StatusBadRequest, "before must be a positive comparison version")
			return
		}
	}
	if _, err := threadGrant(r.Context(), h.db, user, pull); errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	} else if err != nil {
		internalError(w, err)
		return
	}

	// Recheck visibility in the row query. A concurrent permission change
	// between the two reads cannot disclose otherwise inaccessible pins.
	where := " WHERE v.pull_id=? AND EXISTS (SELECT 1 " + pullViewerScope + " AND work.id = v.pull_id)"
	args := []any{pull, user, user, user, user}
	if before != 0 {
		where += " AND v.version_number < ?"
		args = append(args, before)
	}
	args = append(args, pullVersionPageSize+1)
	rows, err := h.db.QueryContext(r.Context(), `SELECT v.version_number, v.base_revision, v.head_revision, v.reason, v.recorded_at
		FROM pull_comparison_versions v`+where+" ORDER BY v.version_number DESC LIMIT ?", args...)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	result := struct {
		Versions   []pullversion.Version `json:"versions"`
		NextBefore int64                 `json:"next_before,omitempty"`
	}{Versions: []pullversion.Version{}}
	for rows.Next() {
		var v pullversion.Version
		if err := rows.Scan(&v.Number, &v.Base, &v.Head, &v.Reason, &v.RecordedAt); err != nil {
			internalError(w, err)
			return
		}
		result.Versions = append(result.Versions, v)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	if len(result.Versions) > pullVersionPageSize {
		result.Versions = result.Versions[:pullVersionPageSize]
		result.NextBefore = result.Versions[len(result.Versions)-1].Number
	}
	writeJSON(w, http.StatusOK, result)
}
