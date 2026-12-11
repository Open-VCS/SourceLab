# SourceLab Development and Deployment

## Supported modes

SourceLab must be runnable without Docker. Docker is a packaging and deployment option, not a development requirement.

Supported modes are:

1. native development with SQLite;
2. native single-node execution with SQLite, PostgreSQL, MySQL, or a tested MariaDB version;
3. one SourceLab container with SQLite;
4. one SourceLab container with an external SQL database service.

The application must not require separate `sourcelab-web`, `sourcelab-server`, or `lore-server` containers. One SourceLab process serves the frontend and API and supervises the official `loreserver` child.

## Native development

### Prerequisites

- Go;
- Node.js and the repository's selected package manager;
- the [official Lore CLI](https://github.com/EpicGames/lore/releases) at the version pinned in `config/lore.version` and the matching `loreserver`;
- no Docker daemon;
- no separately installed database server when using SQLite.

Point `SOURCELAB_LORE_BIN` and `SOURCELAB_LORE_SERVER_BINARY` at the binaries if they are not on `PATH`.

### Development configuration

The default development configuration uses local paths:

```dotenv
SOURCELAB_DATABASE_URL=sqlite://./.data/sourcelab.db?mode=rwc
SOURCELAB_LORE_DATA_ROOT=./.data/lore
SOURCELAB_API_BIND=127.0.0.1:8080
SOURCELAB_PUBLIC_URL=http://localhost:8080
```

The application must create the `.data` directory where appropriate, but must not create missing parent directories outside the configured application data root.

`SOURCELAB_LORE_DATA_ROOT` holds Lore repository data. Keep it on persistent storage.

### One-command development workflow

```bash
npm --prefix apps/web ci
just dev
```

`just dev` builds the SvelteKit frontend, then runs the Go backend with the build output and public URL configured:

```bash
npm --prefix apps/web run build
SOURCELAB_WEB_DIR=apps/web/build SOURCELAB_PUBLIC_URL=http://localhost:8080 go run ./cmd/sourcelab
```

The underlying commands remain independently usable:

```bash
go run ./cmd/sourcelab migrate
go run ./cmd/sourcelab serve
npm --prefix apps/web run dev
```

With no argument, `sourcelab` behaves like `sourcelab serve`.

### Native production-style build

Developers can test the single-process production shape without Docker:

```bash
npm --prefix apps/web run build
go build -o .data/bin/sourcelab ./cmd/sourcelab
SOURCELAB_WEB_DIR=apps/web/build ./.data/bin/sourcelab serve
```

In this mode the Go backend serves the compiled frontend assets.

## Database configuration

The runtime backend is selected from `SOURCELAB_DATABASE_URL`:

```text
sqlite://./.data/sourcelab.db?mode=rwc
[REDACTED:connection_string]127.0.0.1:5432/sourcelab?sslmode=disable
[REDACTED:connection_string]127.0.0.1:3306/sourcelab
```

The database layer configures connection pooling, backend detection, and dialect-specific behaviour. Sensitive values must not be logged.

GORM's additive `AutoMigrate` builds a fresh schema from the current models. `migrate` is safe to repeat and does not start Lore.

## Web sign-in throttling

See [Web sign-in throttling](LOGIN_THROTTLING.md) for the built-in limits and safe reverse proxy configuration.

## Browser two-factor authentication

See [Browser two-factor authentication](BROWSER_TOTP.md) for enrollment and key configuration.

## Operator password reset

`sourcelabctl` is a small operator CLI shipped in the application image beside
`sourcelab`. It uses the same `SOURCELAB_DATABASE_URL` as the server, so it can
reset an account without the old password or direct database edits:

```bash
docker exec -it sourcelab sourcelabctl passwd <username>
```

The identifier is matched case-insensitively against usernames and email
addresses. The command prompts for the new password twice with terminal echo
disabled, refuses an empty or mismatched value, and reports only success or
failure. Passwords are never accepted as arguments or environment variables.
Existing browser sessions for the account are invalidated.

Run it from an interactive terminal (`-it` for Docker). For a native
deployment, build `./cmd/sourcelabctl` and run it with the same environment
used by the server.

## SQLite mode

SQLite is supported for native development and lightweight single-node installations.

Required SQLite settings:

- `PRAGMA foreign_keys = ON`;
- WAL journal mode;
- a busy timeout;
- bounded connection count;
- database and repository data on reliable local storage;
- one active SourceLab application instance per database file.

SQLite is not supported for multi-replica deployments.

A lightweight Docker deployment may contain only one application container:

```text
Docker
└── sourcelab
    ├── SourceLab process and supervised loreserver
    ├── SQLite database file
    └── Lore repository storage
```

The database file and Lore data must live on persistent storage.

### Non-root container and existing data

The image starts SourceLab and its stock Lore child as UID/GID `10001:10001`.
It does not start as root, change mounted ownership, or require a privileged
container. SourceLab must be able to read and write `/data`, including existing
database, Lore storage and TLS files; any separately mounted config, certificate
or secret files must also be readable by this user. Do not make private keys or
secrets world-readable.

- **New Compose install with a host bind mount:** on standard Linux Docker,
  prepare `./data` with `sudo install -d -m 0750 -o 10001 -g 10001 ./data`.
  Compose binds this existing host directory directly; it does not use a
  Docker-managed volume. Mount the same directory at `/data` when using
  `docker run`. Data in an unmounted container does not survive replacement.
#### Migrate an existing bind mount once

Previous images could create files owned by root or another UID, including
`/data/sourcelab.toml` with mode `0600`. A new image cannot change or bypass
the permissions of a mounted host directory. If the existing directory is
already accessible to the configured runtime UID, no migration is needed.
Otherwise, an administrator must grant access once. A permission error is not
a request to initialise new data.

Stop all SourceLab processes using the data directory and take a backup.
Pull the updated **standard SourceLab image** you intend to start after the grant.
Set `DATA` to the **actual absolute host path** already bound to `/data`.
Run the read-only preflight and the grant on that path, then start the
original service. Do not change its bind mount or add migration to startup. The normal image is also the migration image.

```sh
DATA=/absolute/path/to/existing/data
TARGET_UID=10001
IMAGE=ghcr.io/open-vcs/sourcelab:latest # Use the same updated image reference as your service.
migrate_sourcelab_data() {
  docker run --rm --network none --read-only --user 0:0 --no-healthcheck --cap-drop ALL \
    --cap-add DAC_OVERRIDE --cap-add FOWNER --security-opt no-new-privileges \
    --mount "type=bind,src=$DATA,dst=/data,bind-recursive=disabled${2:-}" \
    "$IMAGE" migrate-data "$1" --uid "$TARGET_UID"
}
migrate_sourcelab_data --check ,readonly
migrate_sourcelab_data --apply
```

The temporary UID 0 override applies only to the explicit `migrate-data` command.
Normal startup still refuses root; the command does not launch the application
or Lore. There is no separate image to pull. With Podman, use `podman run`
and replace `bind-recursive=disabled` with `bind-nonrecursive`. Keep any
existing user-namespace mapping. Do not add `:U`, which changes ownership.

`--check` scans without changing files; `--apply` also confirms the storage
supports POSIX ACLs before touching existing data. It grants only the target
UID and preserves file contents, ownership, and existing identities. It does
not enable privileged mode, run the application, copy data, grant public
access, or require a repeat on normal startup. Repeating the same grant is
safe after an interrupted run. Keep SourceLab stopped if either command fails.

The command refuses unrelated access ACLs, hard-linked regular files, nested
mounts, or missing physical instance configuration. It does not follow
symlinks or touch files outside this mount. Config, backup locations, TLS
files and secret files that are mounted separately must be assessed
separately; do not point the command at a parent directory or unrelated
storage. External SQL database state is not modified by the command.

Use a non-root container UID for `TARGET_UID`. For a rootless engine the command
must see the same UID mapping as the service, and its namespace must already
have authority to manage the files. Rootless Docker can migrate files it
created under its own namespace UID 0; it cannot migrate files that belong
to host root or to another namespace without an administrator's grant.
On filesystems without POSIX ACL support, ask the storage administrator to
grant access to the actual mapped identity using native permission controls.

#### Rootless engines and pre-existing access

The startup process, SourceLab and the bundled Lore server always use a
non-root identity. The image does not add capabilities to read host files.
The default HOME is `/home/sourcelab`, owned by UID/GID `10001:10001`
with mode `0700`. When selecting a different non-root identity, set `HOME`
to an absolute path that identity can already read, write, and enter. For
example, set `HOME=/home/custom` and bind a private directory there that the
engine's mapped UID/GID can access. SourceLab does not create a temporary home
or change ownership. An invalid, inaccessible, or `/tmp` home stops startup
before opening the database or starting Lore. The same non-root identity must have read/write access to the bound data.
A denied existing config is reported as an access error, not initialized again.

For rootless Podman, its user namespace can map the unprivileged host account
that already owns the bind directory to the image's UID/GID, preserving the
same host files and their ownership. For example, use
`--userns=keep-id:uid=10001,gid=10001` with the existing bind mount. This
does not grant access to files owned by a different host account. Rootless
Docker has a different mapping model; use the mapped identity configured by
that engine rather than assuming container UID 10001 is host UID 10001.

Files that the previous conventional Docker image created as host root with
mode 0600 cannot be recovered by an unprivileged container process alone.
Use the explicit `migrate-data` command from the standard image for this case.
Nothing is migrated automatically on a running host.

SourceLab Runner is a separate package. Its Linux services run as dedicated
unprivileged users, and its Docker and Kubernetes CI jobs run the configured
job image as UID/GID `65532:65532`, even if the base image defaults to root.
Use job images compatible with that user; do not rely on package installation
or other root-only commands at job startup.


## PostgreSQL mode

PostgreSQL is the recommended backend for hosted, larger, or multi-replica deployments.

```text
Docker Compose or native services
├── sourcelab
└── postgres
```

Example Compose topology:

```yaml
services:
  sourcelab:
    image: ghcr.io/open-vcs/sourcelab:latest
    depends_on:
      postgres:
        condition: service_healthy
    environment:
      SOURCELAB_DATABASE_URL: [REDACTED:connection_string]postgres:5432/sourcelab?sslmode=disable
      SOURCELAB_PUBLIC_URL: https://source.example.com
      SOURCELAB_LORE_PUBLIC_URL: lores://lore.example.com:41337
      SOURCELAB_LORE_DATA_ROOT: /data/lore
      SOURCELAB_LORE_TLS_DIR: /data/lore/tls
      SOURCELAB_LORE_SERVER_BINARY: /usr/local/bin/loreserver
      SOURCELAB_LORE_BIN: /usr/local/bin/lore
    volumes:
      - ./data:/data
    ports:
      - "8080:8080"
      - "41337:41337/tcp"
      - "41337:41337/udp"
      - "127.0.0.1:41339:41339/tcp"
    healthcheck:
      test: ["CMD", "curl", "-fsS", "http://127.0.0.1:8080/ready"]
      interval: 30s
      timeout: 5s
      retries: 5

  postgres:
    image: postgres:18
    environment:
      POSTGRES_DB: sourcelab
      POSTGRES_USER: sourcelab
      POSTGRES_PASSWORD: change-me
    volumes:
      - ./postgres-data:/var/lib/postgresql/data
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U sourcelab -d sourcelab"]
      interval: 10s
      timeout: 5s
      retries: 10

```

This example intentionally has one SourceLab application service.

## MySQL and MariaDB mode

A MySQL-family deployment has the same application topology:

```text
Docker Compose or native services
├── sourcelab
└── mysql or mariadb
```

Use a `mysql://` database URL and a UTF-8 configuration suitable for full Unicode source, user, issue, and project metadata.

A release may claim MySQL support only after schema creation, integration tests, backup, and restore have passed against its declared MySQL version.

A release may claim MariaDB support only after the same suite has passed against its declared MariaDB version. Driver compatibility alone is not sufficient evidence.

### Database integration checks

The CI workflow runs the same SourceLab startup/migration and HTTP persistence
smoke against a temporary on-disk SQLite database and disposable PostgreSQL 18,
MySQL 8.4, and MariaDB 11.8 services. Every cell creates a fresh schema, reopens
and migrates it after writing data, and checks that accounts, sessions, and
administrative and private-repository access still work. The test asserts the
actual engine and server series, including distinguishing MariaDB from MySQL.

Run the file-backed cell locally:

```sh
SOURCELAB_TEST_DATABASE_ENGINE=sqlite go test -count=1 -v -run '^TestDatabaseMatrix$' ./cmd/sourcelab
```

To reproduce a server cell, start a fresh service using the matching image and
test-only environment in the CI workflow. Bind its database port to a temporary
loopback host port. Set `SOURCELAB_TEST_DATABASE_ENGINE` (`postgres`, `mysql`, or
`mariadb`), `SOURCELAB_TEST_DATABASE_PORT`, and
`SOURCELAB_TEST_DATABASE_VERSION_PREFIX` before running the same Go test.
The harness only accepts the service port, not an arbitrary connection URL.
Do not point it at an existing database.

These jobs cover application metadata. They are not backup/restore certification,
an exhaustive upgrade suite, or a test of replicas, production TLS, or native
Lore storage.

PostgreSQL remains the recommended and first supported backend for multiple SourceLab replicas.

## Backup and restore

Stop SourceLab before taking a production backup so repository writes are
quiescent, then archive the database and both storage roots in one verified
file:

```bash
sourcelab backup /backups/sourcelab-$(date +%Y%m%dT%H%M%SZ).tar.gz
sourcelab verify /backups/sourcelab-20261206T000000Z.tar.gz
```

The archive records the SourceLab and pinned Lore versions, the database
backend, every archived path, and SHA-256 checksums. PostgreSQL backups require
`pg_dump`; MySQL/MariaDB backups require `mysqldump` or `mariadb-dump`. SQLite
uses a built-in `VACUUM INTO` snapshot.

Restore is destructive and requires `--confirm`:

```bash
sourcelab restore /backups/sourcelab-20261206T000000Z.tar.gz --confirm
```

The archive never contains the Lore signing key, database credentials, or
environment secrets. Back up `SOURCELAB_LORE_SIGNING_KEY_FILE` separately.
See `Docs/BACKUP_RESTORE.md` for the complete procedure, overwrite semantics,
and backend-specific requirements.

## Lore native transports and TLS

SourceLab separates the addresses it dials locally from the endpoints it
advertises. The internal HTTP listener (`SOURCELAB_API_BIND`, usually
`127.0.0.1:8080` or `0.0.0.0:8080`) exists only for local dialing and health
checks. It is never written into Lore's configuration or a clone URL.

Two public values drive everything else:

- `SOURCELAB_PUBLIC_URL` is the externally reachable HTTP origin for the UI,
  REST API, OIDC discovery, JWKS, and Lore's `auth_url` callbacks.
- `SOURCELAB_LORE_PUBLIC_URL` is the native Lore endpoint advertised to
  clients. `lore://host:41337` is plaintext; `lores://host:41337` requires TLS.

The advertised OIDC discovery issuer, signing issuer (`iss`), JWKS URL, and
`auth_url` default to `SOURCELAB_PUBLIC_URL`, not the loopback listener. The
first `[server.auth] jwt_issuer` is therefore the external discovery issuer,
which every client must be able to reach. If `SOURCELAB_PUBLIC_URL` is itself
loopback (local development), loopback defaults are accepted. If it is publicly
reachable, a loopback advertised endpoint is rejected because remote clients
could not use it.

Explicit overrides, all optional:

```text
SOURCELAB_LORE_AUTH_DISCOVERY_ISSUER
SOURCELAB_LORE_AUTH_ISSUER
SOURCELAB_LORE_AUTH_URL
SOURCELAB_LORE_AUTH_JWKS_URL
SOURCELAB_LORE_AUTH_AUDIENCE
SOURCELAB_LORE_AUTH_OIDC_CLIENT_ID
```

### Internal authentication HTTPS

For a public HTTPS deployment, map the public hostname to `127.0.0.1` **inside
the SourceLab container only**. The supplied Compose file does this when
`SOURCELAB_PUBLIC_HOST` is set:

```dotenv
SOURCELAB_PUBLIC_URL=https://sourcelab.example.com
SOURCELAB_PUBLIC_HOST=sourcelab.example.com
```

Replace `sourcelab.example.com` with your deployment's public hostname. If
your Compose file already maps that hostname to `127.0.0.1` via `extra_hosts`,
keep that mapping. Map any separate HTTPS hostnames used for discovery, JWKS,
or `auth_url` the same way. Do not change public DNS. SourceLab binds the
advertised HTTPS port(s) on `127.0.0.1` and serves auth routes over HTTP/1.1
and HTTP/2 (including gRPC) before starting the official Lore server. Do not
publish the internal port or bind another container service to it. Port 443
requires a container network namespace that permits unprivileged binding on
443 (as in standard Docker bridge networking); if your runtime reserves it,
use an allowed public HTTPS port or configure that namespace's
`net.ipv4.ip_unprivileged_port_start`. No privileged container is needed.
Existing loopback HTTP development URLs still use the HTTP listener.

`SOURCELAB_INTERNAL_TLS_MODE=auto` is the default. It persists a private CA
and leaf under `/data/lore/internal-tls` (relative to `SOURCELAB_LORE_DATA_ROOT`
if overridden) and renews them automatically. Keep that directory private
and on persistent storage. The CA is added to the system trust bundle for
the managed child only; it is not installed in the container or on clients.

To use your own internal certificate, use a Compose override to mount the
files read-only and set
`SOURCELAB_INTERNAL_TLS_MODE=manual`, `SOURCELAB_INTERNAL_TLS_CERT_FILE`,
`SOURCELAB_INTERNAL_TLS_KEY_FILE`, and `SOURCELAB_INTERNAL_TLS_CA_FILE`.
Use a certificate covering every mapped auth hostname and a CA bundle with
the root and any intermediates not in the certificate file. SourceLab
validates the files before launching Lore. Restart SourceLab after replacing
manual files.

The JWT issuer and advertised auth URLs are unchanged. External clients
continue to reach the reverse proxy and must trust its TLS certificate;
loreserver does not. The internal certificates are also independent of the
native `lores://` listener certificates.

### Ports

The supervised `loreserver` publishes:

```text
41337/tcp   native gRPC
41337/udp   native QUIC
41339/tcp   unauthenticated Lore health endpoint (loopback recommended)
```

`SOURCELAB_LORE_PORT` and `SOURCELAB_LORE_HEALTH_PORT` change these defaults.
`SOURCELAB_LORE_BIND_HOST` defaults to loopback; the container image sets
`0.0.0.0` so published mappings reach the child. Publish `41337` on both TCP
and UDP; a TCP-only mapping breaks clones and pushes that use QUIC.

### TLS modes

`lores://` requires a certificate. Three modes are supported:

1. **Generated persistent certificate (default for `lores://`).** SourceLab
   creates a CA and leaf under `SOURCELAB_LORE_TLS_DIR` (default
   `<SOURCELAB_LORE_DATA_ROOT>/tls`), reuses them across restarts, and logs the
   leaf SHA-256 fingerprint. SANs include the `SOURCELAB_LORE_PUBLIC_URL` host
   plus `localhost`, `127.0.0.1`, and `::1`. Private keys are written with mode
   `0600`. Distribute `ca.crt` to native clients that must trust the endpoint.
2. **Operator certificate.** Set `SOURCELAB_LORE_TLS_CERT_FILE` and
   `SOURCELAB_LORE_TLS_KEY_FILE`, optionally `SOURCELAB_LORE_TLS_CHAIN_FILE`.
   The same pair is rendered into both `[server.grpc.certificate]` and
   `[server.quic.certificate]`; the chain is rendered only when supplied. A
   certificate from a private CA needs the chain for the readiness probe to
    verify it; without a chain the probe uses the system trust store. Use a
    Compose override to mount `./certs` read-only at `/etc/sourcelab/tls` and
    point the certificate settings at `/etc/sourcelab/tls/<name>`.
3. **Explicit plaintext (`lore://`).** No certificate is used. This is the
   development default when `SOURCELAB_LORE_PUBLIC_URL` uses `lore://`.

The full TLS environment:

```text
SOURCELAB_LORE_TLS_CERT_FILE
SOURCELAB_LORE_TLS_KEY_FILE
SOURCELAB_LORE_TLS_CHAIN_FILE
SOURCELAB_LORE_TLS_DIR
SOURCELAB_LORE_TLS_GENERATE        # default true for lores://
SOURCELAB_LORE_TLS_INSECURE        # explicit development-only opt-in
```

If `lores://` is advertised and no certificate can be produced, startup fails
closed unless `SOURCELAB_LORE_TLS_INSECURE=true` is set explicitly. Insecure
mode only permits a plaintext listener; it never disables certificate
verification on an active TLS listener. SourceLab never sets
`verify_client_certs = true` and never disables server or client verification.

The internal authenticated readiness probe uses the public TLS listener with
certificate verification: the generated CA (or the supplied chain) is the trust
anchor and the advertised host is the verification name. There is no plaintext
internal bypass when gRPC TLS is active.

### Reverse proxies

Nginx Proxy Manager and ordinary HTTP reverse proxies can front port 8080 for
the UI, REST API, OIDC discovery, JWKS, and `auth_url` over HTTPS. They cannot
proxy Lore's QUIC transport: QUIC is UDP and NPM has no UDP stream support, and
an HTTP proxy cannot carry it. Publish `41337/udp` directly to `loreserver` and
let loreserver terminate QUIC TLS. gRPC on `41337/tcp` is also best published
directly; if a stream-capable TCP proxy is used, it must pass TLS through
rather than terminate it, or clients will see the proxy certificate while QUIC
still presents the loreserver certificate.

Never terminate TLS for `lores://` at a proxy: the advertised host and the
certificate the client validates must belong to the loreserver listeners.

### Authentication

SourceLab remains the token issuer and permission authority and always
configures Lore authentication, so the child never runs unauthenticated. The
effective issuer, JWKS, and callback values are rendered into Lore's
`[server.auth]` configuration. See `Docs/LORE_INTEGRATION.md`.

Native clients authenticate with a SourceLab-issued Lore token:

```bash
lore auth login lores://lore.example.com:41337/owner/repo --token-type lore --token <token>
```

`LORE_TOKEN` can supply the token to the login command only. Interactive
browser sign-in through OIDC is not part of this build. The OIDC device flow is
being added separately; until it lands, the discovery document exists for
issuer advertisement and token validation, not browser login.

## SourceLab operational logs

See [SourceLab operational logs](OPERATIONAL_LOGS.md) to opt into JSON events and configure log collection.

## Lore telemetry

Lore 0.15.0 creates OpenTelemetry `ObservableGauge` instruments for server, IO
pool, and runtime counters. A stock SourceLab deployment configures no OTLP
exporter, so the OpenTelemetry SDK has no meter reader to invoke those
gauge callbacks. On startup the child therefore logs an `ERROR` event with
`log.logger=opentelemetry_sdk`, `name=InstrumentCreationFailed`, and the
message `Callbacks for this ObservableGauge will not be invoked. Check View
Configuration.` for instruments such as
`lore.server.open_file_descriptors` and `lore.io.pool.queued`. This is an
upstream diagnostic, not a SourceLab startup failure: the server still becomes
ready, and **no metrics are emitted without a collector**.

SourceLab drops exactly those events from the forwarded child logs when no
exporter is configured. All other child lines, levels, and ordering are
preserved, and an inherited `RUST_LOG` is left untouched. No Rust logging is
disabled.

To collect Lore metrics, point the managed child at an OTLP collector:

```text
SOURCELAB_LORE_OTLP_ENDPOINT=http://otel-collector:4317
SOURCELAB_LORE_OTLP_QUEUE_SIZE=2048
SOURCELAB_LORE_OTLP_TIMEOUT_MILLIS=10000
```

`SOURCELAB_LORE_OTLP_ENDPOINT` enables the exporter; the queue size and
timeout are optional and default to `2048` and `10000` milliseconds. When the
endpoint is set, SourceLab renders the complete upstream `[telemetry.exporter]`
table (`endpoint`, `queue_size`, and `timeout` are all required), the gauge
callbacks run, and the diagnostic is no longer filtered so any remaining
export failure stays visible. Without a collector, leave the endpoint unset.

## Application image

Use a multi-stage build:

1. install frontend dependencies;
2. build the SvelteKit application;
3. build the Go binaries from `./cmd/sourcelab` and `./cmd/sourcelabctl`;
4. copy the Go binaries, frontend assets, and the official `lore` and `loreserver` binaries into a minimal runtime image;
5. launch one SourceLab process.

The final image should not include frontend development dependencies, the Go toolchain, source code, or a permanent Node.js runtime.

`docker compose -f docker-compose.yml -f docker-compose.build.yml up --build` builds and starts this image from a source checkout. The base `docker-compose.yml` alone runs the published image, so it also works without the source tree.

### Build with pre-staged official Lore archives

By default, the Dockerfile fetches the pinned Epic release. To avoid reaching
GitHub for the Lore inputs at build time, keep the official archives in
operator-controlled storage outside the repository being built. Stage the
original files under an `archives/` directory in a dedicated BuildKit context.
On a connected preparation host you can populate that directory with:

```sh
scripts/lore-release-archives.sh download amd64 /srv/sourcelab-input/archives
scripts/lore-release-archives.sh download arm64 /srv/sourcelab-input/archives
```

For a single-architecture build, only that architecture's two archives are
required. Copy or mount the staged context on the builder, then run:

```sh
docker buildx build --platform linux/amd64 --load \
  --build-context lore-archives=/srv/sourcelab-input \
  -t sourcelab:staged .
```

The [named build context](https://docs.docker.com/build/concepts/context/#named-contexts)
replaces the download stage. Installation has no build networking and fails
if an archive is missing or fails its pinned SHA-256 check. The final image
contains the unmodified official binaries, not the archives. The full image
still needs its base images, system packages and Go, npm and Rust dependencies
from reachable registries or prepared mirrors/caches. This is not a fully
offline build.

To test only installation from staged inputs, use the same build context with
`--target lore-bin --no-cache --network=none --output type=local,dest=./lore-stage`
instead of `--load -t sourcelab:staged`. The outputs are in `lore-stage/out/`.
This disables networking inside build commands; BuildKit may still need to
resolve the Dockerfile frontend and base image outside those commands.

CI builds and publishes the same image for `linux/amd64` and `linux/arm64` to `ghcr.io/open-vcs/sourcelab` on pushes to the default branch and on `v*` tags. Pull the published image instead of building it locally:

```bash
docker pull ghcr.io/open-vcs/sourcelab:latest
```

## Ports and routing

Production SourceLab exposes:

- one public HTTP endpoint for frontend assets, REST API routes, authentication, health, and readiness;
- Lore's gRPC and QUIC ports for native clients.

Additional ports should be added only for a real Lore transport requirement. They remain endpoints of the same SourceLab application.

During frontend development, Vite may use a separate local port and proxy API requests to the Go server.

## Persistence

Persistent data includes:

- the SQLite database file or external SQL database data;
- Lore repositories;
- instance secrets and keys where they are not supplied externally.

Application binaries and images remain disposable. See [Web session credential storage](WEB_SESSION_STORAGE.md) for session upgrade and rollback behavior.

## Health and readiness

SourceLab exposes:

- liveness: `GET /health`, the process is running;
- readiness: `GET /ready`, the database and the supervised Lore process are usable;
- diagnostics: database backend, schema status, and Lore process version and gRPC address.

`/ready` reports a database component and a Lore component. It returns unhealthy when the database cannot be pinged, the Lore process is not configured, the process is shutting down, or Lore readiness fails.

## Backup and restore

### SQLite

A supported SQLite backup must use the SQLite online backup API or another consistency-safe mechanism. Copying a live database file without coordination is not sufficient.

### PostgreSQL

Use a PostgreSQL-consistent dump and restore workflow.

### MySQL and MariaDB

Use a database-consistent dump or physical backup method supported by the selected server and deployment model.

### Shared data

Every backend backup must also include:

- Lore repository storage;
- instance configuration;
- secrets and signing keys;
- active SourceLab and Lore versions;
- active database engine and version.

The backup workflow must coordinate metadata and repository state, and restore must be tested in a clean environment for every database family SourceLab claims to support.

## Scaling

SQLite mode is single-instance only.

PostgreSQL is required for the first supported multi-replica SourceLab release. MySQL-family multi-replica support may be added after locking and concurrency behaviour is tested.

Lore's native transport is served by the supervised daemon; a multi-replica deployment must not give independent writable copies of the same repository. Dedicated workers, external object storage, and other services are later operational optimisations and must not turn the initial application into unnecessary microservices.

See [Prometheus metrics](PROMETHEUS.md) for opt-in application monitoring.
