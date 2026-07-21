# SourceLab Initial Roadmap

## Guiding rule

Build an excellent Lore repository-hosting platform before expanding into a broad DevOps suite.

## Phase 0 — Lore integration validation

### Goals

- Inspect the current Lore and `loreserver` implementation.
- Choose and version the SourceLab-to-Lore integration boundary.
- Prove real repository creation and read operations.
- Establish safe repository storage ownership.

### Deliverables

- Architecture Decision Records.
- Minimal Actix Web backend.
- Minimal SvelteKit frontend compiled to static assets and served by Actix Web.
- Single SourceLab application image containing the frontend, backend, jobs, Lore transport, and Lore integration.
- SQLite and PostgreSQL connections and migrations.
- Real Lore integration spike.
- Basic page that opens a Lore repository and lists its root tree.
- Native SQLite development environment with a one-command startup script.
- Optional Docker Compose deployment environment.

### Exit criteria

A real Lore repository can be created, reopened, browsed, queried for history, and inspected through SourceLab without SourceLab editing repository internals directly.

## Phase 1 — Usable self-hosted Lore forge

### Goals

- Make SourceLab useful for an individual or small team.
- Establish a reliable self-hosted installation path.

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
- SQLite single-node and PostgreSQL deployment profiles.
- Backup and restore tooling.

### Exit criteria

A small team can host and actively use Lore projects on one SourceLab instance for normal repository work.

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
- Horizontal SourceLab API scaling.
- Repository-storage operational tooling.
- Administrative support tools.
- Status and incident tooling.
- Data export and account-deletion workflows.

### Exit criteria

SourceLab can run as a hosted service with documented operational controls and tenant boundaries.

## Phase 4 — Automation and ecosystem

### Potential deliverables

- Automation runner protocol.
- Pipeline definitions.
- Release automation.
- Artefact registries.
- Repository mirroring and backup replication.
- Source search and indexing.
- Project boards.
- Enterprise identity and compliance controls.

## Deferred features

The following remain deferred until repository hosting is stable:

- Kubernetes-native control plane;
- broad project-management suite;
- built-in chat;
- large extension marketplace;
- high-availability repository orchestration;
- enterprise-only forks of the core codebase.

## Suggested first issues

1. Audit current Lore crates, `loreserver`, protocols, and repository APIs.
2. Record the Lore integration decision in an ADR.
3. Create the SourceLab Cargo workspace and Actix Web server.
4. Create the SvelteKit frontend.
5. Add SQLite and PostgreSQL migrations and project metadata.
6. Implement repository storage allocation and path safety.
7. Implement real Lore repository creation and opening.
8. Implement Lore tree, file, history, revision, and comparison operations.
9. Create the first repository browser page.
10. Write the native SQLite development workflow and optional Docker deployment profiles.
11. Add integration tests using real Lore repositories.
12. Implement authentication and repository permissions.
