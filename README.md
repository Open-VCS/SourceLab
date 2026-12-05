# SourceLab

SourceLab is a Go HTTP backend and SvelteKit frontend for browsing and collaborating on Lore repositories. The backend invokes the official Lore CLI, not a linked Rust library or a Lore fork.

## Run locally

Install Go, Node.js, and the [official Lore v0.15.0 CLI](https://github.com/EpicGames/lore/releases/tag/v0.15.0). Then run:

```sh
npm --prefix apps/web ci
just dev
```

Open `http://localhost:8080`. Set `SOURCELAB_LORE_BIN` if `lore` is not on `PATH`. `docker compose up --build` builds and runs the Go backend with the official CLI and a persistent SQLite volume.

## Verify

```sh
just test
scripts/test-go-lore.sh /absolute/path/to/lore
```

## Migration limits

The Go backend supports SQLite and CLI-managed local Lore repositories. It recognizes the previous SQLite migration ledger, but does not convert the old Lore repository storage. Back up the database and repository data before switching an existing deployment. PostgreSQL, MySQL, native Lore clone/push hosting, and Lore access-token management are not included in this cutover.
