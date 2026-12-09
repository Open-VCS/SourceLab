<p align="center">
  <img src="apps/web/static/branding/sourcelab.svg" width="104" height="104" alt="SourceLab logo">
</p>

<h1 align="center">SourceLab</h1>

<p align="center"><strong>An open-source, self-hosted Lore forge for software and game teams.</strong></p>

<p align="center">
  <a href="https://github.com/Open-VCS/SourceLab/actions/workflows/ci.yml"><img src="https://github.com/Open-VCS/SourceLab/actions/workflows/ci.yml/badge.svg?branch=Dev" alt="Dev branch CI"></a>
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

For a local evaluation with Docker Compose:

```sh
git clone --branch Dev https://github.com/Open-VCS/SourceLab.git
cd SourceLab
docker compose up -d
```

Open **[http://localhost:8080](http://localhost:8080)**. The supplied Compose file uses the published Linux x86-64/ARM64 image and stores persistent data in `./data`. SourceLab generates `/data/sourcelab.toml` in the container on first startup.

**Before exposing the instance to other machines**, follow the [deployment guide](Docs/DEPLOYMENT.md) to set the public HTTPS and native Lore URLs, configure trust, and publish the native endpoint. Native Lore uses TCP and UDP on port `41337` by default; an HTTP reverse proxy is not a replacement for native QUIC. See [Lore sign-in](Docs/LORE_INTEGRATION.md) for stock CLI and Desktop authentication.

Want CI? Install [SourceLab Runner](https://github.com/Open-VCS/sourcelab-runner/blob/Dev/INSTALL.md) separately. Runner polls SourceLab over outbound HTTPS; it does not need an incoming webhook.

## How it fits together

```mermaid
flowchart LR
    accTitle: SourceLab architecture
    accDescr: Browsers use the SourceLab web app. Lore clients use the native Lore endpoint. An optional Runner polls SourceLab and builds verified revisions. Git mirrors are optional.
    Web["Web browser"] -->|HTTPS| Forge["SourceLab web and API"]
    Native["Lore CLI or Desktop"] -->|TCP and UDP| Lore["Official loreserver"]
    Forge -->|Supervises| Lore
    Forge --> SQL["SQL metadata"]
    Lore --> Data["Lore repository storage"]
    Runner["SourceLab Runner"] -->|Polls and reports over HTTPS| Forge
    Runner -->|Checks out a pinned revision| Lore
    Forge <-->|Optional content mirror| Git["Git remote"]
```

## Documentation

| I want to… | Start here |
| --- | --- |
| Deploy or upgrade SourceLab | [Deployment](Docs/DEPLOYMENT.md) · [Instance configuration](Docs/INSTANCE_CONFIGURATION.md) |
| Connect native Lore clients | [Lore integration and authentication](Docs/LORE_INTEGRATION.md) · [Architecture](Docs/ARCHITECTURE.md) |
| Run CI jobs | [Runner installation](https://github.com/Open-VCS/sourcelab-runner/blob/Dev/INSTALL.md) · [Kubernetes setup](https://github.com/Open-VCS/sourcelab-runner/blob/Dev/KUBERNETES-EXECUTOR-SETUP.md) |
| Set up mirrors or backups | [Mirror configuration](Docs/REPOSITORY_MIRROR_CONFIGURATION.md) · [Backup and restore](Docs/BACKUP_RESTORE.md) |
| See what's planned | [Second-generation roadmap](Docs/ROADMAP.md) |

Native Lore guarantees depend on the version pinned in [`config/lore.version`](config/lore.version). With Lore 0.15.0, access revocation applies to new sessions and calls; SourceLab cannot disconnect a QUIC session that is already open.

## Contribute

SourceLab is licensed under the [GNU General Public License v3.0](LICENSE). Report bugs or suggest improvements in [GitHub Issues](https://github.com/Open-VCS/SourceLab/issues), and open focused pull requests against `Dev`. Bug reports are most useful with reproduction steps and the SourceLab and Lore versions.

For native development, install Go, Node.js, `just`, and the pinned [official Lore release](https://github.com/EpicGames/lore/releases), including the matching `loreserver`. Then run:

```sh
npm --prefix apps/web ci
just dev
```

Use `SOURCELAB_LORE_BIN` and `SOURCELAB_LORE_SERVER_BINARY` if the binaries are not on `PATH`. Run `just test` for the development checks. Set `SOURCELAB_TEST_LORE` and `SOURCELAB_TEST_LORESERVER` for tests that use actual native clients and server binaries. See the [deployment and development guide](Docs/DEPLOYMENT.md) for source builds and verification.
