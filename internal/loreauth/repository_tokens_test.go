package loreauth

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestRepositoryTokenStateAndAuthorization(t *testing.T) {
	ctx := t.Context()
	db := newSQLTestDB(t)
	if _, err := db.Exec(`ALTER TABLE users ADD COLUMN suspended BOOLEAN NOT NULL DEFAULT false`); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0).UTC()
	expiry := now.Add(time.Hour)
	jti := RepositoryTokenJTI("scoped")
	for _, q := range []string{
		`CREATE TABLE repository_lore_tokens (
			user_id TEXT, repository_id TEXT, lore_id TEXT, expires_at TEXT, revoked_at TEXT, jti TEXT PRIMARY KEY)`,
		`INSERT INTO users VALUES ('alice', 'Alice', false), ('bob', 'Bob', false)`,
		`INSERT INTO repositories VALUES
			('repo', 'p', 'bob', 'public', 0, 'native-a', 'active'),
			('second', 'p', 'alice', 'private', 0, 'native-b', 'active')`,
		`INSERT INTO repository_collaborators VALUES ('repo', 'alice', 'admin')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO repository_lore_tokens VALUES ('alice', 'repo', 'native-a', ?, NULL, ?)`,
		expiry.Format(time.RFC3339), jti); err != nil {
		t.Fatal(err)
	}
	repos := SQLRepositoryAccess{DB: db}
	service, err := New(Options{
		Users: SQLUserDirectory{DB: db}, Repositories: repos, Tokens: RepositoryTokenStore{
			DB: db, Personal: SQLTokenStore{DB: db},
		}, Now: func() time.Time { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	token, err := service.IssueRepositoryToken("alice", "Alice", jti, expiry)
	if err != nil {
		t.Fatal(err)
	}
	auth := func(currentToken string) Identity {
		t.Helper()
		id, err := service.tokens.Authenticate(ctx, currentToken)
		if err != nil || id.ResourceID != "urc-native-a" || id.RepositoryID != "repo" ||
			id.JTI != jti || id.Scopes != ScopeRead || !id.ExpiresAt.Equal(expiry) {
			t.Fatalf("incorrect scoped auth identity: %+v, %v", id, err)
		}
		return id
	}
	id := auth(token)
	reissued, err := service.tokens.Issue(id, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	auth(reissued)
	request := httptest.NewRequest("POST", "/", nil)
	request.Header.Set("Authorization", "Bearer "+token)

	for _, resource := range []string{"urc-native-a", "urc-NATIVE-A", "urc-native-b", "urc-native-a/extra"} {
		actions, err := service.identityPermissions(ctx, id, resource)
		if err != nil || (resource == id.ResourceID && (len(actions) != 1 || actions[0] != "read")) ||
			(resource != id.ResourceID && len(actions) != 0) {
			t.Fatalf("%s actions: %v (%v)", resource, actions, err)
		}
	}
	for _, filter := range []string{"", "urc", "urc-native-a", "urc-native-b"} {
		grants, next, err := service.identityReadable(ctx, id, filter, "", 1)
		if err != nil || next != "" || (filter != "urc-native-b" &&
			(len(grants) != 1 || grants[0].ResourceID != id.ResourceID)) ||
			(filter == "urc-native-b" && len(grants) != 0) {
			t.Fatalf("list %q: %v, next %v, err %v", filter, grants, next, err)
		}
	}
	for _, method := range []string{"CreateResource", "DeleteResource"} {
		if _, err := service.handleRebac(ctx, request, method, appendProtoString(nil, 1, id.ResourceID)); err == nil {
			t.Fatalf("scoped token could %s", method)
		}
	}
	if _, err := service.handleGetUserInfo(ctx, request, appendProtoString(nil, 2, "bob")); err == nil {
		t.Fatal("scoped token could query instance-wide directory")
	}
	getUser := appendProtoString(appendProtoString(nil, 1, id.ResourceID), 2, "bob")
	if response, err := service.handleGetUserInfo(ctx, request, getUser); err != nil || len(response) != 0 {
		t.Fatal("scoped token could look up unrelated user")
	}

	testState := func(change, restore string) {
		t.Helper()
		if _, err := db.Exec(change); err != nil {
			t.Fatal(err)
		}
		for _, credential := range []string{token, reissued} {
			if _, err := service.tokens.Authenticate(ctx, credential); err == nil {
				t.Fatalf("token outlived %s", change)
			}
		}
		if _, err := db.Exec(restore); err != nil {
			t.Fatal(err)
		}
		auth(token)
	}
	testState("UPDATE users SET suspended = true WHERE id = 'alice'",
		"UPDATE users SET suspended = false WHERE id = 'alice'")
	testState("UPDATE repositories SET lore_repository_id = 'replacement' WHERE id = 'repo'",
		"UPDATE repositories SET lore_repository_id = 'native-a' WHERE id = 'repo'")
	testState("DELETE FROM repository_collaborators WHERE repository_id = 'repo'",
		"INSERT INTO repository_collaborators VALUES ('repo', 'alice', 'admin')")
	testState("UPDATE repository_lore_tokens SET revoked_at = '2000-01-01T00:00:00Z'",
		"UPDATE repository_lore_tokens SET revoked_at = NULL")
	now = expiry
	if _, err := service.tokens.Authenticate(ctx, reissued); err == nil {
		t.Fatal("signed token worked after expiry")
	}
}
