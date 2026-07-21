# SourceLab Technical Overview

## Overview

SourceLab is a multi-service web platform built around a provider-neutral application core and a set of VCS adapters.

The system separates five concerns:

1. web presentation;
2. application and collaboration services;
3. VCS-provider integration;
4. metadata persistence;
5. repository and artefact storage.

```text
Browser
   │
   ▼
Web Frontend
   │ HTTPS
   ▼
SourceLab API
   ├── Identity and access
   ├── Organisations and projects
   ├── Issues and review
   ├── Repository orchestration
   ├── Webhooks and events
   └── Provider registry
            │
            ▼
      VCS Provider Layer
       ├── Git provider
       ├── Lore provider
       └── Future providers
            │
            ▼
Repository Storage
```

## Proposed technology stack

The stack below is a recommendation rather than a locked decision.

### Backend

- **Language:** Rust
- **HTTP framework:** Actix Web
- **Async runtime:** Tokio (used by Actix Web)
- **Database access:** SQLx
- **API style:** REST initially, with event streams or WebSockets where useful
- **Background jobs:** database-backed queue initially; dedicated broker only when required

Rust is a strong fit because Lore and parts of the wider OpenVCS ecosystem already use it, and repository-hosting services benefit from predictable performance and memory safety. Actix Web is preferred for the HTTP layer because it is mature, performant, and aligns with the project maintainers' existing experience.

### Frontend

- **Language:** TypeScript
- **Framework:** SvelteKit or React
- **Rendering:** server-side rendering for public repository pages where practical
- **API client:** generated from an OpenAPI specification

The frontend must not contain repository logic. It presents capability-aware views based on API responses.

### Data services

- **Primary database:** PostgreSQL
- **Development database:** PostgreSQL in containers; SQLite only for isolated tests or an intentionally limited single-user mode
- **Cache:** optional Redis-compatible service when scale justifies it
- **Object storage:** filesystem by default, S3-compatible storage as an alternative

### Deployment

- Docker Compose for initial self-hosting.
- Rootless container support where practical.
- Kubernetes manifests or Helm only after the operational model stabilises.

## Core domain concepts

The application core should use neutral names.

| Core concept | Meaning |
|---|---|
| Repository | A hosted source repository managed by a provider |
| Revision | An immutable historical state or change identifier |
| Reference | A named or movable pointer supported by a provider |
| Tree | A directory-like view of repository content |
| Change Set | A provider-reported set of changes between revisions |
| Change Request | A proposal to integrate one line of development into another |
| Release | A named published project version with optional artefacts |
| Capability | A declared feature supported by a provider or repository |

Provider-specific vocabulary may still be shown in the user interface. For example, a Git provider may label a reference as a branch or tag, while Lore may expose its own terminology.

## Service boundaries

### Identity service

Responsible for:

- local accounts;
- sessions and tokens;
- external identity providers;
- organisation and team membership;
- role and permission evaluation.

### Repository service

Responsible for:

- repository lifecycle;
- provider selection;
- storage allocation;
- repository metadata;
- clone and push endpoint routing;
- provider operation orchestration.

### Collaboration service

Responsible for:

- issues;
- comments;
- change requests;
- reviews;
- labels;
- milestones;
- notifications.

### Event service

Responsible for:

- audit events;
- webhook delivery;
- activity feeds;
- internal asynchronous work.

### Provider service

Responsible for:

- provider registration;
- capability negotiation;
- provider health;
- operation dispatch;
- compatibility-version checks.

## API principles

- Public APIs should expose SourceLab domain concepts.
- Provider-specific data should live in explicit extension objects.
- Every repository response should include provider identity and capabilities.
- Unsupported operations should return structured capability errors, not generic failures.
- Long-running repository tasks should return job identifiers and observable progress.
- Internal provider APIs should be versioned independently from the public API.

## Security principles

- Repository processes run with the least privilege possible.
- Provider operations must not execute arbitrary user-controlled commands in the main API process.
- Storage paths are generated internally and never accepted directly from clients.
- Authentication, authorisation, repository visibility, and transport permissions are checked independently.
- Secrets are stored outside repository data and encrypted where appropriate.
- Webhook delivery must protect against server-side request forgery.
- Archive extraction, diff generation, and syntax rendering require resource limits.

## Observability

The initial system should provide:

- structured logs;
- request tracing;
- provider-operation timings;
- queue depth and job-failure metrics;
- repository storage metrics;
- health and readiness endpoints;
- audit logs for administrative actions.

## Initial implementation shape

A modular monolith is the recommended starting point.

```text
sourcelab-server
├── api
├── auth
├── organisations
├── repositories
├── collaboration
├── providers
├── jobs
├── storage
└── database
```

Provider workers may run as separate processes from the beginning if isolation requires it. Other service boundaries should remain modules until real scaling or deployment pressure justifies splitting them.
