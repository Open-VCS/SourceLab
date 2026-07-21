# ADR-0001: Single Process Architecture

## Status

Accepted

## Context

SourceLab needs an operational model for development and deployment. The architecture docs specify one deployable application with one process in production.

## Decision

SourceLab runs as a single process containing:
- The compiled SvelteKit frontend assets
- The Actix Web API server
- Background job processing
- Lore transport endpoints
- SeaORM persistence layer
- Lore integration

There must not be separate `sourcelab-web`, `sourcelab-server`, or `lore-server` production services.

## Consequences

### Positive
- One application to install and upgrade
- One health and readiness surface
- One log and tracing stream
- No private network protocol between SourceLab and Lore
- Simpler self-hosting
- Easier coordination between metadata and repository operations
- Fewer failure modes

### Negative
- All components share the same failure domain
- Scaling requires vertical scaling or multiple identical instances
- A bug in one component can affect others

### Mitigations
- A process boundary should be introduced only if measured isolation, security, or scaling requirements justify it later
- Health checks expose component-level status for operational visibility

## References

- `Docs/ARCHITECTURE.md` - "Why one process"
- `Docs/TECHNICAL_OVERVIEW.md` - "Single application design"
