# SourceLab Initial Roadmap

## Guiding rule

Build a useful repository-hosting platform before attempting to build a complete DevOps suite.

## Phase 0 — Architecture validation

### Goals

- Validate the provider-neutral domain model.
- Prove that Git and Lore can both implement the same core browsing operations.
- Establish repository storage boundaries.
- Decide the provider process and RPC model.

### Deliverables

- SourceLab repository under the OpenVCS GitHub organisation.
- Architecture decision records.
- Minimal backend service.
- Git provider prototype.
- Lore provider prototype.
- Provider conformance test harness.
- Basic web page that opens a repository and lists its root tree.

### Exit criteria

A Git repository and a Lore repository can both be created, opened, browsed, and queried for history without provider-specific logic leaking into the frontend.

## Phase 1 — Usable self-hosted forge

### Goals

- Make SourceLab useful for a small team.
- Establish a reliable self-hosted installation path.

### Deliverables

- Local user accounts.
- Organisations and teams.
- Project and repository creation.
- Git clone, fetch, and push.
- Lore clone, fetch, and push.
- Repository tree and file views.
- Revision history and revision detail.
- Diff views.
- Repository visibility and permissions.
- SSH key and access-token management.
- Docker Compose deployment.
- Backup and restore tooling.

### Exit criteria

A small team can host active Git and Lore projects on one SourceLab instance without using another forge for basic repository work.

## Phase 2 — Collaboration

### Goals

- Add the features required for normal team development workflows.

### Deliverables

- Issues and comments.
- Labels and milestones.
- Change requests using provider capabilities.
- Inline review comments.
- Merge or integration actions where supported.
- Notifications.
- Activity feeds.
- Webhooks.
- Protected references or provider-equivalent policies.

### Exit criteria

Teams can discuss, review, and integrate changes entirely within SourceLab for supported workflows.

## Phase 3 — Hosted service readiness

### Goals

- Operate SourceLab as a secure multi-tenant service.

### Deliverables

- Tenant isolation review.
- Abuse and rate limiting.
- Quotas and billing hooks.
- Managed object storage.
- Horizontal API scaling.
- Provider worker pools.
- Administrative support tools.
- Status and incident tooling.
- Data export and account deletion workflows.

### Exit criteria

The platform can run as SourceLab Cloud with documented operational controls and tenant boundaries.

## Phase 4 — Automation and ecosystem

### Potential deliverables

- CI runner protocol.
- Pipeline definitions.
- Release automation.
- Package and artefact registries.
- Repository mirroring.
- Importers from major forges.
- Additional VCS providers.
- Provider SDK and third-party conformance programme.
- Code search and indexing.

## Deferred features

The following should remain deferred until the core platform is stable:

- full Kubernetes-native control plane;
- broad project-management suite;
- built-in chat;
- large marketplace system;
- arbitrary in-process third-party plugins;
- enterprise-only forks of the core codebase;
- provider support that cannot preserve the VCS's actual semantics.

## Suggested first issues

1. Define the provider descriptor and capability schema.
2. Define neutral revision, reference, tree, and diff models.
3. Create the SourceLab server workspace.
4. Add PostgreSQL migrations and project metadata.
5. Implement provider-worker lifecycle management.
6. Implement a read-only Git provider spike.
7. Implement a read-only Lore provider spike.
8. Build shared conformance tests.
9. Create the first repository browser page.
10. Write a Docker Compose development environment.
