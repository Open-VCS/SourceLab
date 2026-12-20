<p align="center">
  <img src="apps/web/static/branding/sourcelab.svg" width="96" height="96" alt="SourceLab logo">
</p>

<h1 align="center">SourceLab</h1>

<p align="center"><strong>A self-hosted, open-source development platform built around Lore.</strong></p>

<p align="center">
  <a href="https://github.com/Open-VCS/SourceLab/actions/workflows/ci.yml"><img src="https://github.com/Open-VCS/SourceLab/actions/workflows/ci.yml/badge.svg?branch=main" alt="Build and tests on main"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/licence-GPLv3-blue" alt="GPLv3 licence"></a>
  <a href="https://github.com/Open-VCS/SourceLab/releases/latest"><img src="https://img.shields.io/github/v/release/Open-VCS/SourceLab" alt="Latest release"></a>
  <a href="https://github.com/Open-VCS/SourceLab/pkgs/container/sourcelab"><img src="https://img.shields.io/badge/container-GHCR-2496ED" alt="SourceLab container on GHCR"></a>
</p>

<p align="center">
  <a href="https://github.com/Open-VCS/SourceLab">Project home</a> ·
  <a href="#features">Features</a> ·
  <a href="#installation">Installation</a> ·
  <a href="#documentation">Documentation</a> ·
  <a href="https://github.com/Open-VCS/sourcelab-runner">SourceLab Runner</a> ·
  <a href="#contributing">Contributing</a>
</p>

Host [Lore](https://github.com/EpicGames/lore) repositories on your own infrastructure. Track an issue from the project board to a pull request, review the changes and build the exact revision you approved.

Software and game teams share the same review tools. When a change spans C++ and an Unreal Engine Blueprint, reviewers can read the source diff and follow the changed connections in the graph without opening the editor.

![SourceLab dashboard showing assigned issues, pull requests and recent activity](Docs/assets/readme/dashboard.png)

<details>
<summary>Explore a repository: branches, revision details and project files</summary>

![Aurora repository with Config, Content and Source folders on the main branch](Docs/assets/readme/repository.png)

</details>

*Both views show the running SourceLab frontend with demonstration data supplied by Playwright.*

## Features

The [v0.1.0 release](https://github.com/Open-VCS/SourceLab/releases/tag/v0.1.0) includes native Lore hosting, pull requests, issue tracking, pipelines, mirroring and Unreal asset inspection. The tour below covers `main`, including newer features such as team project boards, deployment approvals and job caching. Check the [release notes](https://github.com/Open-VCS/SourceLab/releases) for your version.

### Source control and repository management

- Connect with the official Lore CLI or Lore Desktop. Browse branches, immutable revisions and file history, search indexed code and read rendered Markdown.
- Use Lore’s advisory file locks to coordinate edits to binary files that are difficult to merge.
- Schedule push, pull or two-way mirrors with other Lore instances or external Git repositories. Map branches separately, transfer Git LFS objects and review conflicting changes in a pull request.

**SourceLab hosts Lore repositories, not Git repositories.** Git mirrors synchronise tracked content rather than reproducing identical history. Git clients connect to the external Git server.

### Pull requests and code review

- Compare revisions in unified or side-by-side diffs. Draft inline comments privately, submit a review and suggest replacements that a writer can apply to the source branch.
- Request reviews using `CODEOWNERS` from the target revision. Require Code Owner approval and successful revision checks before a web merge.
- Queue background merges against the reviewed source and target revisions. Native branch protection separately restricts direct pushes; repository administrators and owners can still push to protected branches.

### Game development and asset inspection

Enable the **Unreal Engine Asset Inspector** in **Server settings → Plugins** to explore supported `.uasset` and `.umap` files at a particular revision.

| Asset | What reviewers can inspect |
| --- | --- |
| Blueprints | Follow saved nodes, pins and wires. Compare supported graph changes between revisions in a pull request. |
| UMG widgets | Trace the authored widget tree from its root through panels and slots. See names, classes and child order for one revision at a time. |
| Materials and textures | Check authored material overrides, recorded texture properties and embedded Texture2D or Blueprint thumbnails. |
| Packages | Examine imports, exports, recorded dependencies and soft references. Compare supported property values inside binary files. |

The inspector reads saved editor data. It does not run project code, render maps or reproduce the UMG Designer canvas. Coverage varies by package and engine version. Cooked and unversioned packages are unsupported; the 4 MiB inspection limit does not restrict repository storage.

Other optional previews let you **overlay PNG or JPEG revisions**, play WAV audio and WebM video in compatible browsers, or orbit geometry from GLB, self-contained glTF and geometry-only OBJ files.

### Projects and collaboration

- Organise repositories into teams. Find assigned issues, review requests and recent activity on your dashboard, and watch repositories for notifications.
- Triage issues with labels, milestones and assignees. Move cards on repository issue boards, see work across a team or curate a separate team project board.
- Keep a versioned wiki for each project in its own cloneable Lore repository.

### CI/CD and distribution

- Run revision-pinned pipelines with **SourceLab Runner**. Manage runners at instance, team or repository level and choose Docker or Kubernetes executors.
- Run parallel jobs and inspect individual logs on supported Docker workers. Deployment approvals and opt-in job caching are separate pipeline modes that require a compatible Linux Docker Runner.
- Publish releases and generic packages. SourceLab can authorise access to a separate OCI registry; it does not run a container registry.
- Trigger external CI with webhooks and report results against the exact Lore revision.

### Administration and security

- Set instance policy through Administration or `sourcelab.toml`. Delegate team and repository administration, manage collaborators and control registration.
- Offer passkeys, authenticator codes (TOTP) and external OpenID Connect (OIDC) sign-in for the web interface.
- Review repository audit logs, monitor resource usage and background jobs, and manage backups and restoration. Use SQLite, PostgreSQL, MySQL or MariaDB.

## Installation

For a local trial on Linux x86-64 or ARM64, use a fresh directory on a trusted host with Docker Compose. The [stable Compose file](https://raw.githubusercontent.com/Open-VCS/SourceLab/stable/docker-compose.yml) publishes web and native ports on all interfaces by default.

```sh
mkdir sourcelab && cd sourcelab
curl -fsSLO https://raw.githubusercontent.com/Open-VCS/SourceLab/stable/docker-compose.yml
sudo install -d -m 0750 -o 1000 -g 1000 ./data
docker compose up -d
```

Open **[http://localhost:8080](http://localhost:8080)**. The container runs as non-root `1000:1000` and generates `/data/sourcelab.toml` on first start. Keep `./data` persistent and writable. For rootless containers, user namespace remapping or existing data, follow the [storage guidance](Docs/DEPLOYMENT.md#non-root-containers-and-persistent-storage) instead of using the ownership command above.

Compose uses `ghcr.io/open-vcs/sourcelab:latest` for stable releases. To follow `main`, set `SOURCELAB_IMAGE=ghcr.io/open-vcs/sourcelab:dev` in `.env` before starting. For reproducible deployments, [pin a version or digest](Docs/DEPLOYMENT.md#pin-a-published-image).

**Before allowing remote access**, [configure HTTPS and native TLS](Docs/DEPLOYMENT.md#lore-native-transports-and-tls). Set `SOURCELAB_PUBLIC_URL` for the web interface and `SOURCELAB_LORE_PUBLIC_URL` for native clients. Set `SOURCELAB_PUBLIC_HOST` to the hostname in the web URL. Use trusted certificates and keep the unauthenticated health port `41339` on loopback.

- Native Lore needs **TCP and UDP on port 41337** by default. An HTTP reverse proxy cannot carry native QUIC. Keep the authentication origin reachable over gRPC-capable HTTP/2.
- Sign in through a [SourceLab device approval or Lore token](Docs/LORE_INTEGRATION.md). With [SourceLab’s pinned Lore](config/lore.version), revocation applies to new sessions and calls but cannot disconnect an already open QUIC session.

## Architecture

![Browsers use the SourceLab web API. Native clients connect to the official Lore server. Runner builds revisions and mirrors synchronise content.](Docs/assets/sourcelab-architecture.svg)

The Go backend serves the SvelteKit interface and stores accounts, permissions and collaboration data in SQL. It supervises the **official, unmodified `loreserver`** as a child process. Lore owns repository content and serves native clients directly. SourceLab uses official gRPC APIs and falls back to the official CLI where no suitable RPC exists.

The separately installed Runner polls SourceLab over outbound HTTPS. Mirrors exchange repository content with external servers, while webhooks notify other services of changes.

## Documentation

| Topic | Guides |
| --- | --- |
| Deployment | [Installation and networking](Docs/DEPLOYMENT.md) · [Architecture](Docs/ARCHITECTURE.md) · [Backup and restore](Docs/BACKUP_RESTORE.md) |
| Administration | [Instance configuration](Docs/INSTANCE_CONFIGURATION.md) · [Governance](Docs/INSTANCE_GOVERNANCE.md) · [Monitoring](Docs/INSTANCE_STATS.md) |
| Authentication | [Native Lore clients](Docs/LORE_INTEGRATION.md) · [Passkeys](Docs/BROWSER_PASSKEYS.md) · [TOTP](Docs/BROWSER_TOTP.md) · [External OIDC](Docs/EXTERNAL_WEB_OIDC.md) |
| Repositories | [Repository administration](Docs/REPOSITORY_ADMINISTRATION.md) · [Branch protection](Docs/NATIVE_BRANCH_PROTECTION.md) · [Mirror configuration](Docs/REPOSITORY_MIRROR_CONFIGURATION.md) |
| Reviews and assets | [Code Owners](Docs/CODEOWNERS.md) · [Required checks](Docs/REQUIRED_REVISION_CHECKS.md) · [Preview plugins](Docs/PREVIEW_PLUGINS.md) · [Unreal inspector](Docs/UNREAL_METADATA_PREVIEW.md) |
| CI/CD | [Install Runner](https://github.com/Open-VCS/sourcelab-runner/blob/main/INSTALL.md) · [Pipelines and queues](Docs/SOURCE_LAB_RUNNER_QUEUE.md) · [External CI](Docs/REVISION_STATUS_REPORTING.md) · [OCI integration](Docs/OCI_REGISTRY.md) |
| Development | [Local setup and testing](CONTRIBUTING.md) · [Native release checks](Docs/NATIVE_RELEASE_REHEARSAL.md) |

<details>
<summary>More guides by workflow</summary>

- **Browse and review:** [Code search](Docs/CODE_SEARCH.md) · [File locks](Docs/NATIVE_FILE_LOCKS.md) · [Suggested changes](Docs/REVIEW_SUGGESTIONS.md) · [Background merges](Docs/BACKGROUND_PULL_MERGES.md)
- **Inspect assets:** [Unreal thumbnails](Docs/UNREAL_TEXTURE_PREVIEWS.md) · [Image comparisons](Docs/RASTER_ASSET_COMPARISONS.md) · [Audio and video](Docs/MEDIA_PREVIEWS.md) · [3D geometry](Docs/GLB_GEOMETRY_PREVIEWS.md)
- **Organise work:** [Teams](Docs/TEAM_MANAGEMENT.md) · [Issues](Docs/ISSUES.md) · [Team boards](Docs/TEAM_ISSUE_BOARD.md) · [Wikis](Docs/WIKI_NATIVE_REPOSITORY.md)
- **Publish and integrate:** [Releases](Docs/repository-releases.md) · [Packages](Docs/repository-packages.md) · [Webhooks](Docs/REPOSITORY_WEBHOOKS.md)
- **Operate an instance:** [Audit logs](Docs/REPOSITORY_AUDIT_LOG.md) · [Read-only showcase mode](Docs/DEPLOYMENT.md#read-only-showcase-mode)

</details>

## Contributing

[Report a bug or request a feature](https://github.com/Open-VCS/SourceLab/issues). Include reproduction steps for bugs or describe the workflow you want to improve. Documentation corrections, tests and code changes are welcome as focused pull requests against `main`. See the [contribution guide](CONTRIBUTING.md) for setup and checks.

## Supporting SourceLab

SourceLab is free and open-source software under the [GNU General Public License v3.0](LICENSE). You can use, study, modify and share it under that licence. Voluntary sponsorship helps sustain development, infrastructure and maintenance. All features are available to everyone, regardless of sponsorship.

---

> **AI disclosure:** SourceLab is developed with the assistance of AI tools. AI-generated and AI-assisted code, tests and documentation are included in this project.
