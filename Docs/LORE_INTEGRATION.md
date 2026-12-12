# Lore Integration

## Goal

VersionLab uses Lore as its repository engine through the official, unmodified Lore implementation.

It does not link Lore libraries, does not maintain a Lore fork, and does not call into Lore internals. VersionLab supervises the official `loreserver` executable as a child process, uses official Lore gRPC APIs where they exist, and falls back to the official `lore` CLI only for operations that have no suitable RPC.

The target is one deployable VersionLab application. A separately deployed Lore service and a separate `lore-server` container are not part of the architecture.

## Integration order

1. Use official Lore gRPC APIs for repository and collaboration operations that they expose.
2. Use the official `lore` CLI for operations that lack a suitable RPC.
3. Keep the Lore binaries pinned to a declared official release and verify the version at startup.

VersionLab must not extract, copy, or embed Lore source.

## Process supervision

`internal/loreserver` owns the child process lifecycle:

- validates the configured binary and expected version;
- renders Lore's server configuration, including `[server.auth]`;
- starts the daemon after VersionLab's auth and key endpoints are available;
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

Lore identifiers remain opaque to VersionLab unless Lore explicitly defines their structure.

## Transport integration

Lore clients connect directly to the supervised daemon:

- gRPC over TCP;
- QUIC over UDP.

VersionLab owns:

- account authentication;
- token issuance and signing keys;
- repository lookup;
- read and write permission checks;
- audit records;
- public endpoint configuration.

Public endpoint configuration is external-first. The advertised OIDC discovery
issuer, token signing issuer, JWKS URL, and `auth_url` default to
`VERSIONLAB_PUBLIC_URL`; the internal listener used for local dialing and health
is never advertised. `VERSIONLAB_LORE_PUBLIC_URL` selects the client-facing
transport: `lore://` is plaintext, `lores://` uses TLS on both gRPC and QUIC.

Lore owns:

- protocol semantics;
- repository validation;
- update application;
- repository integrity.

### Authorization flow

1. VersionLab publishes its signing keys at the externally reachable
   `/.well-known/jwks.json`.
2. The supervised `loreserver` is configured with VersionLab's external
   discovery issuer, signing issuer, and JWKS endpoint.
3. Lore verifies issuer-signed tokens and calls VersionLab's official permission services for repository grants. Lore uses the `UrcAuthApi`/`RebacApi` gRPC services; there is no separate private HTTP permission endpoint.
4. VersionLab's database is the authority for those grants.

Use VersionLab's database as the authority for grants. Upstream Lore v0.15.0 skips the permission callback when the token carries a `resources` claim, so VersionLab-issued native tokens must omit that claim.

Native permission checks and `LookupUserPermissions` return only the
intersection of the user's repository grants and the token's persisted scopes.
A `lore:read` token cannot push, change branch protection, or delete a
repository, even if the user owns it. `RebacApi` create and delete callbacks
also require `lore:write`, which does not add any repository grants.

Managed Lore defaults `auth_url` to `VERSIONLAB_PUBLIC_URL`, so both the child
and native clients use the externally reachable entry point. It must not be a
loopback address when the public URL is externally reachable; VersionLab rejects
that combination at startup. Use `VERSIONLAB_LORE_AUTH_URL` only to point both
parties at an equivalent proxy address.

**Native token login:** Generate a Lore token in VersionLab and store it with
`lore auth login <repository-url> --token-type lore --token <token>`, or
outside a repository with `--auth-url <VERSIONLAB_PUBLIC_URL>`. Supplying the
token through `LORE_TOKEN` for the login command only also works. This is
distinct from `LORE_ACCESS_TOKEN`, which overrides the credential used for a
repository operation and is not needed here. Use normal
`lore clone`, `lore push`, and `lore sync @LATEST` commands afterward. OIDC
discovery without resource or scope templates lets Lore use the stored login
JWT directly. VersionLab advertises OIDC but does not mark it preferred, so a
token stored under an explicit `--auth-url` is the identity later remote
operations select; preferring OIDC would look under `oidc+<issuer>` instead
and report `Not authenticated`. The server still checks repository grants and
revocation with VersionLab.

**Interactive login:** In Lore Desktop, connect using the instance's advertised
native Lore URL. When Lore opens VersionLab, sign in and approve the device
request you initiated. From a terminal, run `lore auth login <repository-url>`
without a token to use the same browser approval. For a headless terminal,
add `--no-browser` and open the displayed approval URL yourself.

VersionLab supports both the stock gRPC browser sign-in and the OIDC device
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

**Compatibility checks:** Stock Linux x86-64 Lore 0.15 is the managed server
and primary tested CLI. Interactive private-repo listing, clone, push, and
denied sign-in are exercised with stock CLI clients 0.15 and 0.14.0+2389 using
native TLS; current-client coverage also exercises plaintext native loopback
and HTTP/HTTPS auth listeners. A separate check drove the stock 0.14.0
`liblore` interactive authentication and repository list calls used by
Desktop against a real VersionLab browser approval. The packaged Desktop GUI,
other platforms, and third-party reverse proxy configurations are not
covered by these checks.

### Transport TLS

`lores://` requires certificates for both `[server.grpc.certificate]` and
`[server.quic.certificate]`. VersionLab either uses
`VERSIONLAB_LORE_TLS_CERT_FILE`/`VERSIONLAB_LORE_TLS_KEY_FILE` (with optional
`VERSIONLAB_LORE_TLS_CHAIN_FILE`) or generates a persistent CA and leaf under
`VERSIONLAB_LORE_TLS_DIR`, reusing them across restarts and logging the leaf
fingerprint. Generated SANs cover the advertised host plus `localhost`,
`127.0.0.1`, and `::1`.

The authenticated readiness probe dials the public gRPC listener with
certificate verification, trusting the generated CA or the supplied chain.
Client certificate verification is never enabled, and no verification is ever
disabled. If `lores://` is advertised and no certificate can be produced,
startup fails closed unless `VERSIONLAB_LORE_TLS_INSECURE=true` is set
explicitly for development.

### Revocation

Stock Lore verifies permissions when a native QUIC session or gRPC call starts. Revoking access is enforced for new sessions and calls, but stock Lore v0.15.0 has no supported way to selectively disconnect an already-open QUIC session. A revoked but unexpired token is denied on reconnect; an already-open session can retain the grants it established when it connected. Record this limit rather than claiming prompt disconnection.

## Configuration

Managed VersionLab honors these Lore settings:

```text
VERSIONLAB_LORE_SERVER_BINARY
VERSIONLAB_LORE_BIN
VERSIONLAB_LORE_DATA_ROOT
VERSIONLAB_LORE_BIND_HOST
VERSIONLAB_LORE_PORT
VERSIONLAB_LORE_HEALTH_PORT
VERSIONLAB_LORE_PUBLIC_URL
VERSIONLAB_LORE_EXPECTED_VERSION
VERSIONLAB_LORE_AUTH_DISCOVERY_ISSUER
VERSIONLAB_LORE_AUTH_ISSUER
VERSIONLAB_LORE_AUTH_AUDIENCE
VERSIONLAB_LORE_AUTH_URL
VERSIONLAB_LORE_AUTH_JWKS_URL
VERSIONLAB_LORE_AUTH_OIDC_CLIENT_ID
VERSIONLAB_LORE_TLS_CERT_FILE
VERSIONLAB_LORE_TLS_KEY_FILE
VERSIONLAB_LORE_TLS_CHAIN_FILE
VERSIONLAB_LORE_TLS_DIR
VERSIONLAB_LORE_TLS_GENERATE
VERSIONLAB_LORE_TLS_INSECURE
VERSIONLAB_LORE_SHUTDOWN_GRACE_SECONDS
```

Managed mode advertises OIDC discovery without preference and leaves scope and
resource templates unset. It does not honor claim, template, or OIDC scope
overrides from the standalone supervisor configuration. Native token recipient domains include
the configured public Lore host; Lore also matches its subdomains, regardless
of port. This is a credential recipient restriction, not a repository grant.

By default the child binds only to loopback. A non-loopback bind requires
authentication; without it the supervisor fails closed. The public listeners
serve gRPC on TCP 41337 and QUIC on UDP 41337; the unauthenticated health
endpoint is TCP 41339. Reverse proxies can front the VersionLab HTTP origin but
cannot proxy QUIC, so UDP 41337 must reach loreserver directly.

## Source file viewing

The **Code** directory view follows the default Lore branch or the branch
selected in the Code branch picker. While the tab is visible, VersionLab checks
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

VersionLab records and reports the active Lore version. `VERSIONLAB_LORE_EXPECTED_VERSION` defaults to the version pinned in `config/lore.version`; startup and readiness checks reject an incompatible version rather than failing during repository requests.

Backups should record both VersionLab and Lore versions.

Repository creation becomes visible only after VersionLab verifies the native
workspace identity and publishes the database row. A failed create is not a
repository and is excluded from lists, search, activity, and the native
authorization catalog. An internal creation receipt holds the chosen Lore ID
and a short lease without creating a repository or granting access. No
database transaction is held across the native create call, because Lore may
call back into VersionLab synchronously.

If the native result was ambiguous or VersionLab could not publish its row,
retry the same name in the same project as the same owner. Stock Lore rejects
reusing a native name with a different ID, so VersionLab retries the original
ID and preserves the workspace. A conflicting or unverifiable identity is
never reset or deleted automatically. An explicit repository deletion keeps
its separate `deleting` row until cleanup completes.

Upstream Lore v0.15.0 returns `UNIMPLEMENTED` for repository rename. Changing VersionLab display metadata must not silently change the native repository identity.

## Repository administration

Repository settings are owned by VersionLab and never write Lore internals.

- **Rename** updates VersionLab display metadata only. Stock Lore v0.15.0
  returns `UNIMPLEMENTED` for `repository rename`, so the native repository
  name, identity, and clone URL stay stable. The settings UI states this.
- **Visibility** and **collaborator permissions** are read from VersionLab's
  database on every native authorization call. Changes apply to new native
  calls immediately. As with revocation, an already-open QUIC session can keep
  the grants it established when it connected.
- **Archive** keeps read access but caps every native permission set at read;
  VersionLab's web commit endpoint also rejects writes. Unarchiving restores the
  normal permission mapping.
- **Delete** is confirmed with the full repository name. VersionLab marks the
  row `deleting`, calls the official `lore repository delete <url>` with the
  repository owner's credential, then removes the repository row together with
  its collaborators, issues, comments, and pull requests. If the native call
  fails the row is restored for retry; an interrupted operation can be retried
  by immutable identity.
- **Ownership transfer** changes VersionLab's repository owner and immediate
  permission precedence. It does not rename the native remote, so clone URLs
  remain unchanged.
- **Default branch** configuration is not exposed: stock Lore v0.15.0 has no
  supported CLI or gRPC operation for setting a repository default branch, and
  VersionLab does not invent one.
- **Storage statistics** combine the managed workspace size with the revision
  number reported by `lore history`. Internal filesystem paths are never sent
  to clients.

VersionLab records administrative operations through the process logger. There
is no separate audit table; the structured `repository_audit` lines are the
available operator record.

Historical rows marked failed, pending, or provisioning are hidden and are
not purged at startup. When the original owner retries and Lore can verify
the identity, VersionLab restores the existing row and preserves its history.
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

Set `VERSIONLAB_TEST_LORESERVER` and `VERSIONLAB_TEST_LORE` to exercise authentication, clone, push, and denied operations against the real binaries. Mocks are useful for unit tests but do not prove the Lore integration works.

### Instance policy for new device sign-ins

In **Server settings → Authentication**, **Allow Lore device sign-in** is on
by default. Turn it off to block starting, browser approval, and redemption
of native device sign-in requests through OIDC/RFC 8628 or the Lore Desktop/CLI
gRPC session flow. This setting takes effect without a restart. Its TOML key
is `authentication.allow_lore_device_approval`; an environment override
(`VERSIONLAB_ALLOW_LORE_DEVICE_APPROVAL`) takes precedence.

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
override it with `VERSIONLAB_LORE_DEVICE_CREDENTIAL_LIFETIME_HOURS`.
