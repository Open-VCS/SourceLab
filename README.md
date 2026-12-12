<p align="center">
  <img src="apps/web/static/branding/versionlab.svg" width="104" height="104" alt="VersionLab logo">
</p>

<h1 align="center">VersionLab</h1>

<p align="center"><strong>An open-source, self-hosted Lore forge for software and game teams.</strong></p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-GPLv3-blue" alt="GPLv3 licence"></a>
</p>

<p align="center">
  <a href="#get-started">Get started</a> ·
  <a href="#features">Features</a> ·
  <a href="#documentation">Documentation</a> ·
  <a href="Docs/VERSIONLAB_RUNNER_QUEUE.md">VersionLab Runner</a> ·
  <a href="#contribute">Contribute</a>
</p>

VersionLab gives [Lore](https://github.com/EpicGames/lore) a web home for browsing code and assets, reviewing changes, tracking work, and running CI. The official Lore CLI and Desktop connect directly to the bundled, unmodified `loreserver`. VersionLab manages accounts, permissions, and collaboration; Lore remains the repository engine.

## Features

| | What you can do |
| --- | --- |
| **Browse and review** | Navigate branches and immutable revisions, search code, read Markdown, and compare changes with unified or side-by-side diffs. Review pull requests with inline threads, suggested changes, approvals, and merge checks. |
| **Plan and collaborate** | Organise repositories with teams and permissions. Track issues with labels, assignees, milestones, and an issue board. |
| **Work with game assets** | Compare images, preview supported media and 3D models, and inspect supported Unreal packages. See [Unreal Asset Inspector](Docs/UNREAL_METADATA_PREVIEW.md) for editor graphs, authored material overrides, and UMG widget hierarchies. These are inspections of supported assets, not an Unreal Editor renderer. |
| **Build and release** | Queue jobs at exact Lore revisions with [VersionLab Runner](Docs/VERSIONLAB_RUNNER_QUEUE.md), using instance, team, or repository scopes, tags, and Docker or Kubernetes executors. Publish [releases](Docs/repository-releases.md) and [generic packages](Docs/repository-packages.md), or integrate external CI with [webhooks](Docs/REPOSITORY_WEBHOOKS.md) and [revision status checks](Docs/REVISION_STATUS_REPORTING.md). |
| **Mirror repositories** | Schedule push, pull, or two-way [Git and Lore mirrors](Docs/REPOSITORY_MIRROR_CONFIGURATION.md). Git mirroring supports LFS and multiple branch mappings per destination. Conflicting syncs can open a resolution pull request. Git/Lore mirroring synchronises tracked contents without claiming to preserve equivalent cross-system history. |
| **Operate your own instance** | Manage settings through the web UI and a persistent TOML file. Choose SQLite, PostgreSQL, MySQL, or MariaDB, and configure [backups and restores](Docs/BACKUP_RESTORE.md) and optional [external OIDC web sign-in](Docs/EXTERNAL_WEB_OIDC.md). |

## Get started

For a fresh local evaluation with conventional Docker Compose (no user namespace remapping), set `REPOSITORY_URL` to the clone URL shown in this repository’s **Code** menu:

```sh
git clone "$REPOSITORY_URL" VersionLab
cd VersionLab
# Prepare a new, empty bind directory for the image's default user.
sudo install -d -m 0750 -o 1000 -g 1000 ./data
docker compose up -d
```

Open **[http://localhost:8080](http://localhost:8080)**. The supplied Compose file uses the published Linux x86-64/ARM64 image and stores persistent data in `./data`. VersionLab generates `/data/versionlab.toml` in the container on first startup. If you use rootless Docker, Podman, a custom runtime identity, or existing data, follow the [persistent storage guidance](Docs/DEPLOYMENT.md#non-root-containers-and-persistent-storage) instead.

The default image follows stable releases; opt in to `:dev` for rolling development builds or [pin the Compose image](Docs/DEPLOYMENT.md#pin-a-published-image) to an exact version or digest.

**Before exposing the instance to other machines**, follow the [deployment guide](Docs/DEPLOYMENT.md) to set the public HTTPS and native Lore URLs, configure trust, and publish the native endpoint. Native Lore uses TCP and UDP on port `41337` by default; an HTTP reverse proxy is not a replacement for native QUIC. See [Lore sign-in](Docs/LORE_INTEGRATION.md) for stock CLI and Desktop authentication.

Want CI? Install [VersionLab Runner](Docs/VERSIONLAB_RUNNER_QUEUE.md) separately. Runner polls VersionLab over outbound HTTPS; it does not need an incoming webhook.

## How it fits together

![VersionLab architecture: the web and API use SQL, native clients connect to the official Lore server, and optional Runner and Git mirrors build or sync revisions.](Docs/assets/versionlab-architecture.svg)

## Documentation

| I want to… | Start here |
| --- | --- |
| Deploy or upgrade VersionLab | [Deployment](Docs/DEPLOYMENT.md) · [Instance configuration](Docs/INSTANCE_CONFIGURATION.md) |
| Connect native Lore clients | [Lore integration and authentication](Docs/LORE_INTEGRATION.md) · [Architecture](Docs/ARCHITECTURE.md) |
| Run CI jobs | [Runner installation](Docs/VERSIONLAB_RUNNER_QUEUE.md) |
| Set up mirrors or backups | [Mirror configuration](Docs/REPOSITORY_MIRROR_CONFIGURATION.md) · [Backup and restore](Docs/BACKUP_RESTORE.md) |
| See what's planned | [Second-generation roadmap](Docs/ROADMAP.md) |

Native Lore guarantees depend on the version pinned in [`config/lore.version`](config/lore.version). With Lore 0.15.0, access revocation applies to new sessions and calls; VersionLab cannot disconnect a QUIC session that is already open.

## Contribute

Upgrading an existing installation? See the [rebrand upgrade notes](Docs/REBRAND_UPGRADE.md).

VersionLab is licensed under the [GNU General Public License v3.0](LICENSE). Report bugs or suggest improvements in this repository’s Issues tab, and open focused pull requests against `main`. Bug reports are most useful with reproduction steps and the VersionLab and Lore versions.

For native development, install Go, Node.js, `just`, and the pinned [official Lore release](https://github.com/EpicGames/lore/releases), including the matching `loreserver`. Then run:

```sh
npm --prefix apps/web ci
just dev
```

Use `VERSIONLAB_LORE_BIN` and `VERSIONLAB_LORE_SERVER_BINARY` if the binaries are not on `PATH`. Run `just test` for the development checks. Set `VERSIONLAB_TEST_LORE` and `VERSIONLAB_TEST_LORESERVER` for tests that use actual native clients and server binaries. See the [deployment and development guide](Docs/DEPLOYMENT.md) for source builds and verification.
