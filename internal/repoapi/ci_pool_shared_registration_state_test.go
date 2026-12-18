package repoapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
)

func TestSharedRegistrationReportsBlockedAuthorityWithoutHidingRevocation(t *testing.T) {
	for _, scope := range []string{ciSharedRepository, ciSharedTeam, ciSharedInstance} {
		t.Run(scope, func(t *testing.T) {
			f := newCISharedAdminFixture(t)
			f.s.issueRunnerCheckoutToken = func(context.Context, string) (string, error) { t.Fatal("no checkout expected"); return "", nil }
			f.mux.HandleFunc("POST "+CIPoolWorkerPath, f.s.dispatchCIPoolWorker)
			issuer, viewer := f.seed.OwnerID, f.seed.OutsiderID
			f.exec(t, "INSERT INTO memberships (id,team_id,user_id,role,created_at) VALUES (?,?,?,'owner',?)", uuid.NewString(), f.seed.TeamNamespaceID, viewer, nowTimestamp())
			f.exec(t, "UPDATE users SET is_admin=TRUE")
			base := "/api/v1/repos/" + f.repoID
			path := base + "/ci-shared-runners"
			switch scope {
			case ciSharedTeam:
				path = "/api/v1/teams/" + f.seed.TeamNamespaceID + "/access-groups/" + f.teamID + "/ci-shared-runners"
				f.request(t, "POST", base+"/ci-shared-runner-grants", viewer, ciSharedGrantInput{Scope: scope, ScopeID: f.teamID}, 201)
			case ciSharedInstance:
				path = "/api/v1/admin/ci-shared-runners"
				f.request(t, "POST", base+"/ci-shared-runner-grants", viewer, ciSharedGrantInput{Scope: scope}, 201)
			}
			type credential struct{ ID, Token string }
			register := func(actor string) credential {
				t.Helper()
				var c credential
				body := f.request(t, "POST", path, actor, ciSharedRunnerInput{Name: "Build host", ExpiresInDays: 2, Executor: "docker", OS: "linux", Arch: "amd64", RunUntagged: true}, 201)
				if json.Unmarshal([]byte(body), &c) != nil || c.Token == "" {
					t.Fatal("missing registration")
				}
				return c
			}
			former, current := register(issuer), register(viewer)
			check := func(exists, blocked bool) {
				t.Helper()
				raw := f.request(t, "GET", path, viewer, nil, 200)
				if strings.Contains(raw, former.Token) || strings.Contains(raw, issuer) {
					t.Fatal("registration disclosed private issuer information")
				}
				var rows []ciSharedRunnerView
				if err := json.Unmarshal([]byte(raw), &rows); err != nil {
					t.Fatal(err)
				}
				got := map[string]bool{}
				for _, row := range rows {
					got[row.ID] = row.RegistrationBlocked
				}
				if v, ok := got[former.ID]; ok != exists || v != blocked {
					t.Fatalf("old registration exists=%t blocked=%t", ok, v)
				}
				if v, ok := got[current.ID]; !ok || v {
					t.Fatal("unaffected registration missing or reported blocked")
				}
			}
			claim := func(c credential, want int) string {
				t.Helper()
				req := httptest.NewRequest("POST", CIPoolWorkerPath, strings.NewReader(`{"action":"claim","executor":"docker","os":"linux","arch":"amd64"}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+c.Token)
				w := httptest.NewRecorder()
				f.mux.ServeHTTP(w, req)
				if w.Code != want {
					t.Fatalf("claim status=%d want=%d", w.Code, want)
				}
				return w.Body.String()
			}
			check(true, false)
			claim(former, http.StatusNoContent)
			switch scope {
			case ciSharedRepository:
				f.exec(t, "UPDATE users SET suspended=TRUE WHERE id=?", issuer)
			case ciSharedTeam:
				// Rejoining the same team with a new membership does not restore the old binding.
				f.exec(t, "UPDATE memberships SET id=? WHERE id=?", uuid.NewString(), f.membershipID)
			case ciSharedInstance:
				f.exec(t, "UPDATE users SET is_admin=FALSE WHERE id=?", issuer)
			}
			check(true, true)
			run := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: f.repoID, NativeID: f.nativeID, ActorID: viewer, Branch: f.nativeID, Revision: strings.Repeat("b", 64), State: "queued", SerialApprovalPolicy: ciSerialApprovalPolicy, Created: time.Now().Unix()}
			if err := f.orm.Create(&run).Error; err != nil {
				t.Fatal(err)
			}
			claim(former, http.StatusUnauthorized)
			var assigned struct{ ID string }
			if err := json.Unmarshal([]byte(claim(current, http.StatusOK)), &assigned); err != nil || assigned.ID != run.ID {
				t.Fatal("eligible worker was not assigned queued work", err)
			}
			f.request(t, "DELETE", path+"/"+former.ID, viewer, nil, 204)
			check(false, false)
		})
	}
}
