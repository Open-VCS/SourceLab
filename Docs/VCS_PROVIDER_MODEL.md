# SourceLab VCS Provider Model

## Purpose

The provider model allows SourceLab to host and inspect repositories managed by different version-control systems.

A provider is responsible for translating between a specific VCS and SourceLab's neutral repository model.

## Design rules

1. Git is a provider, not the core model.
2. Providers declare capabilities explicitly.
3. Unsupported concepts remain unsupported rather than being simulated badly.
4. Provider-specific information is preserved through extension data.
5. Provider execution is isolated from the primary web process.
6. Every provider must pass a shared conformance test suite.

## Provider identity

Each provider exposes stable metadata.

```json
{
  "id": "git",
  "display_name": "Git",
  "version": "1.0.0",
  "api_version": "1",
  "repository_formats": ["sha1", "sha256"]
}
```

The Lore provider would use a different identifier and advertise Lore-specific format information.

## Capability model

Example capabilities:

```text
repository.create
repository.clone
repository.fetch
repository.push
repository.archive
repository.integrity_check

history.revisions
history.references
history.tags
history.annotations

tree.browse
tree.raw_file
tree.blame

diff.revision_to_revision
diff.working_change

review.change_request
review.merge
review.rebase
review.conflict_preview

transport.ssh
transport.https
```

Capabilities should be structured and versioned. A boolean is sufficient for simple features, while more complex capabilities may include limits or supported modes.

```json
{
  "review.merge": {
    "supported": true,
    "modes": ["merge", "squash", "rebase"]
  }
}
```

## Neutral data model

### Repository descriptor

```json
{
  "repository_id": "repo_01J...",
  "provider": "git",
  "default_reference": "main",
  "capabilities": {},
  "provider_extensions": {}
}
```

### Revision

```json
{
  "id": "provider-defined-stable-id",
  "short_id": "display-id",
  "authors": [],
  "message": "Change summary",
  "created_at": "2026-07-21T10:00:00Z",
  "parents": [],
  "provider_extensions": {}
}
```

The core does not require a revision identifier to be a Git object ID.

### Reference

```json
{
  "name": "main",
  "kind": "line_of_development",
  "target_revision": "...",
  "mutable": true,
  "provider_extensions": {}
}
```

The neutral `kind` field permits the UI to group similar concepts, while the provider may expose its exact native term.

## Provider interface sketch

The exact language-level API is undecided, but the conceptual contract resembles:

```rust
pub trait VcsProvider {
    fn descriptor(&self) -> ProviderDescriptor;

    async fn create_repository(
        &self,
        context: RepositoryContext,
        options: CreateRepositoryOptions,
    ) -> Result<RepositoryDescriptor, ProviderError>;

    async fn list_references(
        &self,
        context: RepositoryContext,
    ) -> Result<Vec<Reference>, ProviderError>;

    async fn get_revision(
        &self,
        context: RepositoryContext,
        revision: RevisionSelector,
    ) -> Result<Revision, ProviderError>;

    async fn read_tree(
        &self,
        context: RepositoryContext,
        revision: RevisionSelector,
        path: RepositoryPath,
    ) -> Result<TreeListing, ProviderError>;

    async fn compare(
        &self,
        context: RepositoryContext,
        base: RevisionSelector,
        head: RevisionSelector,
    ) -> Result<ChangeSet, ProviderError>;
}
```

Transport operations may use a separate interface because clone, fetch, and push often require streaming protocols rather than ordinary request-response calls.

## Execution model

Providers should run out of process once untrusted repository data or native VCS binaries are involved.

```text
SourceLab API
    │ provider RPC
    ▼
Provider Worker
    │
    ├── native library
    ├── VCS executable
    └── repository storage
```

Benefits:

- crashes do not terminate the main API;
- operating-system permissions can be restricted;
- CPU and memory limits can be applied;
- providers can use different dependencies;
- upgrades can be managed independently.

## Provider registration

An instance administrator enables installed providers. Organisations may further restrict which providers can be used.

A repository permanently records its provider identity. Migrating between providers is an explicit import/export operation, not a settings toggle.

## Conformance testing

Every provider should pass tests for the capabilities it declares.

Examples:

- create and reopen a repository;
- write and retrieve content;
- enumerate revisions;
- resolve references;
- compare revisions;
- reject invalid selectors;
- enforce path safety;
- handle malformed repository data;
- preserve stable identifiers;
- return typed unsupported-operation errors.

## Git provider

The Git provider is likely to be the first complete implementation because it provides a large compatibility target and makes SourceLab immediately useful.

It should not be allowed to define the core vocabulary or database schema.

## Lore provider

The Lore provider should expose Lore's native strengths rather than hiding them behind Git terminology. Where Lore supports concepts with no SourceLab equivalent, they should appear through provider extensions until a genuinely neutral core abstraction is justified.

## Future providers

Potential providers may include Mercurial, Fossil, or specialised systems. Centralised systems such as Perforce may require a different repository tenancy and workspace model, so support should depend on whether SourceLab can represent them honestly rather than merely adding a logo.
