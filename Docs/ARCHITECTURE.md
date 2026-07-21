# SourceLab Architecture

## Architectural goals

SourceLab should provide a complete web and collaboration platform for Lore while keeping the repository engine independent.

The architecture uses:

- a modular SourceLab application;
- a direct, versioned Lore integration boundary;
- clear ownership of metadata and repository content;
- isolated repository execution where useful;
- shared collaboration and permission services.


## Context diagram

```text
                         ┌────────────────────┐
                         │ SourceLab Cloud    │
                         │ or self-managed    │
                         └─────────┬──────────┘
                                   │
               ┌───────────────────┼───────────────────┐
               │                   │                   │
        Web browser          Lore clients          Automation
               │                   │                   │
               ▼                   ▼                   ▼
        HTTPS web/API       Lore transport       API/webhooks
               │                   │                   │
               └───────────────────┼───────────────────┘
                                   ▼
                         SourceLab application
                                   │
                         ┌─────────┴─────────┐
                         ▼                   ▼
                   Metadata store       Lore service
                                             │
                                             ▼
                                      Lore repositories
```

## Recommended runtime topology

```text
Reverse Proxy
    │
    ├── SourceLab Web
    ├── SourceLab Server
    │      ├── PostgreSQL
    │      ├── Attachment Storage
    │      └── Background Jobs
    │
    └── Lore Service
           └── Lore Repository Storage
```

The Lore service may be the existing `loreserver`, an extended form of it, or a dedicated integration process built from stable Lore crates. The implementation must be chosen after inspecting the current Lore code and APIs.

## Modular monolith first

SourceLab should begin as a modular monolith.

Reasons:

- user, project, permission, issue, and repository metadata transactions remain straightforward;
- self-hosted deployment stays manageable;
- observability and debugging are simpler;
- real module boundaries can emerge before network boundaries are introduced;
- Lore execution can still be isolated separately where justified.

A SourceLab module should become a separate service only when independent scaling, fault isolation, security isolation, or a different release cadence creates a demonstrated need.

## Responsibility boundary

### SourceLab owns

- users and sessions;
- organisations, teams, and membership;
- projects and repository metadata;
- permissions and visibility;
- issues, comments, reviews, and releases;
- audit records;
- webhooks and background jobs;
- instance administration;
- the web and public API experience.

### Lore owns

- repository format;
- repository creation and validation;
- revisions and history;
- source trees and file contents;
- change calculations;
- remote source-control operations;
- repository integrity semantics.

SourceLab must not edit Lore-owned repository files directly.

## Repository lifecycle

### Creation

1. A user creates a project and repository.
2. SourceLab validates permissions and instance policy.
3. SourceLab allocates an internal storage identifier.
4. SourceLab requests repository creation through the Lore integration.
5. Lore creates and validates the repository.
6. SourceLab stores repository metadata and health state.
7. Supported Lore access endpoints become available.

### Read operation

1. The API receives a request for a tree, file, revision, history page, or comparison.
2. SourceLab evaluates visibility and permissions.
3. SourceLab resolves the internal repository identifier.
4. The request is dispatched through the Lore integration.
5. Lore returns typed repository data or a typed error.
6. SourceLab returns the result to the frontend.

### Remote write operation

1. The Lore transport endpoint authenticates the user or token.
2. SourceLab evaluates repository write permission.
3. Lore receives and validates the update.
4. Lore commits the repository change.
5. SourceLab records activity and schedules follow-up jobs.
6. Failed secondary work does not invalidate a successful repository update.

## Storage architecture

### Metadata database

PostgreSQL stores:

- accounts and sessions;
- organisations, teams, and membership;
- projects and repository records;
- repository storage identifiers and health;
- issues, comments, reviews, and notifications;
- webhook configuration and delivery history;
- audit records;
- background-job state.

### Repository storage

Lore repository storage is addressed by generated identifiers rather than user-facing names.

```text
repositories/
├── 00/
│   └── 00a4f2...
├── 01/
│   └── 01bc91...
└── ...
```

Requirements:

- no user-controlled physical paths;
- path traversal and symlink protection;
- atomic repository creation where practical;
- cleanup after failed creation;
- bounded filesystem permissions;
- repository isolation;
- compatibility with backup and restore.

The Lore integration owns the contents of each allocated repository directory.

### Attachment and artefact storage

Filesystem or S3-compatible storage may hold:

- avatars;
- issue attachments;
- release artefacts;
- generated archives;
- future automation artefacts.

## Permission model

| Role | Typical access |
|---|---|
| Guest | View public or explicitly shared project content |
| Reporter | Read repository and project activity |
| Developer | Write permitted repository changes and participate in collaboration |
| Maintainer | Manage repository settings and project workflows |
| Owner | Manage organisation policy, membership, and destructive actions |

Every protected operation must be authorised by the backend. Hidden frontend controls are not an access-control mechanism.

## Background jobs

Use persistent background jobs for operations such as:

- repository creation and deletion;
- repository import;
- integrity checks;
- archive generation;
- large comparisons;
- webhook delivery;
- notification fan-out.

The initial implementation may use a PostgreSQL-backed worker.

## Failure handling

- Lore failures return typed integration errors.
- Long-running operations expose job state.
- Failed secondary jobs do not invalidate successful repository updates.
- Webhooks use bounded retries.
- Repository corruption is detected by Lore and surfaced through SourceLab health models.
- Administrative repair operations are auditable.
- SourceLab must refuse unsafe integration-version combinations.

## Backup and restore

A complete backup includes:

- a consistent PostgreSQL snapshot;
- Lore repository storage;
- attachment and artefact storage;
- instance configuration and secrets;
- Lore and SourceLab version metadata.

SourceLab should provide coordinated backup and restore commands rather than expecting administrators to infer the required storage manually.
