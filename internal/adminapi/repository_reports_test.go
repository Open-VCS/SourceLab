package adminapi

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Existing moderation records already contain a reviewer UUID. Test the
// authenticated API without migrating them or inventing a replacement actor.
func TestReportDecisionAttribution(t *testing.T) {
	env := newTestEnv(t)
	admin := env.register("reviewer", "reviewer@example.test", "fixture-admin-password")
	member := env.register("reporter", "reporter@example.test", "fixture-member-password")
	const queue = "/api/v1/admin/repository-reports"
	id := func(i int) string { return fmt.Sprintf("c593720e-65eb-42e5-9d49-%012d", i) }
	const timestamp = "2026-01-01T00:00:00.000000000Z"
	for i := 1; i <= reportPageSize+2; i++ {
		var reviewer, profileID, profileName, closed any
		repoID, repoPath := id(101), "example/repository"
		status := "resolved"
		reviewer, closed = admin.UserID, timestamp
		switch i {
		case 1:
			reviewer = nil // Existing record with missing attribution.
		case 2:
			reviewer = id(99) // Removed account.
		case reportPageSize + 1, reportPageSize + 2:
			status, reviewer, closed = "open", nil, nil
		}
		if i == reportPageSize+2 {
			profileID, profileName, repoID, repoPath = id(100), "reported-profile", "", ""
		}
		_, err := env.db.Exec(`INSERT INTO repository_reports
			(id, repository_id, repository_path, profile_user_id, profile_username, reporter_id, category, reason, status, created_at, resolved_at, resolved_by)
			VALUES (?, ?, ?, ?, ?, ?, 'other', 'Review these details', ?, ?, ?, ?)`,
			id(i), repoID, repoPath, profileID, profileName, member.UserID, status, timestamp, closed, reviewer)
		if err != nil {
			t.Fatal(err)
		}
	}

	type page struct {
		Items []struct {
			ID       string
			Reviewer string `json:"resolved_by_username"`
		} `json:"items"`
		NextAfter *string `json:"next_after"`
	}
	list := func(filter string) page {
		t.Helper()
		rec := env.request(http.MethodGet, queue+"?"+filter, admin, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("list %s: %d %s", filter, rec.Code, rec.Body)
		}
		for _, private := range []string{member.Username, member.UserID, member.Email, admin.Email, admin.UserID, id(99)} {
			if strings.Contains(rec.Body.String(), private) {
				t.Fatalf("list %s disclosed private identity data", filter)
			}
		}
		return decodeJSONBody[page](t, rec)
	}

	if got := list("status=open&target=all"); len(got.Items) != 2 || got.Items[0].Reviewer != "" || got.Items[1].Reviewer != "" {
		t.Fatalf("unexpected open queue: %+v", got)
	}
	for i, status := range []string{"resolved", "dismissed"} {
		rec := env.request(http.MethodPatch, queue+"/"+id(reportPageSize+1+i), admin, map[string]string{"status": status})
		if rec.Code != http.StatusNoContent {
			t.Fatalf("review %s: %d %s", status, rec.Code, rec.Body)
		}
	}
	filter := "status=resolved&target=repository"
	first := list(filter)
	if len(first.Items) != reportPageSize || first.NextAfter == nil {
		t.Fatalf("expected a full first page: %+v", first)
	}
	for i, item := range first.Items {
		if item.ID != id(i+1) || (i < 2 && item.Reviewer != "") || (i >= 2 && item.Reviewer != admin.Username) {
			t.Fatalf("unexpected attribution at row %d: %+v", i+1, item)
		}
	}
	second := list(filter + "&after=" + *first.NextAfter)
	if len(second.Items) != 1 || second.Items[0].ID != id(reportPageSize+1) || second.Items[0].Reviewer != admin.Username || second.NextAfter != nil {
		t.Fatalf("unexpected decision on second page: %+v", second)
	}
	dismissed := list("status=dismissed&target=profile")
	if len(dismissed.Items) != 1 || dismissed.Items[0].Reviewer != admin.Username || dismissed.Items[0].ID != id(reportPageSize+2) {
		t.Fatalf("unexpected dismissed profile report: %+v", dismissed)
	}
	for _, test := range []struct {
		client testClient
		status int
	}{{member, http.StatusForbidden}, {testClient{}, http.StatusUnauthorized}} {
		if rec := env.request(http.MethodGet, queue+"?"+filter, test.client, nil); rec.Code != test.status || strings.Contains(rec.Body.String(), admin.Username) {
			t.Fatalf("unauthorized access: %d %s", rec.Code, rec.Body)
		}
	}
}
