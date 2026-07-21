# ADR-0002: SeaORM Persistence Boundary

## Status

Accepted

## Context

SourceLab uses SeaORM for database access. The architecture docs require that SeaORM remains confined to the persistence side of the application.

## Decision

SeaORM is the application persistence boundary with these rules:

1. **Database crate owns**: connection creation, entity definitions, repository implementations, transactions, migration invocation, backend detection, backend-specific operations, fixtures, and integration tests.

2. **Domain layer must not expose or accept**: `Model`, `ActiveModel`, `Entity`, `Relation`, or database-backend types.

3. **Explicit mapping required**:
   ```
   HTTP DTOs
       ↕
   Domain models and services
       ↕
   Persistence repositories
       ↕
   SeaORM entities and database
   ```

4. **Actix handlers, permission policies, Lore integration, and frontend-facing API models** must not depend on `Entity`, `Model`, `ActiveModel`, or backend-specific database types.

## Consequences

### Positive
- Prevents SeaORM from becoming the domain model
- Preserves option to change persistence implementation
- Clear ownership boundaries
- Domain logic remains testable without database

### Negative
- Requires explicit mapping code between layers
- Slightly more boilerplate for simple CRUD operations

### Mitigations
- Generate mapping code where possible
- Accept mapping overhead for architectural clarity

## References

- `Docs/ARCHITECTURE.md` - "Persistence boundary"
- `Docs/TECHNICAL_OVERVIEW.md` - "Persistence architecture"
