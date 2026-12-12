# ADR-0002: GORM Persistence Boundary

## Status

Accepted

## Context

VersionLab uses GORM to create and evolve its schema and `database/sql` for application queries. The persistence mechanism must stay confined to the database side of the application.

## Decision

Persistence is a bounded layer under `internal/store`:

1. **The store layer owns**: backend detection, connection configuration, GORM models, additive `AutoMigrate` schema creation, dialect handling, and schema diagnostics.

2. **Domain and API layers must not expose or accept**: GORM models, `gorm.DB`, backend-specific driver types, or dialect-specific query fragments.

3. **Explicit mapping is required**:

   ```text
   HTTP DTOs
       ↕
   Domain types and services
       ↕
   Persistence stores
       ↕
   GORM models and database
   ```

4. **HTTP handlers, permission policies, Lore integration, and frontend-facing API models** must not depend on GORM models or backend-specific database types.

5. A fresh installation builds its schema from the current GORM models. There is no historical migration chain to maintain; `AutoMigrate` is additive and safe to repeat.

## Consequences

### Positive

- Prevents GORM from becoming the domain model.
- Preserves the option to change persistence implementation.
- Clear ownership boundaries.
- Domain logic remains testable without a database.

### Negative

- Requires explicit mapping code between layers.
- Slightly more boilerplate for simple CRUD operations.

### Mitigations

- Keep mapping in the store layer.
- Accept mapping overhead for architectural clarity.

## References

- `Docs/TECHNICAL_OVERVIEW.md` — "Persistence architecture".
- `Docs/ARCHITECTURE.md` — "Persistence".
