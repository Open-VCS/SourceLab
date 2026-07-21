# SourceLab Lore Integration

## Purpose

SourceLab depends on Lore for all repository-format and source-control behaviour.

This document defines the boundary between the SourceLab platform and Lore. The goal is to reuse Lore's existing implementation, keep responsibilities clear, and avoid copying repository logic into the web application.

## Design rules

1. Lore is the only repository engine supported by SourceLab.
2. SourceLab never edits Lore repository internals directly.
3. Integration contracts are typed and versioned.
4. Lore identifiers are opaque unless Lore explicitly defines their structure.
5. Unsupported operations are reported honestly.
6. Human-readable command output is not a stable integration API.
7. Real Lore integration tests are required; mocks alone are insufficient.

## Integration discovery

Before implementation, inspect the current Lore project and determine:

- available Rust crates;
- `loreserver` APIs and protocols;
- command-line machine-readable output;
- repository creation and opening APIs;
- history and revision APIs;
- tree and file-reading APIs;
- comparison and change APIs;
- remote transport support;
- repository integrity and recovery APIs;
- compatibility and versioning guarantees.

Record the chosen integration approach in an Architecture Decision Record.

## Preferred integration order

Use the first option that provides a stable, maintainable boundary:

1. stable Lore Rust crates shared by SourceLab and `loreserver`;
2. a stable internal `loreserver` API;
3. a machine-readable Lore command interface;
4. a minimal new API added to Lore.

Do not parse presentation-oriented terminal output.

## Ownership boundary

### SourceLab supplies

- authenticated user context;
- repository identity;
- internal storage identity;
- permission decision;
- requested operation;
- bounded request options;
- tracing and request identifiers.

### Lore supplies

- repository creation and validation;
- repository metadata owned by Lore;
- revision history;
- revision details;
- source-tree listings;
- file contents;
- comparisons and change sets;
- remote repository operations;
- integrity and health results;
- typed repository errors.

## Required operation set

The initial SourceLab vertical slice needs the following real operations:

- create repository;
- open repository;
- delete repository safely;
- inspect repository health;
- list repository root and nested paths;
- read a file at a selected repository state;
- list revision history;
- retrieve a revision;
- compare two repository states;
- expose the supported Lore remote access workflow.

Operations that Lore does not yet support should return a clear typed unsupported error and remain disabled in the interface.

## Conceptual Rust contract

The final API should follow existing Lore types where practical. A conceptual SourceLab-facing service may resemble:

```rust
pub trait LoreRepositoryService {
    async fn create_repository(
        &self,
        location: RepositoryLocation,
        options: CreateRepositoryOptions,
    ) -> Result<RepositorySummary, LoreIntegrationError>;

    async fn repository_health(
        &self,
        location: RepositoryLocation,
    ) -> Result<RepositoryHealth, LoreIntegrationError>;

    async fn list_history(
        &self,
        location: RepositoryLocation,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError>;

    async fn get_revision(
        &self,
        location: RepositoryLocation,
        selector: RevisionSelector,
    ) -> Result<Revision, LoreIntegrationError>;

    async fn read_tree(
        &self,
        location: RepositoryLocation,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError>;

    async fn read_file(
        &self,
        location: RepositoryLocation,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError>;

    async fn compare(
        &self,
        location: RepositoryLocation,
        base: RevisionSelector,
        head: RevisionSelector,
    ) -> Result<ChangeSet, LoreIntegrationError>;
}
```

This sketch is not authoritative over Lore's existing domain model. Prefer native Lore types and terminology after inspecting the implementation.

## Execution model

Lore operations may run:

- inside the SourceLab process through stable Lore crates; or
- in a separate Lore service through a typed internal API.

A separate process is preferred when it provides meaningful benefits:

- transport handling;
- crash isolation;
- resource limits;
- independent repository maintenance;
- separation of filesystem permissions;
- compatibility with the existing `loreserver` design.

Do not add a network boundary merely for architectural fashion.

## Repository identity

SourceLab stores a generated repository identifier and maps it to an allocated storage directory.

User-controlled organisation, project, and repository names remain metadata. They must not become raw filesystem paths.

Lore receives only validated, internally allocated repository locations.

## Error model

The integration should distinguish at least:

- repository not found;
- invalid repository state;
- invalid revision selector;
- invalid repository path;
- unsupported operation;
- incompatible integration version;
- repository locked or busy;
- integrity failure;
- storage failure;
- resource limit exceeded;
- transient service unavailable;
- internal Lore failure.

Errors returned to users must be safe and useful. Internal diagnostics should retain enough context for logs and traces without exposing secrets or physical storage paths.

## Compatibility

SourceLab and Lore integration versions must be checked during startup and health checks.

The system should:

- advertise supported integration versions;
- reject known-unsafe combinations;
- record the active Lore version in diagnostics and backups;
- test upgrades against representative repositories;
- document breaking changes.

## Integration tests

Tests must use real Lore repositories and cover:

- create and reopen;
- write or import representative content;
- list history;
- retrieve revisions;
- browse nested trees;
- read text and binary files;
- compare revisions;
- invalid selectors;
- invalid and traversal paths;
- malformed repository data;
- stable identifiers;
- concurrent read behaviour;
- process or service restart;
- cleanup after failed creation;
- backup and restore.

A mocked Lore interface may support SourceLab unit tests, but it is not evidence that the integration works.
