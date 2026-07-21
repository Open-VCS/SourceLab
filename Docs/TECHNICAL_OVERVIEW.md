# SourceLab Technical Overview

## Overview

SourceLab is a web platform built around a direct, versioned integration with Lore.

The system separates five concerns:

1. web presentation;
2. application and collaboration services;
3. Lore repository operations;
4. metadata persistence;
5. repository and artefact storage.

```text
Browser
   │
   ▼
SourceLab Web
   │ HTTPS
   ▼
SourceLab Server
   ├── Identity and access
   ├── Organisations and projects
   ├── Issues and review
   ├── Repository orchestration
   ├── Webhooks and events
   └── Administration
            │
            ▼
     Lore Integration
            │
            ▼
   Lore repositories
```

## Proposed technology stack

### Backend

- **Language:** Rust
- **HTTP framework:** Actix Web
- **Async runtime:** Tokio
- **Database access:** SQLx
- **Primary database:** PostgreSQL
- **API style:** REST with OpenAPI documentation
- **Background jobs:** PostgreSQL-backed queue initially
- **Logging and tracing:** `tracing` ecosystem

Actix Web is preferred because it is mature, performant, and familiar to the maintainers.

### Frontend

- **Language:** TypeScript
- **Framework:** SvelteKit
- **Rendering:** server-side rendering where useful
- **API client:** generated or strongly typed from the OpenAPI contract

The frontend must not implement repository logic. Repository data and operations come from SourceLab's API.

### Lore integration

Prefer the first viable option in this order:

1. a stable Lore Rust library;
2. a stable Lore server API;
3. a machine-readable Lore command interface;
4. a small versioned API added to Lore.

The initial implementation must inspect the current Lore and `loreserver` code before locking the integration method.

Human-readable command output must not be treated as a stable API.

### Storage

- **Metadata:** PostgreSQL
- **Lore repositories:** dedicated filesystem storage managed through Lore
- **Attachments and artefacts:** filesystem initially, S3-compatible storage later
- **Temporary work:** dedicated bounded temporary directory

## Application modules

A modular monolith is the recommended starting point.

```text
sourcelab-server
├── api
├── auth
├── users
├── organisations
├── projects
├── repositories
├── collaboration
├── lore
├── jobs
├── storage
└── database
```

The Lore service may run separately when required for transport handling, fault isolation, or native repository execution. Ordinary SourceLab modules should remain in one application until real operational pressure justifies separation.

## Core domain concepts

SourceLab should model concepts that are meaningful for Lore rather than an imagined lowest common denominator.

| Concept | Meaning |
|---|---|
| Project | A collaboration space containing a Lore repository and project features |
| Repository | A hosted Lore repository |
| Revision | A Lore historical revision |
| Reference | A Lore-supported named or movable historical pointer, when applicable |
| Tree | A directory-like view of repository contents |
| Change Set | Changes reported by Lore between repository states |
| Change Request | A proposal to integrate or accept changes using supported Lore operations |
| Release | A named published project version with optional artefacts |

Exact naming should follow Lore's current terminology after the integration audit.

## Service boundaries

### Identity and access

Responsible for:

- local accounts;
- sessions and access tokens;
- organisations and teams;
- role and permission evaluation.

### Project and repository service

Responsible for:

- project lifecycle;
- repository metadata;
- storage allocation;
- permission checks;
- dispatching repository operations to Lore;
- exposing repository results through the public API.

### Collaboration service

Responsible for:

- issues;
- comments;
- labels;
- change requests;
- reviews;
- releases;
- notifications.

### Event and job service

Responsible for:

- audit events;
- webhook delivery;
- activity feeds;
- background jobs;
- retries and failure reporting.

### Lore integration service

Responsible for:

- integration-version checks;
- repository creation and opening;
- tree, file, history, revision, and comparison operations;
- remote transport integration;
- repository integrity and health reporting;
- typed translation of Lore errors into SourceLab API errors.

## API principles

- The public API should expose SourceLab and Lore concepts clearly.
- Lore identifiers must be treated as opaque unless Lore explicitly defines their structure.
- Long-running repository operations should return observable job records.
- Error responses should distinguish validation, permission, repository, Lore-integration, and operational failures.
- Internal Lore integration contracts should be versioned separately from the public API.
- Physical repository paths must never be exposed through public APIs.

## Security principles

- Repository storage paths are generated internally.
- User-controlled path fragments never become physical repository paths.
- Lore operations run with the least privilege practical.
- The main API process must not construct shell command strings from user input.
- Authentication, authorisation, repository visibility, and transport permissions are checked independently.
- Secrets are stored outside repository data.
- Diff, archive, upload, and syntax-rendering operations have resource limits.
- Administrative and destructive actions are auditable.

## Observability

The initial system should provide:

- structured logs;
- request tracing;
- Lore-operation timings;
- background-job state;
- repository storage metrics;
- application health and readiness endpoints;
- Lore integration health;
- audit logs for administrative actions.
