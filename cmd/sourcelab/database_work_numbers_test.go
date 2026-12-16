package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Run inside the existing SQLite/PostgreSQL/MySQL/MariaDB job with the same
// migrated database, using independently opened application connections.
func databaseMatrixWorkNumbers(t *testing.T, db, competingDB *sql.DB, handlers [2]http.Handler, cookies []*http.Cookie, repositoryID, ownerID string) {
	t.Helper()
	ctx := t.Context()
	const stamp = "2026-12-01T12:00:00Z"
	legacyID := uuid.NewString()
	if _, err := db.Exec(`INSERT INTO issues (id,repository_id,author_id,title,body,state,created_at)
		VALUES (?,?,?,'Legacy work','Retained content','open',?)`, legacyID, repositoryID, ownerID, stamp); err != nil {
		t.Fatal(err)
	}
	// This existing work table already has other unnumbered fixture data.
	// Replaying startup twice must assign both and leave their IDs unchanged.
	for range 2 {
		if err := store.Migrate(ctx, db); err != nil {
			t.Fatalf("number migration: %v", err)
		}
	}
	var baselineIssue, baselinePull, legacyNumber int64
	if err := db.QueryRow("SELECT last_issue_number,last_pull_request_number FROM repositories WHERE id=?", repositoryID).Scan(&baselineIssue, &baselinePull); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT work_number FROM issues WHERE id=?", legacyID).Scan(&legacyNumber); err != nil || legacyNumber < 1 {
		t.Fatalf("missing migrated issue ordinal: %d %v", legacyNumber, err)
	}

	pools := [2]*gorm.DB{}
	for i, pool := range [2]*sql.DB{db, competingDB} {
		var err error
		pools[i], err = store.OpenGORMFromDB(pool)
		if err != nil {
			t.Fatal(err)
		}
	}
	type result struct {
		number int64
		kind   store.RepositoryWorkKind
		err    error
	}
	const writers = 12
	start := make(chan struct{})
	results := make(chan result, writers*2)
	for i := range writers {
		go func() {
			<-start
			request := httptest.NewRequest(http.MethodPost, "/api/v1/repos/"+repositoryID+"/issues", strings.NewReader(fmt.Sprintf(`{"title":"Concurrent issue %d","body":"numbered"}`, i)))
			request.Header.Set("Content-Type", "application/json")
			request.Header.Set("Origin", "http://localhost:8080")
			for _, cookie := range cookies {
				request.AddCookie(cookie)
				if cookie.Name == "sourcelab_csrf" {
					request.Header.Set("X-CSRF-Token", cookie.Value)
				}
			}
			response := httptest.NewRecorder()
			handlers[i%2].ServeHTTP(response, request)
			var issue struct {
				Number int64 `json:"number"`
			}
			err := json.Unmarshal(response.Body.Bytes(), &issue)
			if response.Code != http.StatusCreated {
				err = fmt.Errorf("issue creation status %d: %s", response.Code, response.Body.String())
			}
			results <- result{issue.Number, store.IssueNumber, err}
		}()
		go func() {
			<-start
			var number int64
			err := pools[i%2].WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				var err error
				number, err = store.ReserveRepositoryWorkNumber(tx, repositoryID, store.PullRequestNumber)
				if err != nil {
					return err
				}
				return tx.Exec(`INSERT INTO pull_requests (id,repository_id,work_number,author_id,title,description,state,source_branch,target_branch,created_at,updated_at)
					VALUES (?,?,?,?,'Concurrent pull','','open','topic','main',?,?)`, uuid.NewString(), repositoryID, number, ownerID, stamp, stamp).Error
			})
			results <- result{number, store.PullRequestNumber, err}
		}()
	}
	close(start)
	seen := map[store.RepositoryWorkKind]map[int64]bool{store.IssueNumber: {}, store.PullRequestNumber: {}}
	for range writers * 2 {
		got := <-results
		if got.err != nil {
			t.Error(got.err)
			continue
		}
		if seen[got.kind][got.number] {
			t.Errorf("duplicate number %d for kind %d", got.number, got.kind)
		}
		seen[got.kind][got.number] = true
	}
	for kind, baseline := range map[store.RepositoryWorkKind]int64{store.IssueNumber: baselineIssue, store.PullRequestNumber: baselinePull} {
		for n := baseline + 1; n <= baseline+writers; n++ {
			if !seen[kind][n] {
				t.Errorf("missing number %d for kind %d", n, kind)
			}
		}
	}
}
