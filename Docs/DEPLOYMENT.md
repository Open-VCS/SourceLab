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

After connecting, SourceLab allows up to 120 seconds by default for schema
changes and the administrator bootstrap check. Set
`database.migration_timeout_seconds` (1–1800 seconds) in
**Administration → Backups and recovery → Database** or in `sourcelab.toml`.
`SOURCELAB_DATABASE_MIGRATION_TIMEOUT_SECONDS` overrides TOML. Changes take
effect on the next startup or manual `migrate`; connection setup has a
separate 30-second budget. If schema changes time out, check database
health and blocking operations before raising the limit.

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

### Non-root containers and persistent storage

The supplied Compose file drops all Linux capabilities and sets
`no-new-privileges` for SourceLab and its official Lore subprocess.
For a separately maintained stack, these are runtime settings, not image
settings: pulling a newer image alone does not apply them. The equivalent
flags on Linux container engines are `--cap-drop=ALL` and
`--security-opt=no-new-privileges`.

The standard image starts SourceLab and its official Lore child as
`1000:1000` with a private `HOME=/home/sourcelab`. It refuses to start as
root and never changes ownership on the host. Use a local Docker-managed
volume for a fresh installation if you do not need a specific host path:

```sh
docker volume create sourcelab-data
docker run -d --name sourcelab \
  --cap-drop=ALL --security-opt=no-new-privileges \
  -p 8080:8080 -p 41337:41337/tcp -p 41337:41337/udp \
  --mount type=volume,src=sourcelab-data,dst=/data \
  ghcr.io/open-vcs/sourcelab:latest
```

The supplied Compose file instead uses a short bind mount. With conventional
Docker and no user-namespace remapping, prepare a **new, empty** bind directory
with `sudo install -d -m 0750 -o 1000 -g 1000 ./data`.

When using a bind mount with rootless Docker, container UID/GID 1000 may not
be host UID/GID 1000. Use the effective mappings from the same daemon
(`/proc/self/uid_map` and `/proc/self/gid_map` inside a disposable container
with the same namespace settings). A rootless Podman bind can map the
unprivileged host account that already owns the directory to the image's
identity with `--userns=keep-id:uid=1000,gid=1000`. This only maps an identity;
it does not grant access to files owned by someone else. Preserve the
appropriate SELinux labels on systems that enforce them.

A custom non-root `--user UID:GID` is supported. Provide a private, writable
absolute `HOME` for that identity and provision its persistent mount using the
effective host mapping. Root, an inaccessible HOME, and `/tmp` as HOME are
rejected. Separately mounted configuration, TLS files and secrets must also
be readable by the runtime user. Grant only the access the service needs; do
not make private keys or secrets world-readable. If persistent configuration
cannot be opened or written, startup reports the mapped identity and the
underlying error; it does not initialize over existing data.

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

Native clients may also use gRPC on the advertised **web authentication**
origin (`auth_url`), independent of the TLS connection to the native Lore
port. Keep native clients' HTTP/2 route to the auth origin gRPC-capable:
intermediaries must forward the response message and its final
`grpc-status` trailer. An HTTP/1.1 upstream hop is only usable when its
proxy preserves trailers. A successful HTTP status or a working browser
login does not verify this path.

[Cloudflare Tunnel supports gRPC only over private subnet
routing](https://developers.cloudflare.com/cloudflare-one/networks/connectors/cloudflare-tunnel/use-cases/grpc/),
not public hostnames. A public Tunnel can still serve the normal website,
but do not advertise it as the only native gRPC auth endpoint. Use a
reachable, trusted HTTPS auth endpoint on a gRPC-capable path instead. To use the
existing native TCP port for that endpoint, see [shared-port Lore and
authentication](LORE_SHARED_PORT.md).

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

### Deploy from a source checkout

`just deploy` runs `scripts/deploy.mjs` against the host and directory in `.env`:

```dotenv
SOURCELAB_DEPLOY_HOST=user@example.com
SOURCELAB_DEPLOY_PATH=/opt/sourcelab
```

The script builds the frontend locally as a preflight check, then uses `rsync`
to copy the complete Docker build context: `.dockerignore`, `go.mod`/`go.sum`,
`config/`, `cmd/`, `internal/`, `apps/`, `scripts/`, `tools/`, `Dockerfile`,
both Compose files, and `.env.prod`. It then runs
`docker compose -f docker-compose.yml -f docker-compose.build.yml up -d --build`
on the server.

Prerequisites:

- local Node.js and npm with `apps/web` dependencies installed;
- local `rsync` and `ssh`;
- a local `.env.prod` with the production Compose environment (it is copied to
  `.env` on the server and excluded from the image build context);
- a remote Docker Engine with the Compose plugin, write access to
  `SOURCELAB_DEPLOY_PATH`, and network access for base images plus Go, npm,
  Rust, and pinned Lore release downloads.

`SOURCELAB_DEPLOY_PATH` must be absolute. Run `just deploy` so the justfile
loads `.env`; exporting both variables works too.

### Pin a published image

The supplied Compose file uses `ghcr.io/open-vcs/sourcelab:latest` by default.
It follows published GitHub Releases from the `stable` branch. Until that branch
first publishes, the alias keeps pointing to the image that was already
there. To follow `main` through the Dev channel, opt in explicitly in the
Compose project's `.env` file:

```dotenv
SOURCELAB_IMAGE=ghcr.io/open-vcs/sourcelab:dev
```

Checking out a release on Git does not select its container image. See the
[build identity guide](SOURCELAB_BUILD_VERSION.md) for the full channel policy.

To stay on one published release, set `SOURCELAB_IMAGE` in the Compose
project's `.env` file. Use the full reference of a tag that has been published,
for example:

```dotenv
SOURCELAB_IMAGE=ghcr.io/open-vcs/sourcelab:0.1.0-alpha.1
```

For repeatable deployments, use the published multi-platform index reference
`ghcr.io/open-vcs/sourcelab@sha256:…` with the full digest instead. Confirm the
image reference before deploying:

```sh
docker compose config --images
```

Before upgrading an existing installation, record its current image digest
and take a matching [backup](BACKUP_RESTORE.md). An image pin does not reverse
database or repository format changes. Changing the image reference does not
change the bind mount, runtime user, or configuration.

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

PostgreSQL is required for the f…6111 tokens truncated…ing(filepath.Separator)) {
				collision = true
				break
			}
		}
		if !collision {
			if path, err := os.MkdirTemp(parent, ".sourcelab-mirror-"); err == nil {
				return path
			}
		}
	}
	return ""
}

func canonicalMirrorPath(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(canonicalMirrorPath(parent), filepath.Base(path))
}

func cmdServe(ctx context.Context, cfg config) error {
	return serve(ctx, cfg, serveOptions{stdout: os.Stdout, stderr: os.Stderr})
}

func serve(ctx context.Context, cfg config, opts serveOptions) (retErr error) {
	if opts.stdout == nil {
		opts.stdout = os.Stdout
	}
	if opts.stderr == nil {
		opts.stderr = os.Stderr
	}
	unlockBackup, err := lockServingBackup(cfg)
	if err != nil {
		return fmt.Errorf("scheduled backup service lock: %w", err)
	}
	defer unlockBackup()
	db, err := openMigratedDatabase(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := db.Close(); retErr == nil && closeErr != nil {
			retErr = closeErr
		}
	}()
	cfg, err = reconcileConfiguration(ctx, db, cfg, opts.stderr)
	if err != nil {
		return err
	}
	var cleanPackages func(context.Context) error
	packages, err := openPackageStore(ctx, db, cfg)
	if err != nil {
		return err
	}
	if packages != nil {
		defer func() {
			if closeErr := packages.Close(); retErr == nil && closeErr != nil {
				retErr = closeErr
			}
		}()
	}
	remotePackages, err := openRemotePackageStore(ctx, db, cfg)
	if err != nil {
		return err
	}
	stopReload := listenConfigurationReload(ctx, cfg.configuration, opts.stderr)
	defer stopReload()
	cli, err := lore.Open(cfg.loreBinary)
	if err != nil {
		return err
	}

	mirrorConfigPath := cfg.configurationPath
	if cfg.configuration != nil {
		mirrorConfigPath = cfg.configuration.Path()
	}
	mirrorManifest, stopMirrorManifest := watchMirrorManifest(ctx, mirrorConfigPath, func() string {
		return lookupRuntimeSetting(cfg.configuration, "mirroring.peer_manifest", "", "SOURCELAB_MIRROR_PEER_MANIFEST")
	}, opts.stderr, 5*time.Second)
	defer stopMirrorManifest()
	mirrorWorkspace := prepareMirrorWorkspace(cfg.repoRoot, cfg.loreDataRoot)
	if mirrorWorkspace == "" {
		fmt.Fprintln(opts.stderr, "sourcelab: WARNING: unable to prepare private repository mirror scratch storage")
	} else {
		defer os.RemoveAll(mirrorWorkspace)
	}
	var mirrorRunner mirrorjob.Runner

	listener := opts.listener
	if listener == nil {
		listener, err = net.Listen("tcp", cfg.bindAddress)
		if err != nil {
			return err
		}
	}
	defer func() { _ = listener.Close() }()

	internalBase := dialableBaseURL(listener.Addr())
	endpoints, endpointWarnings, err := resolveLoreEndpoints(cfg.publicURL, internalBase, cfg.configuration)
	if err != nil {
		return err
	}
	for _, warning := range endpointWarnings {
		fmt.Fprintf(opts.stderr, "sourcelab: WARNING: %s\n", warning)
	}

	signingKeyPEM, err := loadSigningKey(cfg)
	if err != nil {
		return err
	}
	if cfg.loreJWTSecret == "" {
		cfg.loreJWTSecret = authapi.TemporaryLoreJWTSecret()
	}
	runnerCheckout := new(runnerCheckoutResolver)
	credentials := newManagedTokenStore(managedTokenStoreOptions{
		Persistent:    loreauth.RepositoryTokenStore{DB: db, Personal: loreauth.SQLTokenStore{DB: db}, RunnerCheckout: runnerCheckout},
		Issuer:        endpoints.Signing,
		Audience:      cfg.loreAudience,
		PublicURL:     cfg.publicURL,
		LorePublicURL: cfg.lorePublicURL,
	})
	policyDB, err := store.OpenGORMFromDB(db)
	if err != nil {
		return fmt.Errorf("configure repository creation policy: %w", err)
	}
	authService, err := loreauth.New(loreauth.Options{
		Issuer:        endpoints.Signing,
		Audience:      cfg.loreAudience,
		SigningKeyPEM: signingKeyPEM,
		LegacySecret:  cfg.loreJWTSecret,
		Tokens:        credentials,
		Users:         loreauth.SQLUserDirectory{DB: db},
		Repositories:  loreauth.SQLRepositoryAccess{DB: db},
		CanCreateRepository: func(ctx context.Context, user string) (bool, error) {
			return instance.CanCreate(ctx, policyDB, cfg.configuration, instanceconfig.AllowUserRepositoryCreationKey, user)
		},
		Devices:         loreauth.SQLDeviceStore{DB: db},
		OIDCClientID:    cfg.loreOIDCClientID,
		PublicURL:       cfg.publicURL,
		LorePublicURL:   cfg.lorePublicURL,
		DiscoveryIssuer: endpoints.Discovery,
	})
	if err != nil {
		return fmt.Errorf("configure Lore auth service: %w", err)
	}
	credentials.setSigner(authService.Signer())
	// UI-issued Lore tokens must verify against the same JWKS stock Lore uses.
	authapi.SetLoreTokenIssuer(func(userID, username, jti, scopes string, expiresAt time.Time) (string, error) {
		return authService.IssueForUser(userID, username, jti, scopes, expiresAt)
	})

	loreConfig, err := supervisorConfig(cfg, authService, endpoints, opts.stderr)
	if err != nil {
		return err
	}
	internalAuth, err := startInternalAuth(loreConfig.DataRoot, endpoints, authService, cfg.configuration)
	if err != nil {
		return err
	}
	if internalAuth != nil {
		defer internalAuth.Close()
		loreConfig.AuthEnvironment = internalAuth.env
	}
	// Install the generated transport CA for in-process CLI subprocesses as
	// soon as the supervisor prepares it. Waiting until Start returns leaves a
	// window where /ready (or an early API request) can provision a repository
	// against a lores:// listener before the CA is trusted.
	loreConfig.OnTransportTLS = func(rootCAFile string, generated bool) {
		if generated {
			lore.TrustCA(rootCAFile)
		}
	}
	supervisor, err := loreserver.New(loreConfig)
	if err != nil {
		return err
	}
	scrapeMetrics, stopMetrics, err := metrics.Start(
		lookupRuntimeSetting(cfg.configuration, "metrics.bind_address", "", "SOURCELAB_METRICS_BIND_ADDRESS"),
		func() string {
			return lookupRuntimeSetting(cfg.configuration, "metrics.bearer_token", "", "SOURCELAB_METRICS_TOKEN")
		},
	)
	if err != nil {
		return fmt.Errorf("start Prometheus metrics: %w", err)
	}
	defer stopMetrics()
	usageCtx, stopUsage := context.WithCancel(ctx)
	defer stopUsage()
	state := &serviceState{process: supervisor, metrics: scrapeMetrics, usage: instanceusage.Start(usageCtx, cfg.loreDataRoot)}
	remoteScheme := "lore"
	if supervisor.TLSConfigured() {
		remoteScheme = "lores"
	}
	var hookWorker *repositoryhook.Service
	var runMerges func(context.Context, func())
	var runCI func(context.Context)
	var runRepositoryUsage func(context.Context)
	searchContext, stopSearch := context.WithCancel(ctx)
	defer stopSearch()
	searchWorker, searchErr := codesearch.New(searchContext)
	if searchErr != nil {
		fmt.Fprintln(opts.stderr, "sourcelab: code search unavailable (SQLite FTS5 trigram support is required)")
	}
	app := applicationWithRepoOptions(cli, db, cfg.webDir, cfg.repoRoot, state, repoapi.Options{
		CodeSearch:               searchWorker,
		Root:                     cfg.repoRoot,
		PackageBlobs:             packages,
		PackageS3:                remotePackages,
		PackageMaxFile:           cfg.packageMaxFile,
		PackageMaxRepo:           cfg.packageMaxRepo,
		PackageTimeout:           cfg.packageTimeout,
		SetPackageCleanup:        func(clean func(context.Context) error) { cleanPackages = clean },
		MirrorManifest:           mirrorManifest,
		MirrorWorkspace:          mirrorWorkspace,
		MirrorSecretKey:          signingKeyPEM,
		MirrorBinary:             cli.BinaryPath(),
		SetWebhookWorker:         func(w *repositoryhook.Service) { hookWorker = w },
		SetMergeWorker:           func(run func(context.Context, func())) { runMerges = run },
		SetCIWorker:              func(run func(context.Context)) { runCI = run },
		SetRepositoryUsageWorker: func(run func(context.Context)) { runRepositoryUsage = run },
		SetMirrorRunner:          func(r mirrorjob.Runner) { mirrorRunner = r },
		RemoteBaseURL:            remoteScheme + "://" + supervisor.GRPCAddress(),
		PublicRemoteBaseURL:      cfg.lorePublicURL,
		Tokens:                   credentials,
		IssueRepositoryToken:     authService.IssueRepositoryToken,
		IssueRunnerCheckoutToken: authService.IssueRunnerCheckoutToken,
		SetRunnerCheckoutLookup:  runnerCheckout.bind,
	}, cfg.configuration)
	mux := http.NewServeMux()
	mux.HandleFunc(metrics.Path, http.NotFound)
	deviceapi.Register(mux, db, authService, cfg.configuration)
	mux.Handle("/", app)
	mountLoreAuth(mux, authService)

	// The auth listener must be live before the child starts: lore fetches the
	// JWKS and calls UrcAuthApi during startup.
	var mainHandler http.Handler = state.usage.WrapHTTP(mux)
	if scrapeMetrics != nil {
		mainHandler = scrapeMetrics.WrapHTTP(mainHandler)
	}
	server := loreauth.NewHTTPServer(listener.Addr().String(), mainHandler)
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	events := newOperationalLog(cfg, opts.stderr)
	if err := supervisor.Start(ctx); err != nil {
		state.shuttingDown.Store(true)
		_ = shutdownHTTP(server)
		<-serveErr
		// A caller-initiated shutdown during startup is a clean stop, not a
		// deployment failure. Readiness timeouts and real child failures still
		// propagate because they do not wrap context.Canceled.
		if errors.Is(err, context.Canceled) {
			return nil
		}
		events.loreStartFailed(err)
		return err
	}
	events.loreReady(supervisor.TLSEnabled())
	defer func() { events.stopped(retErr) }()

	stopPackageCleanup := startPackageCleanup(ctx, cleanPackages, opts.stderr)
	defer stopPackageCleanup()
	stopBackupScheduler := startScheduledBackups(ctx, cfg, opts.stderr)
	defer stopBackupScheduler()
	stopDatabaseBackupScheduler := startIndependentDatabaseBackups(ctx, cfg, opts.stderr)
	defer stopDatabaseBackupScheduler()

	mirrorCtx, cancelMirror := context.WithCancel(ctx)
	mirrorDone := make(chan struct{})
	if mirrorRunner.DB != nil {
		mirrorRunner.ReportFailure = func(_, status string) {
			events.mirrorFailed(status)
		}
		go func() {
			defer close(mirrorDone)
			mirrorRunner.Run(mirrorCtx, func(error) {
				events.workerUnavailable(true)
			})
		}()
	} else {
		close(mirrorDone)
	}
	stopMirror := func() { cancelMirror(); <-mirrorDone }
	defer stopMirror()
	webhookCtx, cancelWebhook := context.WithCancel(ctx)
	webhookDone := make(chan struct{})
	go func() {
		defer close(webhookDone)
		hookWorker.Run(webhookCtx, func() {
			events.workerUnavailable(false)
		})
	}()
	defer func() { cancelWebhook(); <-webhookDone }()
	branchHookDone := make(chan struct{})
	go func() {
		defer close(branchHookDone)
		hookWorker.RunBranchObserver(webhookCtx, events.branchObservationUnavailable)
	}()
	defer func() { cancelWebhook(); <-branchHookDone }()
	if runCI != nil {
		ciDone := make(chan struct{})
		go func() { defer close(ciDone); runCI(webhookCtx) }()
		defer func() { cancelWebhook(); <-ciDone }()
	}
	if runRepositoryUsage != nil {
		usageDone := make(chan struct{})
		go func() { defer close(usageDone); runRepositoryUsage(webhookCtx) }()
		defer func() { cancelWebhook(); <-usageDone }()
	}
	if runMerges != nil {
		mergeDone := make(chan struct{})
		go func() { defer close(mergeDone); runMerges(webhookCtx, events.mergeQueueUnavailable) }()
		defer func() { cancelWebhook(); <-mergeDone }()
	}

	var runErr error
	var internalErr <-chan error
	if internalAuth != nil {
		internalErr = internalAuth.done
	}
	serverStopped := false
	select {
	case err := <-serveErr:
		serverStopped = true
		if err != nil {
			runErr = fmt.Errorf("serve HTTP: %w", err)
		}
	case <-ctx.Done():
	case err := <-internalErr:
		runErr = fmt.Errorf("serve internal auth HTTPS: %w", err)
	case <-supervisor.Done():
		runErr = fmt.Errorf("Lore child exited unexpectedly: %w", supervisor.Err())
	}

	state.shuttingDown.Store(true)
	stopMirror()
	stopCtx, cancel := context.WithTimeout(context.Background(), supervisor.ShutdownTimeout())
	stopErr := supervisor.Stop(stopCtx)
	cancel()
	// Keep the auth listener and database alive until the child has finished
	// draining; only then stop accepting HTTP requests.
	if err := shutdownHTTP(server); err != nil && runErr == nil {
		runErr = err
	}
	if !serverStopped {
		<-serveErr
	}
	if stopErr != nil {
		return errors.Join(runErr, stopErr)
	}
	return runErr
}

func shutdownHTTP(server *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(ctx)
}

func mountLoreAuth(mux *http.ServeMux, service *loreauth.Service) {
	mux.Handle("GET "+loreauth.JWKSPath, service)
	mux.Handle("GET "+loreauth.DiscoveryPath, service)
	mux.Handle("POST "+loreauth.DeviceAuthorizationPath, http.HandlerFunc(service.ServeDeviceAuthorization))
	mux.Handle("POST "+loreauth.DeviceTokenPath, http.HandlerFunc(service.ServeDeviceToken))
	mux.Handle("POST "+loreauth.DeviceRevocationPath, http.HandlerFunc(service.ServeDeviceRevocation))
	mux.Handle("/epic_urc.UrcAuthApi/", service)
	mux.Handle("/ucs.auth.RebacApi/", service)
}

func loadSigningKey(cfg config) ([]byte, error) {
	if cfg.loreSigningKeyPEM != "" {
		return []byte(cfg.loreSigningKeyPEM), nil
	}
	// Without a fixed key every restart invalidates tokens already stored by
	// native Lore clients, which then prefer their stale identity and fail with
	// an unexplained authorization error. Generate once and keep it.
	if cfg.loreSigningKeyFile == "" {
		return nil, nil
	}
	data, err := os.ReadFile(cfg.loreSigningKeyFile)
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read Lore signing key: %w", err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate Lore signing key: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, fmt.Errorf("encode Lore signing key: %w", err)
	}
	if dir := filepath.Dir(cfg.loreSigningKeyFile); dir != "." {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create Lore signing key directory: %w", err)
		}
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	if err := os.WriteFile(cfg.loreSigningKeyFile, pemBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write Lore signing key: %w", err)
	}
	return pemBytes, nil
}

func dialableBaseURL(address net.Addr) string {
	host, port, err := net.SplitHostPort(address.String())
	if err != nil {
		return "http://" + address.String()
	}
	ip := net.ParseIP(host)
	if host == "" || host == "0.0.0.0" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port)
}

func cmdMigrate(ctx context.Context, cfg config) error {
	db, err := openMigratedDatabase(ctx, cfg.databaseURL)
	if err != nil {
		return err
	}
	return db.Close()
}

func openMigratedDatabase(ctx context.Context, databaseURL string) (*sql.DB, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return nil, store.RedactDatabaseError(databaseURL, err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		_ = db.Close()
		return nil, store.RedactDatabaseError(databaseURL, err)
	}
	// Promote the earliest existing account exactly once on deployments that
	// predate instance administration. Fresh installs with no users are a
	// no-op; the first registration claims the bootstrap marker instead.
	if _, err := instance.EnsureBootstrapAdmin(ctx, db); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("bootstrap instance administrator: %w", store.RedactDatabaseError(databaseURL, err))
	}
	return db, nil
}

func cmdHealthcheck(ctx context.Context, cfg config, stdout, stderr io.Writer, ready ...bool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	path := "/health"
	if len(ready) > 0 && ready[0] {
		path = "/ready"
	}
	host, port, err := net.SplitHostPort(cfg.bindAddress)
	if err != nil {
		return err
	}
	switch host {
	case "", "0.0.0.0":
		host = "127.0.0.1"
	case "::":
		host = "::1"
	}
	url := "http://" + net.JoinHostPort(host, port) + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintf(stderr, "unhealthy: %v\n", err)
		return errUnhealthy
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		fmt.Fprintf(stderr, "unhealthy: status %d\n", resp.StatusCode)
		return errUnhealthy
	}
	fmt.Fprintln(stdout, "healthy")
	return nil
}

func application(cli lore.CLI, db *sql.DB, webDir, repoRoot string) http.Handler {
	return applicationWithState(cli, db, webDir, repoRoot, nil)
}

func applicationWithState(cli lore.CLI, db *sql.DB, webDir, repoRoot string, state *serviceState) http.Handler {
	root := repoRoot
	if root == "" {
		root = defaultRepoRoot
	}
	return applicationWithRepoOptions(cli, db, webDir, root, state, repoapi.Options{Root: root})
}

func applicationWithRepoOptions(
	cli lore.CLI,
	db *sql.DB,
	webDir, repoRoot string,
	state *serviceState,
	repoOptions repoapi.Options,
	managers ...*instanceconfig.Manager,
) http.Handler {
	var manager *instanceconfig.Manager
	if len(managers) != 0 {
		manager = managers[0]
	}
	mux := routesWithState(cli, db, webDir, state, manager)
	userID := func(r *http.Request) (string, error) { return authapi.UserID(r, db, manager) }
	mux.HandleFunc("GET /api/v1/diagnostics", diagnostics(db, cli))
	reauthenticateAdmin := authapi.Register(mux, db, manager)
	var sampleUsage func() instanceusage.Snapshot
	if state != nil && state.usage != nil {
		sampleUsage = state.usage.Snapshot
	}
	adminapi.Register(mux, db, userID, adminapi.Options{
		ReauthenticateAdmin:  reauthenticateAdmin,
		ResourceUsage:        sampleUsage,
		Version:              version,
		Configuration:        manager,
		BackupStatus:         backupStatus(manager),
		DatabaseBackupStatus: independentDatabaseBackupStatus(manager),
		LoreStatus: func(ctx context.Context) adminapi.LoreStatus {
			message, err := cli.Version(ctx)
			if err != nil {
				return adminapi.LoreStatus{
					Status:  "not_configured",
					Message: "Lore CLI unavailable",
				}
			}
			return adminapi.LoreStatus{
				Status:  "available",
				Version: message,
				Message: "Lore CLI available",
			}
		},
	})
	projectapi.Register(mux, db, userID, manager)
	if repoRoot == "" {
		repoRoot = defaultRepoRoot
	}
	if repoOptions.Root == "" {
		repoOptions.Root = repoRoot
	}
	repoOptions.Configuration = manager
	workqueue.RegisterManaged(mux, db, userID, repoOptions.RemoteBaseURL != "" && repoOptions.Tokens != nil, authapi.WriteError)
	if orm, err := store.OpenGORMFromDB(db); err == nil {
		workaccess.Register(mux, orm, userID)
		workdirectory.Register(mux, orm, userID)
		workfeed.Register(mux, orm, userID, repoapi.NativeActivityReader(orm, cli, repoOptions))
	}
	issues := http.NewServeMux()
	issueapi.Register(issues, db, userID)
	repositories := repoapi.RegisterWithOptions(mux, db, userID, cli, repoOptions)
	workqueue.RegisterReviewThreads(mux, db, userID, repositories.VerifyReviewAnchor, authapi.WriteError)
	workqueue.RegisterReviewedFiles(mux, db, userID, repositories.VerifyReviewFile, authapi.WriteError)
	apidocs.Register(mux)
	// The literal by-path route takes precedence over repository ID routes.
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/repos/by-path/") {
			if _, pattern := issues.Handler(r); pattern != "" {
				issues.ServeHTTP(w, r)
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
	return authenticationGate(db, manager)(app)
}

// authenticationGate enforces the instance-wide require_authentication policy.
// The current live TOML policy takes effect on the next request.
//
// Anonymous browser navigation is redirected to the sign-in page; anonymous API
// requests receive the contract's 401 JSON envelope. Sign-in, registration,
// health, diagnostics-adjacent probes, Lore's public auth discovery/exchange,
// and the static assets needed to render the web shell stay reachable so a
// user can authenticate. Signed-in requests continue to their handlers, which
// keep enforcing CSRF, Origin, and repository visibility rules unchanged.
func authenticationGate(db *sql.DB, managers ...*instanceconfig.Manager) func(http.Handler) http.Handler {
	var manager *instanceconfig.Manager
	if len(managers) != 0 {
		manager = managers[0]
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		// Without a database handle the gate cannot read policy; leave routing
		// to the handlers rather than blocking the whole instance.
		return func(next http.Handler) http.Handler { return next }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if authenticationExemptPath(r.URL.Path) || repoapi.RepositoryMetadataCapabilityRoute(r) {
				next.ServeHTTP(w, r)
				return
			}
			settings, err := instance.Policy(r.Context(), orm, manager)
			if err != nil {
				// Fail closed: a policy that cannot be read must not silently
				// expose anonymous browsing.
				if isAPIPath(r.URL.Path) {
					writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "instance settings unavailable"})
					return
				}
				http.Error(w, "instance settings unavailable", http.StatusServiceUnavailable)
				return
			}
			if !settings.RequireAuthentication {
				next.ServeHTTP(w, r)
				return
			}
			if _, ok := authapi.SessionUserID(r, db, manager); ok {
				next.ServeHTTP(w, r)
				return
			}
			if isAPIPath(r.URL.Path) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "authentication required"})
				return
			}
			// Browser navigation: send the visitor to the static sign-in shell.
			target := "/sign-in"
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
		})
	}
}

// authenticationExemptPath lists endpoints that must remain reachable while
// require_authentication is enabled. Everything under /api/ that is not listed
// is gated; the file-extension allowance only applies to the static web shell.
func authenticationExemptPath(path string) bool {
	switch path {
	case "/health",
		"/ready",
		repoapi.RevisionStatusIngestPath,
		repoapi.CIWorkerPath,
		"/api/v1/instance",
		"/api/v1/instance/icon",
		repoapi.PreviewPluginsPath,
		"/api/v1/auth/login",
		"/api/v1/auth/register",
		authapi.WebOIDCStatusPath,
		authapi.WebOIDCStartPath,
		authapi.WebOIDCCallbackPath,
		authapi.WebOIDCCompletePath,
		"/sign-in",
		"/sign-in/",
		"/register",
		"/register/",
		loreauth.JWKSPath,
		loreauth.DiscoveryPath,
		loreauth.DeviceAuthorizationPath,
		loreauth.DeviceTokenPath,
		loreauth.DeviceRevocationPath:
		return true
	}
	// Lore's native auth exchange (and the legacy alias) is mounted outside the
	// application router but is exempt here in case the gate is applied around
	// the whole server mux in future.
	if strings.HasPrefix(path, "/ucs.auth.RebacApi/") || strings.HasPrefix(path, "/epic_urc.UrcAuthApi/") {
		return true
	}
	if strings.HasPrefix(path, "/api/") {
		return false
	}
	// Static SvelteKit assets and other files with an extension are needed to
	// render the sign-in page. Files under a repository's raw API path never
	// reach this branch because /api/ is handled above.
	if strings.HasPrefix(path, "/_app/") {
		return true
	}
	name := path[strings.LastIndex(path, "/")+1:]
	_, profileRepo := teamprofile.RequiredVisibility(name)
	return !profileRepo && strings.Contains(name, ".")
}

func isAPIPath(path string) bool {
	return path == "/api" || strings.HasPrefix(path, "/api/")
}

func diagnostics(db *sql.DB, cli lore.CLI) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := db.PingContext(r.Context()); err != nil {
			// The baseline maps database health failures to an internal error.
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "database unavailable"})
			return
		}

		message, err := cli.Version(r.Context())
		status := "available"
		if err != nil {
			status, message = "not_configured", "Lore CLI unavailable"
		} else {
			message = "Lore CLI available (" + message + ")"
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"version": version,
			"database": map[string]any{
				"backend":         databaseBackend(db),
				"migration_state": migrationState(r.Context(), db),
				"pool_size":       db.Stats().MaxOpenConnections,
			},
			"lore_integration": map[string]string{"status": status, "message": message},
		})
	}
}

// databaseBackend names the configured SQL dialect for diagnostics.
func databaseBackend(db *sql.DB) string {
	dialect, ok := store.DialectOf(db)
	if !ok {
		return "unknown"
	}
	return string(dialect)
}

// migrationState reports how many application tables the current schema has.
func migrationState(ctx context.Context, db *sql.DB) string {
	present, total, err := store.SchemaStatus(ctx, db)
	if err != nil {
		return "unknown"
	}
	return fmt.Sprintf("%d/%d tables", present, total)
}

### Read-only showcase mode

Use a separate instance and seed example public repositories before
exposing it. Set `SOURCELAB_READ_ONLY=true` in the deployment, or save
`[instance] read_only = true` through **Administration → Settings** and
restart. The environment variable takes precedence over TOML. If it
pins the value, change it in the deployment to make the instance writable
again. Saving through the UI shows a pending restart and does not change
the running policy.

The mode blocks repository and collaboration writes, new registrations,
and native write permissions even for administrators. It pauses mirror,
webhook, CI, merge, and package cleanup workers. The UI identifies the
mode and hides incompatible creation controls. The existing account,
repository and Team visibility rules are still in effect: it does not
make private data public or add anonymous access to a native operation
that normally requires credentials. Keep public registration and
invitation registration disabled in a demo even when you briefly turn
the mode off to update sample data.

This is an application write lock, not a read-only filesystem or database.
Sign-in and approvals, session state, local read caches, administrative
configuration, and existing backup schedules still operate. The restart
replaces the managed Lore server and closes its previous native connections.
A separate OCI registry may still accept a previously issued push token
until its existing two-minute expiry; new tokens are pull-only in read-only
mode. Do not expose a demo's storage or database to the public.
