# SourceLab

SourceLab is a Go backend and SvelteKit frontend for browsing and collaborating on Lore repositories. It ships with the official, unmodified Lore CLI and `loreserver`; there is no linked Lore library or Lore fork.

## Run locally

Install Go, Node.js, the [official Lore CLI](https://github.com/EpicGames/lore/releases) at the version pinned in `config/lore.version`, and the matching `loreserver`. Then run:

```sh
npm --prefix apps/web ci
just dev
```

Open `http://localhost:8080`. Point `SOURCELAB_LORE_BIN` and `SOURCELAB_LORE_SERVER_BINARY` at the binaries if they are not on `PATH`. `docker compose -f docker-compose.yml -f docker-compose.build.yml up --build` builds one deployable image with the backend, frontend, and both Lore binaries. To run the published image instead, use `docker compose up` with the base file alone.

## Deployment

- Every push to the default branch (`Dev`) and every `v*` tag publishes a multi-architecture image (`linux/amd64`, `linux/arm64`) to `ghcr.io/open-vcs/sourcelab`.
- SourceLab creates a complete `/data/sourcelab.toml` on first startup. Existing environment overrides still work, and administrators can edit permitted settings in **Server settings**. See the [instance configuration guide](Docs/INSTANCE_CONFIGURATION.md) for the schema, examples, upgrade behavior, and mounted secrets. The `just dev` wrapper uses `.data/sourcelab.toml` by default.
- Persistence uses GORM on SQLite, PostgreSQL, MySQL, or MariaDB via `database.url` or `SOURCELAB_DATABASE_URL`.
- Lore runs as a supervised child process. Native clients clone and push to the published Lore endpoint, and SourceLab authorizes them against its own users and repository permissions.
- Advertised OIDC discovery, signing, JWKS, and `auth_url` values default to `SOURCELAB_PUBLIC_URL`; the internal listener is used only for local dialing and health. A loopback advertised endpoint is rejected when the public URL is externally reachable.
- `SOURCELAB_LORE_PUBLIC_URL=lores://host:41337` enables TLS for both gRPC and QUIC. With no operator certificate, SourceLab generates a persistent CA and leaf under `SOURCELAB_LORE_TLS_DIR`, reuses them across restarts, and logs the fingerprint; distribute `ca.crt` to clients. `SOURCELAB_LORE_TLS_CERT_FILE`/`SOURCELAB_LORE_TLS_KEY_FILE` (optionally `SOURCELAB_LORE_TLS_CHAIN_FILE`) override generation. Startup fails closed for `lores://` without a certificate unless `SOURCELAB_LORE_TLS_INSECURE=true` is set explicitly for development.
- Native clients use TCP 41337 for gRPC and UDP 41337 for QUIC. Publish both. Lore health is TCP 41339. Nginx Proxy Manager and HTTP reverse proxies can front the SourceLab HTTPS origin but cannot proxy QUIC; QUIC TLS must terminate in loreserver.
- Native login uses a SourceLab-issued token (`lore auth login ... --token-type lore --token <token>`). The OIDC device flow is being added separately; interactive browser login is not functional until it lands.
- The Lore signing key is created once at `SOURCELAB_LORE_SIGNING_KEY_FILE` (default `.data/lore-signing-key.pem`) and reused across restarts. Keep it with the database volume; if it is lost, run `lore auth clear` on clients and log in again.
- Set `SOURCELAB_PUBLIC_URL` and `SOURCELAB_LORE_PUBLIC_URL` so the API advertises reachable endpoints and the matching TLS mode.
- Back up application metadata and repository storage with `sourcelab backup <archive>`; `sourcelab verify` checks an archive, and `sourcelab restore <archive> --confirm` restores it. See `Docs/BACKUP_RESTORE.md` for consistency, backend tools, and restore safety.

External web sign-in is optional and separate from Lore authentication. See the [external OIDC setup and linking guide](Docs/EXTERNAL_WEB_OIDC.md).

## Forgejo parity audit

See [Docs/FORGEJO_GAP_AUDIT.md](Docs/FORGEJO_GAP_AUDIT.md) for a capability-by-capability comparison with Forgejo, including what Lore v0.15.0 supports, genuine upstream limits, and a prioritised roadmap for self-hosted collaboration.

## Verify

```sh
just test
scripts/test-go-lore.sh /absolute/path/to/lore
```

Set `SOURCELAB_TEST_LORESERVER` and `SOURCELAB_TEST_LORE` to run the native clone, push, and permission integration tests against real binaries.

## Known limitation

Stock Lore v0.15.0 checks repository permissions when a native QUIC session or gRPC call starts. Revoking access is enforced for new sessions and calls, but Lore provides no supported way to disconnect an already-open QUIC session. See `Docs/ARCHITECTURE.md`.
