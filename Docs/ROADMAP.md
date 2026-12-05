# SourceLab Initial Roadmap

## Guiding rule

Build an excellent Lore repository-hosting platform before expanding into a broad DevOps suite.

## Phase 0 — Lore and persistence validation

### Goals

- Inspect the current official Lore and `loreserver` behaviour.
- Establish the supervised official-`loreserver` boundary and verify its gRPC and CLI surfaces.
- Establish GORM as a clean persistence boundary.
- Prove real repository creation and read operations.
- Establish safe repository storage ownership.

### Deliverables

- Architecture Decision Records.
- Minimal Go backend using the standard `net/http` router.
- Minimal SvelteKit frontend compiled to static assets and served by the Go backend.
- Single SourceLab application image containing the frontend, Go backend, and supervised official `loreserver`.
- GORM models and persistence stores with explicit mapping to domain types.
- Additive GORM schema creation for fresh installations.
- SQLite, PostgreSQL, and MySQL schema and integration suites.
- MariaDB compatibility suite before claiming MariaDB support.
- Real Lore integration through official gRPC and CLI surfaces.
- Basic page that opens a Lore repository and lists its root tree.
- Native SQLite development environment with a one-command startup script.
- Optional Docker Compose deployment environment.

### Exit criteria

A real Lore repository can be created, reopened, browsed, queried for history, and inspected through SourceLab without SourceLab editing repository internals directly.

The same metadata workflows pass against SQLite, PostgreSQL, and MySQL through GORM.

## Phase 1 — Usable self-hosted Lore forge

### Goals

- Make SourceLab useful for an individual or small team.
- Establish reliable native and containerised installation paths.

### Deliverables

- Local user accounts and sessions.
- Organisations and teams.
- Project and repository creation.
- Supported Lore remote access.
- Repository tree and file views.
- Revision history and detail.
- Revision comparison.
- Repository visibility and permissions.
- Access-token or transport-credential management.
- Native and Docker deployment paths.
- SQLite single-node profile.
- PostgreSQL and MySQL external-database profiles.
- Tested MariaDB profile where compatibility is claimed.
- Backup and restore tooling for every supported backend.

### Exit criteria

A small team can host and actively use Lore projects on one SourceLab instance for normal repository work using any database backend declared supported by that release.

## Phase 2 — Collaboration

### Goals

- Add the collaboration features required for ordinary team development.

### Deliverables

- Issues and comments.
- Labels and milestones.
- Change requests based on Lore-supported workflows.
- Inline review comments.
- Integration actions supported by Lore.
- Notifications and activity feeds.
- Webhooks.
- Protected development lines or equivalent Lore policies.
- Release pages and artefacts.

### Exit criteria

Teams can discuss, review, and accept changes within SourceLab using Lore's real workflow.

## Phase 3 — Hosted-service readiness

### Goals

- Operate SourceLab as a secure multi-tenant hosted service.

### Deliverables

- Tenant-isolation review.
- Abuse prevention and rate limiting.
- Quotas and billing hooks.
- Managed attachment and artefact storage.
- PostgreSQL-backed horizontal SourceLab API scaling.
- Repository-storage operational tooling.
- Upgrade, rollback, backup, and restore automation.
- Monitoring, alerting, and audit export.
- Disaster-recovery testing.

### Exit criteria

SourceLab can operate as a managed service with measurable isolation, recovery, and operational guarantees.

## Phase 4 — Broader platform features

Potential later work:

- automation runners;
- source indexing and search;
- package or artefact registries;
- project boards;
- enterprise identity integrations;
- compliance controls;
- database-specific scale optimisations where justified.

These should not delay the core Lore forge.

## Immediate implementation order

1. Audit the official Lore and `loreserver` release and pin the expected version.
2. Create ADRs for Lore supervision, the persistence boundary, and the single-application deployment model.
3. Bootstrap the Go module, `cmd/sourcelab`, the SvelteKit frontend, and the GORM persistence layer.
4. Add authentication, organisations, projects, and repository metadata.
5. Make native SQLite development work without Docker.
6. Run equivalent persistence tests against PostgreSQL and MySQL.
7. Add and publish MariaDB compatibility only after its dedicated suite passes.
8. Integrate real Lore repository operations through gRPC and the official CLI.
9. Add repository browsing, history, comparison, issues, and permissions.
10. Add backup, restore, health, and optional container packaging.
