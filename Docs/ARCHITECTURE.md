# SourceLab Architecture

## Architectural goals

The architecture must support multiple VCS technologies without reducing every system to a poor imitation of Git.

The design therefore uses:

- a provider-neutral core domain;
- explicit provider capabilities;
- isolated provider execution;
- shared collaboration services;
- provider-specific extensions where necessary.

## Context diagram

```text
                         ┌────────────────────┐
                         │ SourceLab Cloud    │
                         │ or self-hosted     │
                         └─────────┬──────────┘
                                   │
               ┌───────────────────┼───────────────────┐
               │                   │                   │
        Web browser          VCS clients          Automation
               │                   │                   │
               ▼                   ▼                   ▼
        HTTPS web/API      Clone/fetch/push       API/webhooks
               │                   │                   │
               └───────────────────┼───────────────────┘
                                   ▼
                         SourceLab application
                                   │
                         ┌─────────┴─────────┐
                         ▼                   ▼
                   Metadata store      Provider runtime
                                             │
                                  ┌──────────┴──────────┐
                                  ▼                     ▼
                            Git repositories      Lore repositories
```

## Recommended runtime topology

```text
Reverse Proxy
    │
    ├── Web Frontend
    │
    ├── API Server
    │      ├── PostgreSQL
    │      ├── Object Storage
    │      └── Job Queue
    │
    └── VCS Transport Gateway
           ├── Git Provider Worker
           └── Lore Provider Worker
```

The web API and VCS transport gateway may initially ship in one binary, but their responsibilities should remain distinct.

## Modular monolith first

SourceLab should begin as a modular monolith rather than a collection of microservices.

Reasons:

- transactions across users, projects, permissions, and issues remain straightforward;
- deployment stays manageable for self-hosters;
- observability is simpler;
- the team can discover real boundaries before committing to network boundaries;
- provider workers can still be isolated where execution risk is higher.

A module should become a separate service only when there is a demonstrated need such as independent scaling, fault isolation, security isolation, or a different release cadence.

## Repository lifecycle

### Creation

1. A user creates a project and chooses a VCS provider.
2. SourceLab validates provider availability and organisation policy.
3. The repository service allocates a storage identifier.
4. The provider creates an empty repository.
5. SourceLab stores repository metadata and capabilities.
6. Clone and push endpoints become available.

### Read operation

1. The API receives a request for a tree, revision, or diff.
2. Authorisation is evaluated.
3. The repository service resolves the provider and storage identifier.
4. The provider operation is dispatched.
5. The provider returns a neutral response plus optional provider extensions.
6. The API returns the result to the frontend.

### Push operation

1. The transport gateway authenticates the user or token.
2. SourceLab evaluates repository write permissions.
3. The request is routed to the correct provider.
4. The provider accepts or rejects the update.
5. The repository service records newly visible revisions and references.
6. Events, webhooks, indexing, and review updates are scheduled.

## Storage architecture

SourceLab should keep metadata and repository content separate.

### Metadata database

Stores:

- accounts and sessions;
- organisations, teams, and membership;
- projects and repository records;
- provider identifiers and capability snapshots;
- issues, comments, reviews, and notifications;
- webhook configuration and delivery history;
- audit records;
- job state.

### Repository storage

Repository storage is addressed by generated identifiers rather than user-facing paths.

```text
repositories/
├── 00/
│   └── 00a4f2...
├── 01/
│   └── 01bc91...
└── ...
```

The provider owns the format inside its assigned repository directory. The application core must not edit provider-owned data directly.

### Object storage

Large, replaceable, or externally served objects may use filesystem or S3-compatible storage:

- release artefacts;
- avatars;
- issue attachments;
- generated archives;
- CI artefacts in later releases.

## Permissions model

A practical initial role model:

| Role | Typical access |
|---|---|
| Guest | View public or explicitly shared project content |
| Reporter | Read repository and project activity |
| Developer | Push permitted changes and participate in reviews |
| Maintainer | Manage repository settings and project workflows |
| Owner | Manage organisation policy, membership, and destructive actions |

Provider-specific restrictions may refine these roles. For example, a provider can declare protected-reference support or custom write policies.

## Capability negotiation

Capabilities are evaluated at three levels:

1. **Provider capability** — the provider implementation can support the feature.
2. **Repository capability** — the specific repository format or version supports it.
3. **Policy capability** — the SourceLab instance or organisation permits it.

The effective capability is the intersection of all three.

```text
Effective Capability
    = Provider Support
    ∩ Repository Support
    ∩ Instance and Organisation Policy
```

## Failure handling

- Provider failures return typed errors.
- Long-running operations are cancellable where safe.
- Failed post-push jobs do not invalidate a successful repository update.
- Webhook failures are retried with bounded backoff.
- Repository corruption checks are provider-owned but surfaced through a common health model.
- Administrative repair operations must be auditable.

## Backup and restore

A complete backup requires:

- a consistent database snapshot;
- repository storage;
- object storage;
- instance secrets and configuration;
- provider version metadata.

SourceLab should provide a coordinated backup command rather than expecting administrators to guess which directories matter.
