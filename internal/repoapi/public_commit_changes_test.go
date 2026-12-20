package repoapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPublicCommitHistoryProofRequiresExactRepositoryAndParentChain(t *testing.T) {
	native, head, ancestor := strings.Repeat("a", 32), strings.Repeat("1", 64), strings.Repeat("2", 64)
	header := func(id string) string {
		return fmt.Sprintf("{\"tagName\":\"revisionHistory\",\"data\":{\"repository\":%q}}\n", id)
	}
	entry := func(rev, parent string) string {
		return fmt.Sprintf("{\"tagName\":\"revisionHistoryEntry\",\"data\":{\"revision\":%q,\"parent\":[%q,%q]}}\n", rev, parent, emptyCommitParent)
	}
	rows := entry(head, ancestor) + entry(ancestor, emptyCommitParent)
	for _, tt := range []struct {
		name, events string
		want         bool
	}{
		{"public ancestry", header(native) + rows, true},
		{"foreign repository", header(strings.Repeat("b", 32)) + rows, false},
		{"wrong head", header(native) + entry(ancestor, emptyCommitParent), false},
		{"disconnected history", header(native) + entry(head, ancestor) + entry(strings.Repeat("3", 64), emptyCommitParent), false},
		{"unbound history", rows, false},
		{"duplicate repository header", header(native) + header(native) + rows, false},
		{"unverified prefix", rows + header(native), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := verifiedPublicCommitHistory(map[string]branchParents{}, native, head, parseLoreEvents(tt.events)); got != tt.want {
				t.Fatalf("history accepted=%t, want %t", got, tt.want)
			}
		})
	}
}

func TestPublicCommitUnavailableReaderPreservesSignedInCallerRoute(t *testing.T) {
	db := newTestDB(t)
	seeds := seedBase(t, db)
	id, _ := insertActiveRepository(t, db, seeds, "public")
	native := strings.Repeat("a", 32)
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=?,lore_remote_name=? WHERE id=?", native, "owner/public", id); err != nil {
		t.Fatal(err)
	}
	// Intentionally no managed checkout. Only a signed-in caller may retry on
	// their ordinary exact-revision path; never bestow a guest credential.
	s := RegisterWithOptions(http.NewServeMux(), db, testUserID, &publicCodeTestCLI{fakeCLI: &fakeCLI{}}, Options{ServiceContext: t.Context(), ManagedPublicCode: true, Root: t.TempDir(), RemoteBaseURL: "lore://localhost", Tokens: &publicCodeTestTokens{}})
	repo, err := s.repositoryForView(t.Context(), id, seeds.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		actor   string
		handled bool
		code    int
	}{{"", true, 503}, {seeds.OwnerID, false, 200}} {
		req := httptest.NewRequest("GET", "/", nil)
		rec := httptest.NewRecorder()
		handled := s.servePublishedCommit(t.Context(), rec, req, repo, check.actor, strings.Repeat("a", 64), "")
		if handled != check.handled || rec.Code != check.code {
			t.Fatalf("handled=%t status=%d, expected %t/%d", handled, rec.Code, check.handled, check.code)
		}
	}
}
