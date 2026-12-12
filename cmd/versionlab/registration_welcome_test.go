package main

import (
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/adminapi"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestRegistrationWelcomeIsPublicOnlyWhileSignupIsOpen(t *testing.T) {
	srv, manager, _ := serveWebPolicyFixture(t, "")
	const password = "disposable-registration-password"
	const document = "## Join the studio\n\nRead the [handbook](https://example.test/handbook)."
	admin := newSessionClient(t, srv.URL)
	admin.register(t, "owner", "owner@fixture.test", password)
	member := newSessionClient(t, srv.URL)
	member.register(t, "member", "member@fixture.test", password)
	visitor := newSessionClient(t, srv.URL)

	read := func(want string) {
		t.Helper()
		var out struct{ Markdown string }
		drillJSON(t, visitor, "GET", adminapi.RegistrationWelcomePath, nil, &out, 200)
		if out.Markdown != want {
			t.Fatalf("welcome message = %q; expected %q", out.Markdown, want)
		}
	}
	edit := func(actor *sessionClient, changes map[string]any, status int) {
		t.Helper()
		drillJSON(t, actor, "PATCH", "/api/v1/admin/configuration", map[string]any{
			"revision": manager.Snapshot().Revision, "changes": changes,
		}, nil, status)
	}
	read("")
	key := instanceconfig.RegistrationWelcomeMarkdownKey
	edit(member, map[string]any{key: document}, 403)
	edit(admin, map[string]any{key: strings.Repeat("é", 8193)}, 422)
	read("")
	edit(admin, map[string]any{key: document, "authentication.require_authentication": true}, 200)
	read(document)
	edit(admin, map[string]any{"authentication.allow_public_registration": false}, 200)
	read("")
	edit(admin, map[string]any{instanceconfig.AllowInvitationRegistrationKey: true}, 200)
	read(document)
	edit(admin, map[string]any{key: " \n "}, 200)
	read("")
}
