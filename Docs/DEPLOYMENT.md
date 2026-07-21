# SourceLab Deployment Model

## Editions

SourceLab is intended to support two deployment forms from the same core codebase.

### SourceLab Cloud

A managed SaaS service operated by the SourceLab project or an authorised operator.

### SourceLab Self-Managed

A deployment installed on infrastructure controlled by the user or organisation.

The self-managed product should support the same repository and collaboration fundamentals as the hosted service.

## Initial self-hosted topology

```text
Docker Compose
├── sourcelab-web
├── sourcelab-server
├── sourcelab-provider-git
├── sourcelab-provider-lore
├── postgres
└── optional object storage
```

A reverse proxy may be bundled for development examples, but production installations should also work behind an existing proxy such as Caddy, NGINX, or Traefik.

## Installation goals

- One documented Docker Compose path.
- Persistent volumes clearly identified.
- Configuration through environment variables and mounted configuration files.
- Automated database migrations.
- Health checks for every long-running service.
- Upgrade and rollback documentation.
- A built-in backup and restore command.
- No requirement for Kubernetes.

## Configuration areas

### Instance

- public URL;
- instance name;
- registration policy;
- enabled VCS providers;
- default visibility;
- upload and repository limits;
- outbound email;
- webhook policy;
- telemetry policy.

### Authentication

- local accounts;
- OpenID Connect;
- OAuth where appropriate;
- LDAP or enterprise identity in later releases;
- SSH keys;
- personal and project access tokens.

### Storage

- repository root;
- object storage backend;
- temporary working directory;
- archive cache;
- backup destination.

## Networking

SourceLab may expose several protocol surfaces:

| Surface | Purpose |
|---|---|
| HTTPS | Web application, API, and HTTPS repository transport |
| SSH | Provider repository transport |
| Internal RPC | API-to-provider communication |
| Metrics | Optional internal observability endpoint |

Internal provider RPC should not be exposed publicly.

## SaaS tenancy

SourceLab Cloud should use explicit tenant boundaries at the organisation level while preserving global user identities where desired.

Repository storage keys must never be derived solely from user-controlled names. Database queries, object-storage prefixes, job ownership, and audit events must carry tenant identity explicitly.

## Scaling path

### Stage 1: Single node

- one API instance;
- one database;
- local repository storage;
- local provider workers;
- filesystem artefact storage.

### Stage 2: Durable shared services

- managed PostgreSQL;
- S3-compatible object storage;
- multiple API instances;
- shared job queue;
- repository storage on a durable volume or repository-storage service.

### Stage 3: Provider and storage partitioning

- provider worker pools;
- repository sharding;
- read replicas and cache layers;
- regional clone endpoints;
- independent background processing.

The project should not implement Stage 3 complexity before measured demand requires it.

## Backup requirements

A supported backup must include:

- PostgreSQL data;
- repository storage;
- object storage or an inventory of externally managed objects;
- instance configuration;
- encryption and signing keys;
- provider manifests and versions.

Backups should be restorable to a fresh instance using a documented command sequence.

## Upgrade policy

- Database migrations must be versioned and reversible where practical.
- Provider API compatibility must be checked before startup.
- The application should refuse unsafe mixed-version operation.
- Long-running migrations should provide progress and recovery guidance.
- Release notes must identify backup requirements and breaking changes.

## Development environment

A contributor should be able to start the core system with one command, for example:

```bash
docker compose up --build
```

Native development of the backend and frontend should remain possible without forcing every component into a container.
