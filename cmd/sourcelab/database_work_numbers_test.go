package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/issueintake"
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
	createIssue := func(handlerIndex int, title string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/repos/"+repositoryID+"/issues", strings.NewReader(fmt.Sprintf(`{"title":%q,"body":"numbered"}`, title)))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", "http://localhost:8080")
		for _, cookie := range cookies {
			request.AddCookie(cookie)
			if cookie.Name == "sourcelab_csrf" {
				request.Header.Set("X-CSRF-Token", cookie.Value)
			}
		}
		response := httptest.NewRecorder()
		handlers[handlerIndex].ServeHTTP(response, request)
		return response
	}
	for i := range writers {
		go func() {
			<-start
			response := createIssue(i%2, fmt.Sprintf("Concurrent issue %d", i))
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

	// Changes made through another pool must be visible to new admissions;
	// neither policy may consume a number or leave a partial issue behind.
	// The Team-setting update and issue creation use a real database here.
	for _, policy := range []struct {
		label, change, message string
	}{
		{"Team", `UPDATE teams SET pause_new_issues=? WHERE id=(
			SELECT p.team_id FROM repositories r JOIN projects p ON p.id=r.project_id WHERE r.id=?
		)`, "A team owner has paused new issues"},
		{"repository", "UPDATE repositories SET pause_new_issues=? WHERE id=?", "A repository administrator has paused new issues"},
	} {
		if _, err := db.ExecContext(ctx, policy.change, true, repositoryID); err != nil {
			t.Fatal(err)
		}
		response := createIssue(1, "Blocked by "+policy.label+" policy")
		if _, err := db.ExecContext(ctx, policy.change, false, repositoryID); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), policy.message) {
			t.Errorf("%s issue pause not enforced: %d %s", policy.label, response.Code, response.Body.String())
		}
		var counter int64
		if err := db.QueryRowContext(ctx, "SELECT last_issue_number FROM repositories WHERE id=?", repositoryID).Scan(&counter); err != nil {
			t.Fatal(err)
		}
		if counter != baselineIssue+writers {
			t.Errorf("%s issue pause consumed a number: %d != %d", policy.label, counter, baselineIssue+writers)
		}
		var written int
		if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issues WHERE repository_id=? AND title=?", repositoryID, "Blocked by "+policy.label+" policy").Scan(&written); err != nil {
			t.Fatal(err)
		}
		if written != 0 {
			t.Errorf("%s issue pause left %d issue rows", policy.label, written)
		}
	}

	if pools[0].Dialector.Name() == "mysql" {
		t.Run("admission detects a changed Team before a reservation", func(t *testing.T) {
			databaseMatrixMovedIssueScope(t, db, competingDB, repositoryID, stamp)
		})
	}

}

// Insert a controlled cross-connection move between the initial Team lookup
// and the repository write fence without needing sleeps or server privileges.
func databaseMatrixMovedIssueScope(t *testing.T, db, competingDB *sql.DB, repositoryID, stamp string) {
	t.Helper()
	ctx := t.Context()
	var sourceProject string
	if err := db.QueryRowContext(ctx, "SELECT project_id FROM repositories WHERE id=?", repositoryID).Scan(&sourceProject); err != nil {
		t.Fatal(err)
	}
	destinationTeam, destinationProject := uuid.NewString(), uuid.NewString()
	if _, err := db.ExecContext(ctx, `INSERT INTO teams (id,slug,name,created_at,pause_new_issues)
		VALUES (?,'matrix-paused-intake','Paused Intake',?,TRUE)`, destinationTeam, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO projects (id,team_id,slug,name,created_at)
		VALUES (?,?,'matrix-paused-intake','Paused Intake',?)`, destinationProject, destinationTeam, stamp); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := competingDB.ExecContext(context.Background(), "UPDATE repositories SET project_id=? WHERE id=?", sourceProject, repositoryID); err != nil {
			t.Errorf("restore synthetic repository Team: %v", err)
		}
	})
	probe, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	moved := false
	if err := probe.Callback().Raw().Before("gorm:raw").Register("matrix-move-repository-before-fence", func(tx *gorm.DB) {
		if moved || !strings.HasPrefix(tx.Statement.SQL.String(), "UPDATE repositories SET id=id WHERE id=") {
			return
		}
		moveCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
		defer cancel()
		_, err := competingDB.ExecContext(moveCtx, "UPDATE repositories SET project_id=? WHERE id=?", destinationProject, repositoryID)
		if err != nil {
			_ = tx.AddError(fmt.Errorf("move synthetic repository before the write fence: %w", err))
			return
		}
		moved = true
	}); err != nil {
		t.Fatal(err)
	}

	err = probe.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return issueintake.LockAdmission(tx, repositoryID)
	}, issueintake.AdmissionOptions(probe)...)
	if !moved || !errors.Is(err, issueintake.ErrAdmissionTeamChanged) {
		t.Fatalf("admission did not reject the move to a paused Team: moved=%t, err=%v", moved, err)
	}
}
