package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func verifyRepositoryWorkPages(t *testing.T, db *sql.DB, handler http.Handler, cookies []*http.Cookie, repositoryID, ownerID string) {
	t.Helper()
	// One timestamp and reverse insertion force both repository lists to use
	// their explicit ID tie-break rather than any incidental insertion order.
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	for i := 26; i >= 1; i-- {
		state := "closed"
		if i == 26 {
			state = "open"
		}
		title := fmt.Sprintf("Database numbered fixture %02d", i)
		id := fmt.Sprintf("98100000-0000-4000-8000-%012d", i)
		if _, err := db.ExecContext(t.Context(), `INSERT INTO issues
			(id,repository_id,author_id,title,body,state,created_at) VALUES (?,?,?,?,'',?,?)`,
			id, repositoryID, ownerID, title, state, stamp); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(t.Context(), `INSERT INTO pull_requests
			(id,repository_id,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
			VALUES (?,?,?,?,'',?,'topic','main',?,?)`,
			id, repositoryID, ownerID, title, state, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, route := range []string{"issues", "pulls"} {
		request := func(query string) *httptest.ResponseRecorder {
			t.Helper()
			r := httptest.NewRequest(http.MethodGet, "/api/v1/repos/"+repositoryID+"/"+route+query, nil)
			for _, cookie := range cookies {
				r.AddCookie(cookie)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, r)
			return rr
		}
		for _, parser := range []struct {
			query               string
			size, number, count int
			first               string
		}{
			{"?state=closed&q=numbered", 20, 1, 20, "Database numbered fixture 01"},
			{"?state=closed&q=numbered&page=2", 20, 2, 5, "Database numbered fixture 21"},
			{"?state=closed&q=numbered&page=9", 20, 9, 0, ""},
		} {
			var result struct {
				Items []struct{ Title string }
				Total int
				Page  int
				Size  int `json:"per_page"`
				Pages int `json:"total_pages"`
			}
			rr := request(parser.query)
			err := json.Unmarshal(rr.Body.Bytes(), &result)
			if rr.Code != http.StatusOK || err != nil || len(result.Items) != parser.count || result.Items == nil ||
				result.Total != 25 || result.Page != parser.number || result.Size != parser.size || result.Pages != 2 ||
				(parser.count > 0 && result.Items[0].Title != parser.first) {
				t.Errorf("%s %s: %d %s (%v)", route, parser.query, rr.Code, rr.Body.String(), err)
			}
		}
	}

	// The same portable matrix runs the global query and its absent-page totals
	// on SQLite, PostgreSQL, MySQL and MariaDB.
	for _, kind := range []string{"issue", "pull"} {
		for _, tc := range []struct{ page, count int }{{2, 6}, {9, 0}} {
			r := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/v1/search/work?kind=%s&q=Database+numbered+fixture&page=%d", kind, tc.page), nil)
			for _, cookie := range cookies {
				r.AddCookie(cookie)
			}
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, r)
			var result struct {
				Items       []struct{ Title, Href string }
				Total, Page int
				Pages       int `json:"total_pages"`
			}
			err := json.Unmarshal(rr.Body.Bytes(), &result)
			if rr.Code != http.StatusOK || err != nil || result.Items == nil || len(result.Items) != tc.count ||
				result.Total != 26 || result.Page != tc.page || result.Pages != 2 ||
				(tc.count > 0 && (result.Items[0].Title != "Database numbered fixture 21" || result.Items[0].Href == "")) {
				t.Errorf("global %s page %d: %d %s (%v)", kind, tc.page, rr.Code, rr.Body.String(), err)
			}
		}
	}
}
