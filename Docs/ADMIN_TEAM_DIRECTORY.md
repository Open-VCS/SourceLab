# Instance Teams directory

Open **Administration → Instance overview → Teams** to search all shared Teams
by name or slug. Instance administrators see active member and owner counts,
and the number of provisioned repositories (including archived repositories).
Personal namespaces and failed provisioning records aren’t counted.

This directory is separate from **Access groups**, which lists scoped grants
inside Teams. The directory exposes no membership identities, secrets or
repository contents, and never changes permissions or Team membership.

The read-only endpoint is `GET /api/v1/admin/teams`. It requires an active
instance administrator session. Use `q` for a literal substring search and
send the response’s `next_after` as `after` for the next page. Each page
contains up to 25 Teams in slug order.

To repeat the browser check using the disposable instance statistics fixture
and Playwright Chromium:

```sh
npm --prefix apps/web run build
VERSIONLAB_TEST_INSTANCE_STATS_WEB="$PWD/apps/web/build" \
VERSIONLAB_TEST_INSTANCE_STATS_BROWSER="$PWD/apps/web/scripts/native-admin-team-directory-browser.mjs" \
go test ./cmd/versionlab -run '^TestInstanceStatsBrowser$'
```
