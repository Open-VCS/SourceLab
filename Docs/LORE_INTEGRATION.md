# Lore Integration

## Goal

SourceLab uses Lore as its repository engine through a direct, typed integration inside the SourceLab process.

The target is not a network connection from SourceLab to a separately deployed Lore service.

## Preferred integration order

1. Link existing reusable Lore Rust crates directly into SourceLab.
2. Extract reusable repository and transport crates from `loreserver` and share them between `loreserver` and SourceLab.
3. Add a typed adapter over stable Lore library APIs.
4. Temporarily supervise a `loreserver` child process inside the SourceLab container only when direct integration cannot yet be completed.

The fourth option is transitional. It must not become the documented default and must not require a separate `lore-server` container.

## Required operations

The integration should expose typed operations for:

- create repository;
- open repository;
- validate repository;
- delete repository safely;
- list history;
- retrieve a revision;
- browse a tree;
- read a file;
- compare repository states;
- run integrity checks;
- expose supported Lore remote operations.

## Example boundary

```rust
pub trait LoreRepositoryService {
    async fn create_repository(
        &self,
        location: &RepositoryLocation,
    ) -> Result<RepositoryInfo, LoreIntegrationError>;

    async fn history(
        &self,
        repository: &RepositoryHandle,
        query: HistoryQuery,
    ) -> Result<HistoryPage, LoreIntegrationError>;

    async fn revision(
        &self,
        repository: &RepositoryHandle,
        selector: RevisionSelector,
    ) -> Result<Revision, LoreIntegrationError>;

    async fn tree(
        &self,
        repository: &RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<TreeListing, LoreIntegrationError>;

    async fn file(
        &self,
        repository: &RepositoryHandle,
        selector: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<FileContent, LoreIntegrationError>;

    async fn compare(
        &self,
        repository: &RepositoryHandle,
        base: RevisionSelector,
        head: RevisionSelector,
    ) -> Result<ChangeSet, LoreIntegrationError>;
}
```

The exact API should follow Lore’s real domain rather than forcing this sketch unchanged.

## Transport integration

Lore clients must connect to endpoints authenticated and authorised by SourceLab.

SourceLab owns:

- account authentication;
- tokens and keys;
- repository lookup;
- read and write permission checks;
- audit records;
- public endpoint configuration.

Lore owns:

- protocol semantics;
- repository validation;
- update application;
- repository integrity.

Where possible, expose Lore transport handlers as reusable Rust components called by the SourceLab process.

## Error model

Return typed errors for at least:

- repository not found;
- invalid repository state;
- invalid revision selector;
- invalid repository path;
- unsupported operation;
- repository busy or locked;
- integrity failure;
- storage failure;
- resource limit exceeded;
- incompatible Lore version;
- internal Lore failure.

Do not expose physical paths or sensitive internal diagnostics to users.

## Compatibility

SourceLab should record and report the active Lore integration version.

Startup and readiness checks should reject incompatible versions rather than failing during repository requests.

Backups should record both SourceLab and Lore versions.

## Testing

Integration tests must use real Lore repositories and cover:

- creation and reopening;
- representative repository changes;
- history and revision retrieval;
- nested tree browsing;
- text and binary file reads;
- comparisons;
- invalid selectors;
- traversal attempts;
- malformed repositories;
- concurrent reads;
- process restart;
- cleanup after failed creation;
- backup and restore.

Mocks are useful for SourceLab unit tests but do not prove the Lore integration works.
