# Instance announcements

Open **Server settings → Announcements** as an instance administrator to
publish plain-text banners on the VersionLab website. The form displays
schedule dates in your browser's timezone. The start is inclusive and the
end is exclusive; a blank start publishes immediately and a blank end keeps
the announcement active until you change or remove it. The site displays up
to five eligible active announcements, most recently started first.
Visitors who are not signed in do not receive signed-in announcements from
the server. Instance-wide sign-in requirements still apply.

A dismissible announcement is hidden in that browser only. Editing an
announcement creates a new revision, so everyone can see the new text.
Open tabs check for changes when they become visible and at least once a
minute while visible. Banners are not sent by email, webhook, Git, or Lore.
Announcements are authored records in the database, not settings in
`versionlab.toml`, and are included in database backups.

For an integration check with Chromium installed, build the frontend and run
the Go-backed browser test from the repository root:

```sh
npm --prefix apps/web run build
VERSIONLAB_TEST_ANNOUNCEMENTS_WEB="$PWD/apps/web/build" \
VERSIONLAB_TEST_ANNOUNCEMENTS_BROWSER="$PWD/apps/web/scripts/native-announcements-browser.mjs" \
go test ./cmd/versionlab -run '^TestAnnouncementsBrowser$'
```
