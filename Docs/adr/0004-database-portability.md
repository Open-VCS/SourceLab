# ADR-0004: Database Portability

## Status

Accepted

## Context

VersionLab targets SQLite, PostgreSQL, MySQL, and MariaDB. The architecture requires schema creation that works on all four engines without maintaining separate schemas.

## Decision

Use one additive GORM schema path with portable schema definitions:

1. **Primary target**: SQLite for native development and lightweight hosting.
2. **Recommended for hosted**: PostgreSQL for multi-replica and high concurrency.
3. **Supported alternative**: MySQL for existing MySQL ecosystem installations.
4. **MariaDB**: only after its dedicated compatibility suite passes.

### Portable schema rules

Prefer:

- application-generated UUIDs or similarly portable identifiers;
- UTC timestamps;
- explicit unique constraints and foreign keys;
- portable text, integer, boolean, binary, and timestamp columns;
- normalised relational data where backend JSON behaviour would diverge;
- explicit ordering for paginated queries;
- transactions around multi-step state changes.

Avoid:

- PostgreSQL-only array, enum, range, or partial-index behaviour;
- MySQL-specific unsigned semantics or implicit coercion;
- SQLite's permissive type affinity;
- backend-generated identifiers with incompatible retrieval semantics;
- unbounded text comparisons with backend-dependent collations;
- assumptions that schema changes are transactional on every backend.

### SQLite requirements

- `PRAGMA foreign_keys = ON`;
- WAL journal mode;
- busy timeout;
- bounded connection count;
- single active instance per database file;
- not supported for multi-replica deployments.

### Schema testing

A fresh schema and representative metadata workflows must be tested against:

- SQLite;
- PostgreSQL;
- MySQL;
- each MariaDB release VersionLab claims to support.

## Consequences

### Positive

- Single codebase for all supported backends.
- Clear testing requirements prevent untested claims.
- Portable schema keeps behaviour consistent.

### Negative

- Cannot use backend-specific optimisations without explicit branching.
- Some operations may be less efficient on certain backends.

### Mitigations

- Backend-specific branches are permitted inside the database layer.
- Every supported backend must be explicitly covered with tests.

## References

- `Docs/ARCHITECTURE.md` — "Persistence".
- `Docs/TECHNICAL_OVERVIEW.md` — "Portable schema rules".
- `Docs/DEPLOYMENT.md` — "SQLite mode".
