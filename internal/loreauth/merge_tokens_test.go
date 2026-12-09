package loreauth

import (
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestEphemeralMergeTokenCannotExceedCurrentActorGrant(t *testing.T) {
	ctx := t.Context()
	db := newSQLTestDB(t)
	exec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO users VALUES ('writer','writer',false),('own','own',false)`)
	exec(`INSERT INTO projects VALUES ('p','org')`)
	exec(`INSERT INTO repositories (id,project_id,owner_id,visibility,lore_repository_id,provisioning_state) VALUES
		('repo-a','p','own','public','native-a','active'),
		('repo-b','p','writer','private','native-b','active')`)
	exec(`INSERT INTO repository_collaborators VALUES ('repo-a','writer','write')`)
	now := time.Unix(1800000000, 0)
	expiry := now.Add(time.Minute)
	jti := RepositoryMergeTokenJTI("ephemeral")
	repo := SQLRepositoryAccess{DB: db}
	store := fakeTokenStore{records: map[string]PersistedToken{jti: {
		UserID: "writer", RepositoryID: "repo-a", ResourceID: "urc-native-a",
		Scopes: ScopeReadWrite, ExpiresAt: expiry, JTI: jti,
	}}}
	service, err := New(Options{Users: SQLUserDirectory{DB: db}, Repositories: repo, Tokens: store, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	token, err := service.tokens.Issue(Identity{UserID: "writer", JTI: jti, Scopes: ScopeReadWrite, ExpiresAt: expiry}, "writer")
	if err != nil {
		t.Fatal(err)
	}
	actor, err := service.tokens.Authenticate(ctx, token)
	if err != nil || actor.RepositoryID != "repo-a" || actor.ResourceID != "urc-native-a" {
		t.Fatalf("unexpected identity: %+v (%v)", actor, err)
	}
	grants := func(resource string, expected ...string) {
		t.Helper()
		actions, err := service.identityPermissions(ctx, actor, resource)
		if err != nil || !slices.Equal(actions, expected) {
			t.Fatalf("grants on %s: got %v, want %v (%v)", resource, actions, expected, err)
		}
	}
	grants("urc-native-a", "read", "write")
	grants("urc-native-b")
	grants("urc-NATIVE-A")
	readable, _, err := service.identityReadable(ctx, actor, "", "", 30)
	if err != nil || len(readable) != 1 || readable[0].ResourceID != "urc-native-a" {
		t.Fatalf("scoped list: %+v (%v)", readable, err)
	}
	// A current administrator retains the normal protected-push action, but
	// never setter/admin/presign/owner actions on the bound repository.
	exec(`UPDATE repository_collaborators SET role='admin' WHERE repository_id='repo-a'`)
	grants("urc-native-a", "read", "write", "push-protected")
	normal, err := repo.Permissions(ctx, actor.UserID, actor.ResourceID)
	if err != nil || !slices.Contains(normal, "push-protected") || !slices.Contains(normal, "set-protected") {
		t.Fatalf("incorrect normal actor baseline: %v (%v)", normal, err)
	}
	request := httptest.NewRequest("POST", "/", nil)
	request.Header.Set("Authorization", "Bearer "+token)
	for _, method := range []string{"CreateResource", "DeleteResource"} {
		if _, err := service.handleRebac(ctx, request, method, appendProtoString(nil, 1, actor.ResourceID)); err == nil {
			t.Fatalf("scoped merge token could call %s", method)
		}
	}
	exec(`UPDATE users SET suspended=true WHERE id='writer'`)
	grants("urc-native-a")
	exec(`UPDATE users SET suspended=false WHERE id='writer'`)
	exec(`UPDATE repositories SET archived=1 WHERE id='repo-a'`)
	grants("urc-native-a")
	exec(`UPDATE repositories SET archived=0,lore_repository_id='swapped' WHERE id='repo-a'`)
	grants("urc-native-a")
	exec(`UPDATE repositories SET lore_repository_id='native-a' WHERE id='repo-a'`)
	exec(`UPDATE repository_collaborators SET role='read' WHERE repository_id='repo-a'`)
	grants("urc-native-a")
	record := store.records[jti]
	delete(store.records, jti)
	if _, err := service.tokens.Authenticate(ctx, token); err == nil {
		t.Fatal("removed ephemeral credential was reusable")
	}
	store.records[jti] = record
	now = expiry
	if _, err := service.tokens.Authenticate(ctx, token); err == nil {
		t.Fatal("expired ephemeral credential was reusable")
	}
}

func TestMergeTokenHasNoPersistentIssuanceOrLookup(t *testing.T) {
	now := time.Unix(1800000000, 0)
	jti := RepositoryMergeTokenJTI("should-not-exist")
	// No DB exists: trying the repository-token SQL path would panic. The PAT
	// fallback must not be consulted even if a row of that name were present.
	dbStore := RepositoryTokenStore{Personal: fakeTokenStore{records: map[string]PersistedToken{
		jti: {UserID: "author", ExpiresAt: now.Add(time.Minute)},
	}}}
	if _, ok, err := dbStore.FindTokenByJTI(t.Context(), jti); err != nil || ok {
		t.Fatalf("ephemeral merge credential fell through to persistent lookup: %t (%v)", ok, err)
	}
	service, err := New(Options{Tokens: dbStore, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.IssueRepositoryToken("author", "author", jti, now.Add(time.Minute)); err == nil {
		t.Fatal("persistent issuer minted a merge credential")
	}
}
