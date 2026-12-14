<p align="center">
  <img src="apps/web/static/branding/sourcelab.svg" width="104" height="104" alt="SourceLab logo">
</p>

<h1 align="center">SourceLab</h1>

<p align="center"><strong>An open-source, self-hosted Lore forge for software and game teams.</strong></p>

<p align="center">
  <a href="https://github.com/Open-VCS/SourceLab/actions/workflows/ci.yml"><img src="https://github.com/Open-VCS/SourceLab/actions/workflows/ci.yml/badge.svg?branch=main" alt="Main branch CI"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPLv3-blue" alt="GPLv3 licence"></a>
  <a href="https://github.com/Open-VCS/SourceLab/pkgs/container/sourcelab"><img src="https://img.shields.io/badge/container-GHCR-2496ED" alt="SourceLab container on GHCR"></a>
</p>

<p align="center">
  <a href="#get-started">Get started</a> ·
  <a href="#features">Features</a> ·
  <a href="#documentation">Documentation</a> ·
  <a href="https://github.com/Open-VCS/sourcelab-runner">SourceLab Runner</a> ·
  <a href="#contribute">Contribute</a>
</p>

SourceLab gives [Lore](https://github.com/EpicGames/lore) a web home for browsing code and assets, reviewing changes, tracking work, and running CI. The official Lore CLI and Desktop connect directly to the bundled, unmodified `loreserver`. SourceLab manages accounts, permissions, and collaboration; Lore remains the repository engine.

## Features

| | What you can do |
| --- | --- |
| **Browse and review** | Navigate branches and immutable revisions, search code, read Markdown, and compare changes with unified or side-by-side diffs. Review pull requests with inline threads, suggested changes, approvals, and merge checks. |
| **Plan and collaborate** | Organise repositories with teams and permissions. Track issues with labels, assignees, milestones, and an issue board. |
| **Work with game assets** | Compare images, preview supported media and 3D models, and inspect supported Unreal packages. See [Unreal Asset Inspector](Docs/UNREAL_METADATA_PREVIEW.md) for editor graphs, authored material overrides, and UMG widget hierarchies. These are inspections of supported assets, not an Unreal Editor renderer. |
| **Build and release** | Queue jobs at exact Lore revisions with [SourceLab Runner](https://github.com/Open-VCS/sourcelab-runner), using instance, team, or repository scopes, tags, and Docker or Kubernetes executors. Publish [releases](Docs/repository-releases.md) and [generic packages](Docs/repository-packages.md), or integrate external CI with [webhooks](Docs/REPOSITORY_WEBHOOKS.md) and [revision status checks](Docs/REVISION_STATUS_REPORTING.md). |
| **Mirror repositories** | Schedule push, pull, or two-way [Git and Lore mirrors](Docs/REPOSITORY_MIRROR_CONFIGURATION.md). Git mirroring supports LFS and multiple branch mappings per destination. Conflicting syncs can open a resolution pull request. Git/Lore mirroring synchronises tracked contents without claiming to preserve equivalent cross-system history. |
| **Operate your own instance** | Manage settings through the web UI and a persistent TOML file. Choose SQLite, PostgreSQL, MySQL, or MariaDB, and configure [backups and restores](Docs/BACKUP_RESTORE.md) and optional [external OIDC web sign-in](Docs/EXTERNAL_WEB_OIDC.md). |

## Get started

For a fresh local evaluation with conventional Docker Compose (no user namespace remapping), download [docker-compose.yml](https://raw.githubusercontent.com/Open-VCS/SourceLab/stable/docker-compose.yml) into a new directory. Open a terminal in that directory and run:

```sh
# Prepare a new, empty bind directory for the image's default user.
sudo install -d -m 0750 -o 1000 -g 1000 ./data
docker compose up -d
```

Open **[http://localhost:8080](http://localhost:8080)**. The supplied Compose file uses the published Linux x86-64/ARM64 image and stores persistent data in `./data`. SourceLab generates `/data/sourcelab.toml` in the container on first startup. If you use rootless Docker, Podman, a custom runtime identity, or existing data, follow the [persistent storage guidance](Docs/DEPLOYMENT.md#non-root-containers-and-persistent-storage) instead.

The default image follows stable releases; opt in to `:dev` for rolling development builds or [pin the Compose image](Docs/DEPLOYMENT.md#pin-a-published-image) to an exact version or digest.

**Before exposing the instance to other machines**, follow the [deployment guide](Docs/DEPLOYMENT.md) to set the public HTTPS and native Lore URLs, configure trust, and publish the native endpoint. Native Lore uses TCP and UDP on port `41337` by default; an HTTP reverse proxy is not a replacement for native QUIC. See [Lore sign-in](Docs/LORE_INTEGRATION.md) for stock CLI and Desktop authentication.

Want CI? Install [SourceLab Runner](https://github.com/Open-VCS/sourcelab-runner/blob/main/INSTALL.md) separately. Runner polls SourceLab over outbound HTTPS; it does not need an incoming webhook.

## How it fits together

![SourceLab architecture: the web and API use SQL, native clients connect to the official Lore server, and optional Runner and Git mirrors build or sync revisions.](Docs/assets/sourcelab-architecture.svg)

## Documentation

| I want to… | Start here |
| --- | --- |
| Deploy or upgrade SourceLab | [Deployment](Docs/DEPLOYMENT.md) · [Instance configuration](Docs/INSTANCE_CONFIGURATION.md) |
| Connect native Lore clients | [Lore integration and authentication](Docs/LORE_INTEGRATION.md) · [Architecture](Docs/ARCHITECTURE.md) |
| Run CI jobs | [Runner installation](https://github.com/Open-VCS/sourcelab-runner/blob/main/INSTALL.md) · [Kubernetes setup](https://github.com/Open-VCS/sourcelab-runner/blob/main/KUBERNETES-EXECUTOR-SETUP.md) |
| Set up mirrors or backups | [Mirror configuration](Docs/REPOSITORY_MIRROR_CONFIGURATION.md) · [Backup and restore](Docs/BACKUP_RESTORE.md) |

Native Lore guarantees depend on the version pinned in [`config/lore.version`](config/lore.version). With Lore 0.15.0, access revocation applies to new sessions and calls; SourceLab cannot disconnect a QUIC session that is already open.

## Contribute

SourceLab is licensed under the [GNU General Public License v3.0](LICENSE). Report bugs or suggest improvements in [GitHub Issues](https://github.com/Open-VCS/SourceLab/issues), and open focused pull requests against `main`. Bug reports are most useful with reproduction steps and the SourceLab and Lore versions.

For native development, install Go, Node.js, `just`, and the pinned [official Lore release](https://github.com/EpicGames/lore/releases), including the matching `loreserver`. Then run:

```sh
npm --prefix apps/web ci
just dev
```

Use `SOURCELAB_LORE_BIN` and `SOURCELAB_LORE_SERVER_BINARY` if the binaries are not on `PATH`.
Set `SOURCELAB_TEST_LORE` and `SOURCELAB_TEST_LORESERVER` for tests that use actual
native clients and server binaries. See the [deployment guide](Docs/DEPLOYMENT.md)
for source builds and verification.

Open `http://127.0.0.1:5173` for the Vite frontend. `just dev` starts both
servers, even when `SOURCELAB_API_BIND` sets a different backend port. If you
start Vite and the backend separately, set `SOURCELAB_API_PORT` for Vite and
`SOURCELAB_PUBLIC_URL=http://127.0.0.1:5173` for the local backend. An explicit
`SOURCELAB_ALLOWED_ORIGINS` (or `security.allowed_origins` in TOML) replaces the
public URL fallback. It must contain the exact frontend origin. Restart the
backend after changing it. Do not add a development origin to production.

Run `just test` for the development checks. Playwright starts and stops its own
Vite server and does not require a running backend. Install Playwright Chromium
from `apps/web` with `npx playwright install chromium` and prepare the pinned Rust
toolchain with `rustup toolchain install 1.91.1 --profile minimal --target wasm32-unknown-unknown`.
The tests build Unreal WASM and fetch checksum-pinned fixtures into
`${XDG_CACHE_HOME:-$HOME/.cache}/sourcelab/unreal-test-fixtures`. Later runs verify
and reuse that cache. CI and offline setups can supply the absolute path to a
prepared fixture directory using `SOURCELAB_TEST_UNREAL_FIXTURES`.

The summary reports passed, failed, and skipped outcomes for each suite. Go
counts named tests and subtests, not packages. Tear counts executed trials;
known-bug masks count as skipped. Vitest includes to-do cases in skipped,
and Playwright counts each case once across retries. If a runner cannot
produce a report, its counts are unavailable rather than zero.
