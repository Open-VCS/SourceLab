# Lore Integration

## Goal

SourceLab uses Lore as its repository engine through the official, unmodified Lore implementation.

It does not link Lore libraries, does not maintain a Lore fork, and does not call into Lore internals. SourceLab supervises the official `loreserver` executable as a child process, uses official Lore gRPC APIs where they exist, and falls back to the official `lore` CLI only for operations that have no suitable RPC.

The target is one deployable SourceLab application. A separately deployed Lore service and a separate `lore-server` container are not part of the architecture.

## Integration order

1. Use official Lore gRPC APIs for repository and collaboration operations that they expose.
2. Use the official `lore` CLI for operations that lack a suitable RPC.
3. Keep the Lore binaries pinned to a declared official release and verify the version at startup.

SourceLab must not extract, copy, or embed Lore source.

## Process supervision

`internal/loreserver` owns the child process lifecycle:

- validates the configured binary and expected version;
- renders Lore's server configuration, including `[server.auth]`;
- starts the daemon after SourceLab's auth and key endpoints are available;
- probes Lore's upstream health endpoint for readiness;
- stops the child with a bounded grace period during shutdown;
- treats unexpected termination as a deployment failure rather than falling back to an unauthenticated mode.

`internal/lore` is the CLI adapter used for repository creation, identity lookup, history, and other operations without a suitable RPC.

## Required operations

The integration exposes operations for:

- create repository;
- open and validate repository;
- delete repository safely;
- list history;
- retrieve a revision;
- browse a tree;
- read a file;
- compare repository states;
- run integrity checks;
- commit changes;
- expose supported Lore remote operations.

Lore identifiers remain opaque to SourceLab unless Lore explicitly defines their structure.

## Transport integration

Lore clients connect directly to the supervised daemon:

- gRPC over TCP;
- QUIC over UDP.

SourceLab owns:

- account authentication;
- token issuance and signing keys;
- repository lookup;
- read and write permission checks;
- audit records;
- public endpoint configuration.

Public endpoint configuration is external-first. The advertised OIDC discovery
issuer, token signing issuer, JWKS URL, and `auth_url` default to
`SOURCELAB_PUBLIC_URL`; the internal listener used for local dialing and health
is never advertised. `SOURCELAB_LORE_PUBLIC_URL` selects the client-facing
transport: `lore://` is plaintext, `lores://` uses TLS on both gRPC and QUIC.

Lore owns:

- protocol semantics;
- repository validation;
- update application;
- repository integrity.

### Authorization flow

1. SourceLab publishes its signing keys at the externally reachable
   `/.well-known/jwks.json`.
2. The supervised `loreserver` is configured with SourceLab's external
   discovery issuer, signing issuer, and JWKS endpoint.
3. Lore verifies issuer-signed tokens and calls SourceLab's official permission services for repository grants. Lore uses the `UrcAuthApi`/`RebacApi` gRPC services; there is no separate private HTTP permission endpoint.
4. SourceLab's database is the authority for those grants.

Use SourceLab's database as the authority for grants. Upstream Lore v0.15.0 skips the permission callback when the token carries a `resources` claim, so SourceLab-issued native tokens must omit that claim.

Native permission checks and `LookupUserPermissions` return only the
intersection of the user's repository grants and the token's persisted scopes.
A `lore:read` token cannot push, change branch protection, or delete a
repository, even if the user owns it. `RebacApi` create and delete callbacks
also require `lore:write`, which does not add any repository grants.

Managed Lore defaults `auth_url` to `SOURCELAB_PUBLIC_URL`, so both the child
and native clients use the externally reachable entry point. It must not be a
loopback address when the public URL is externally reachable; SourceLab rejects
that combination at startup. Use `SOURCELAB_LORE_AUTH_URL` only to point both
parties at an equivalent proxy address.

**Native token login:** Generate a Lore token in SourceLab and store it with
`lore auth login <repository-url> --token-type lore --token <token>`, or
outside a repository with `--auth-url <SOURCELAB_PUBLIC_URL>`. Supplying the
token through `LORE_TOKEN` for the login command only also works. This is
distinct from `LORE_ACCESS_TOKEN`, which overrides the credential used for a
repository operation and is not needed here. Use normal
`lore clone`, `lore push`, and `lore sync @LATEST` commands afterward. OIDC
discovery without resource or scope templates lets Lore use the stored login
JWT directly. SourceLab advertises OIDC but does not mark it preferred, so a
token stored under an explicit `--auth-url` is the identity later remote
operations select; preferring OIDC would look under `oidc+<issuer>` instead
and report `Not authenticated`. The server still checks repository grants and
revocation with SourceLab.

**Interactive login:** In Lore Desktop, connect using the instance's advertised
native Lore URL. When Lore opens SourceLab, sign in and approve the device
request you initiated. From a terminal, run `lore auth login <repository-url>`
without a token to use the same browser approval. For a headless terminal,
add `--no-browser` and open the displayed approval URL yourself.

SourceLab supports both the stock gRPC browser sign-in and the OIDC device
flow. The default gRPC flow keeps the same credential key as existing PAT
logins. It issues one revocable token (24 hours by default) only after explicit approval in
a signed-in browser; the offered read/write scope does not bypass repository
permissions. The approval request expires after 150 seconds to match Lore's
polling window. If it expires, start sign-in again. Denied requests never issue
a token. Review or revoke completed sign-ins in Preferences → Lore tokens.
Select the OIDC device flow explicitly with `LORE_AUTH_MODE=oidc` when needed;
with no requested Lore scope it issues a read-only token. The stock
client’s optional `offline_access` hint does not grant a refresh token. Existing PATs do not need
to be replaced unless they are expired, revoked, saved under a different auth
URL, or do not include the repository hostname in their allowed domains.

The advertised web auth URL must support gRPC with HTTP/2 for native clients;
hosting the web UI alone is not sufficient. Keep the advertised native Lore
endpoint and HTTPS browser URL reachable from the client, and trust the
configured CA when using `lores://` with a private certificate.

**Compatibility checks:** Normal CI tests the stock Linux x86-64 server and
CLI from `config/lore.version`. Interactive sign-in, private repository
listing, clone, push and permission denials are covered. The older 0.14 and
0.15 interactive-client checks are available [on demand](#testing) rather
than gating each build. A separate check drove the stock 0.14.0
`liblore` interactive authentication and repository list calls used by
Desktop against a real SourceLab browser approval. The packaged Desktop GUI,
other platforms, and third-party reverse proxy configurations are not
covered by these checks.

### Transport TLS

`lores://` requires certificates for both `[server.grpc.certificate]` and
`[server.quic.certificate]`. SourceLab either uses
`SOURCELAB_LORE_TLS_CERT_FILE`/`SOURCELAB_LORE_TLS_KEY_FILE` (with optional
`SOURCELAB_LORE_TLS_CHAIN_FILE`) or generates a persistent CA and leaf under
`SOURCELAB_LORE_TLS_DIR`, reusing them across restarts and logging the leaf
fingerprint. Generated SANs cover the advertised host plus `localhost`,
`127.0.0.1`, and `::1`.

The authenticated readiness probe dials the public gRPC listener with
certificate verification, trusting the generated CA or the supplied chain.
Client certificate verification is never enabled, and no verification is ever
disabled. If `lores://` is advertised and no certificate can be produced,
startup fails closed unless `SOURCELAB_LORE_TLS_INSECURE=true` is set
explicitly for development.

### Revocation

Stock Lore verifies permissions when a native QUIC session or gRPC call starts. Revoking access is enforced for new sessions and calls, but stock Lore v0.15.0 has no supported way to selectively disconnect an already-open QUIC session. A revoked but unexpired token is denied on reconnect; an already-open session can retain the grants it established when it connected. Record this limit rather than claiming prompt disconnection.

## Configuration

Managed SourceLab honors these Lore settings:

```text
SOURCELAB_LORE_SERVER_BINARY
SOURCELAB_LORE_BIN
SOURCELAB_LORE_DATA_ROOT
SOURCELAB_LORE_BIND_HOST
SOURCELAB_LORE_PORT
SOURCELAB_LORE_HEALTH_PORT
SOURCELAB_LORE_PUBLIC_URL
SOURCELAB_LORE_EXPECTED_VERSION
SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER
SOURCELAB_LORE_AUTH_ISSUER
SOURCELAB_LORE_AUTH_AUDIENCE
SOURCELAB_LORE_AUTH_URL
SOURCELAB_LORE_AUTH_JWKS_URL
SOURCELAB_LORE_AUTH_OIDC_CLIENT_ID
SOURCELAB_LORE_TLS_CERT_FILE
SOURCELAB_LORE_TLS_KEY_FILE
SOURCELAB_LORE_TLS_CHAIN_FILE
SOURCELAB_LORE_TLS_DIR
SOURCELAB_LORE_TLS_GENERATE
SOURCELAB_LORE_TLS_INSECURE
SOURCELAB_LORE_SHUTDOWN_GRACE_SECONDS
```

Managed mode advertises OIDC discovery without preference and leaves scope and
resource templates unset. It does not honor claim, template, or OIDC scope
overrides from the standalone supervisor configuration. Native token recipient domains include
the configured public Lore host; Lore also matches its subdomains, regardless
of port. This is a credential recipient restriction, not a repository grant.

By default the child binds only to loopback. A non-loopback bind requires
authentication; without it the supervisor fails closed. The public listeners
serve gRPC on TCP 41337 and QUIC on UDP 41337; the unauthenticated health
endpoint is TCP 41339. Reverse proxies can front the SourceLab HTTP origin but
cannot proxy QUIC, so UDP 41337 must reach loreserver directly.

## Source file viewing

The **Code** directory view follows the default Lore branch or the branch
selected in the Code branch picker. While the tab is visible, SourceLab checks
the native branch tip every 15 seconds and refreshes the listing and revision
summary only when it has changed. It keeps your current folder and checks
again when you return to a hidden tab.

Opening a file or following an exact-revision link keeps that snapshot fixed.
To resume following the branch, select it again in the Code branch picker.
Git mirror changes appear once they have been synced into Lore.

The repository browser opens text files with line numbers and syntax
highlighting for recognized languages. Click a line number to select a line,
or Shift-click to extend the selection. A permalink pins the path and selected
lines to a Lore revision, so later pushes do not change the linked content.
The viewer also offers line wrapping, copying, raw viewing, and downloading.

The file API accepts an optional `revision` and returns the resolved revision,
file size, and whether the preview was truncated. Large files and unsupported
binary formats can be downloaded without rendering them in the viewer. Only
supported raster images are previewed; repository HTML and SVG are never
served as active content. Preview, raw, and download requests all enforce
repository read permissions, including requests for historical revisions.

## Error model

Handle and report at least:

- repository not found;
- invalid repository state;
- invalid revision selector;
- invalid repository path;
- unsupported operation;
- repository busy or locked;
- integrity failure;
- storage failure;
- resource limit exceeded;
- incompatible Lore version;
- internal Lore failure.

Do not expose physical paths or sensitive internal diagnostics to users.

## Compatibility

SourceLab records and reports the active Lore version. `SOURCELAB_LORE_EXPECTED_VERSION` defaults to the version pinned in `config/lore.version`; startup and readiness checks reject an incompatible version rather than failing during repository requests.

Backups should record both SourceLab and Lore versions.

Repository creation becomes visible only after SourceLab verifies the native
workspace identity and publishes the database row. A failed create is not a
repository and is excluded from lists, search, activity, and the native
authorization catalog. An internal creation receipt holds the chosen Lore ID
and a short lease without creating a repository or granting access. No
database transaction is held across the native create call, because Lore may
call back into SourceLab synchronously.

If the native result was ambiguous or SourceLab could not publish its row,
retry the same name in the same project as the same owner. Stock Lore rejects
reusing a native name with a different ID, so SourceLab retries the original
ID and preserves the workspace. A conflicting or unverifiable identity is
never reset or deleted automatically. An explicit repository deletion keeps
its separate `deleting` row until cleanup completes.

SourceLab does not invoke native repository rename when changing repository display metadata. Keep the native repository identity and clone URLs stable.

## Repository administration

Repository settings are owned by SourceLab and never write Lore internals.

- **Rename** updates SourceLab display metadata only, keeping the native
  repository name, identity and clone URL stable. Do not independently rename
  a SourceLab-managed native repository using the new Lore 0.16 command;
  SourceLab does not reconcile an out-of-band native rename.
- **Visibility** and **collaborator permissions** are read from SourceLab's
  database on every native authorization call. Changes apply to new native
  calls immediately. As with revocation, an already-open QUIC session can keep
  the grants it established when it connected.
- **Archive** keeps read access but caps every native permission set at read;
  SourceLab's web commit endpoint also rejects writes. Unarchiving restores the
  normal permission mapping.
- **Delete** is confirmed with the full repository name. For an ordinary managed
  repository, SourceLab calls Lore with the saved native ID and the repository
  owner's credential. It records a successful acknowledgement before removing
  the repository row and dependent data. Unconfirmed results retain the row
  and workspace. See [repository deletion policy](MANAGED_REPOSITORY_DELETION.md)
  for retries and operator reconciliation.
- **Ownership transfer** changes SourceLab's repository owner and immediate
  permission precedence. It does not rename the native remote, so clone URLs
  remain unchanged.
- **Default branch** configuration is not exposed: stock Lore v0.15.0 has no
  supported CLI or gRPC operation for setting a repository default branch, and
  SourceLab does not invent one.
- **Storage statistics** combine the managed workspace size with the revision
  number reported by `lore history`. Internal filesystem paths are never sent
  to clients.

SourceLab records administrative operations through the process logger. There
is no separate audit table; the structured `repository_audit` lines are the
available operator record.

Historical rows marked failed, pending, or provisioning are hidden and are
not purged at startup. When the original owner retries and Lore can verify
the identity, SourceLab restores the existing row and preserves its history.
If the original identity and workspace disagree or cannot be established,
investigate with the instance operator rather than deleting native storage.

## Testing
Integration tests must use real Lore repositories and the official binaries, covering:

- creation and reopening;
- representative repository changes;
- history and revision retrieval;
- nested tree browsing;
- text and binary file reads;
- comparisons;
- invalid selectors;
- traversal attempts;
- malformed repositories;
- concurrent reads;
- process restart;
- cleanup after failed creation;
- backup and restore.

Run the native suite with:

```sh
scripts/test-go-lore.sh /absolute/path/to/lore
```

To reproduce the CI CLI/server step, use the matching pinned server and CLI:

```sh
SOURCELAB_TEST_LORESERVER=/absolute/path/to/loreserver \
  scripts/test-go-lore.sh --with-server /absolute/path/to/lore
```

The server, permission, repository API, CLI adapter and application tests run
once each. Mirror transfers still run in a separate CI step. To additionally
exercise interactive authentication with older clients on Linux x86-64, stage
the checksum-pinned binaries and enable their subtests explicitly:

```sh
(
set -e
fixtures="$(mktemp -d)"
trap 'rm -rf -- "$fixtures"' EXIT
scripts/lore-compatibility-client.sh 0.14.0 "$fixtures/014"
scripts/lore-compatibility-client.sh 0.15.0 "$fixtures/015"
SOURCELAB_TEST_LORE_014="$fixtures/014/lore" \
SOURCELAB_TEST_LORE_015="$fixtures/015/lore" \
SOURCELAB_TEST_LORE=/absolute/path/to/lore \
SOURCELAB_TEST_LORESERVER=/absolute/path/to/loreserver \
  go test -count=1 -v -run '^TestOfficialLoreTLSDiscoveryPATClonePushAndScope$/^interactive-0[.](14|15)$' ./cmd/sourcelab
)
```

Neither older CLI replaces the pinned primary CLI or server. Separate Runner
qualification continues to use the client version shipped with that Runner.

### Instance policy for new device sign-ins

In **Server settings → Authentication**, **Allow Lore device sign-in** is on
by default. Turn it off to block starting, browser approval, and redemption
of native device sign-in requests through OIDC/RFC 8628 or the Lore Desktop/CLI
gRPC session flow. This setting takes effect without a restart. Its TOML key
is `authentication.allow_lore_device_approval`; an environment override
(`SOURCELAB_ALLOW_LORE_DEVICE_APPROVAL`) takes precedence.

An already approved but unredeemed request cannot issue a credential while
disabled. Already issued credentials, standard web sessions, and existing
token exchange and revocation are unaffected. Denial of pending requests
remains available. To resume interactive sign-in, enable the setting and
start a fresh device flow. Existing codes otherwise retain their usual
expiry; a client that received a policy denial may already have stopped
polling.

In **Administration → Server settings → Authentication**, **Lore device
credential lifetime** controls how long credentials issued after native
gRPC or OIDC browser approval remain valid. The default is 24 hours;
the range is 1–168 hours. Changes apply at redemption, without restarting.
They do not extend the browser approval window or change previously issued
credentials. Shorter lifetimes can require users to sign in more often.
Personal and repository tokens, browser sessions, and revocation are
separate.

Set `authentication.lore_device_credential_lifetime_hours` in TOML or
override it with `SOURCELAB_LORE_DEVICE_CREDENTIAL_LIFETIME_HOURS`.

For a new deployment with native Lore repository data on S3 and DynamoDB,
see [Lore object storage](LORE_OBJECT_STORAGE.md).

### Live public Code reads

An active managed public repository (including a public archive) advertises `public_code_cache: true` in
its repository metadata. The Code page asks for `code_branch=default` or an
exact lowercase native branch ID. Signed-in and anonymous readers then see the
same native revision, tree, README, file bytes and commit history. Signing in
does not create a second content cache. Permissions, starred state and actions
are still personal. This is application-side caching: HTTP responses remain
`private, no-store`, with current access checked even on a hot cache hit.

A native post-push signal invalidates the branch data and starts refreshing
the root and its README without a visitor. Other folders and files are filled
on demand against the verified head. Concurrent reads of the same content share
the fill. If a signal is missed, mutable branch data is rechecked after two
seconds; immutable bytes can only be reused for their verified revision.
Already-open tabs need their normal refresh/poll to display an updated view.
Signed-in Code subscriptions use this same shared, verified tip on a push.
Archives and instances without an available hook retain TTL-validated reads,
without requiring a write or a visitor to sign in.

This mode reads the repository's own tree through a short-lived, single-repo
read-only Lore credential kept on the server. It does not follow repository
links, grant guest tokens, or share permission-gated previews. A verified
folder with no README returns 404. A changed head conflicting with the page's
revision constraint returns 409; a failed native refresh is reported as
unavailable rather than showing stale content or a pretend empty repository.
Unmarked explicit revision URLs retain their normal immutable browsing behavior.
Automatic text, README and raster previews refuse to materialize files larger
than 8 MiB: stock Lore does not provide a bounded prefix read. Explicit large
original downloads instead stream from disk without occupying the memory cache.

### Browsing public commit changes

The Commits page on a managed public repository can show an externally pushed
commit without a signed-in user or a previously warmed server checkout. A
non-default branch is carried in links as a lookup hint. SourceLab verifies the
live public branch and walks bounded native parent edges; neither a branch name
nor a supplied revision hash grants access. It compares against the actual first
or second parent using exact Lore pins. The initial commit lists owned files;
linked repository contents are not included. The existing diff size and display
limits apply.

The server shares the bounded result across readers, rechecking repository
visibility and branch state before serving it. For revisions outside the bounded
public ancestry check, archived repositories, and repositories without a managed
public reader, the existing caller-authorized exact-revision path remains in use.
A signed-in caller can still use that path if a bookmarked branch hint is
obsolete or the shared reader is unavailable, but only after an unchanged
public scope is rechecked. Neither situation grants a guest a read lease.
No general comparison, native write, or review access is granted.
