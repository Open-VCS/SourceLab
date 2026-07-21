# ADR-0004: Database Portability

## Status

Accepted

## Context

SourceLab targets SQLite, PostgreSQL, MySQL, and MariaDB. The architecture requires portable schema definitions.

## Decision

Use a single SeaORM migration crate with portable SeaQuery schema definitions:

1. **Primary target**: SQLite for native development and lightweight hosting
2. **Recommended for hosted**: PostgreSQL for multi-replica and high concurrency
3. **Supported alternatives**: MySQL for existing MySQL ecosystem installations
4. **MariaDB**: Only after its dedicated compatibility suite passes

### Portable Schema Rules

Prefer:
- Application-generated UUIDs or similarly portable identifiers
- UTC timestamps
- Explicit unique constraints and foreign keys
- Portable text, integer, boolean, binary, and timestamp columns
- Normalised relational data where backend JSON behaviour would diverge
- Explicit ordering for paginated queries
- Transactions around multi-step state changes

Avoid:
- PostgreSQL-only array, enum, range, or partial-index behaviour
- MySQL-specific unsigned semantics or implicit coercion
- SQLite's permissive type affinity
- Backend-generated identifiers with incompatible retrieval semantics
- Unbounded text comparisons with backend-dependent collations
- Raw SQL when SeaQuery can express the operation portably
- Assumptions that DDL migrations are transactional on every backend

### SQLite Requirements

- `PRAGMA foreign_keys = ON`
- WAL journal mode
- Busy timeout (5000ms)
- Bounded connection count
- Single active instance per database file
- Not supported for multi-replica deployments

### Migration Testing

Migrations must be tested from:
- An empty SQLite database
- An empty PostgreSQL database
- An empty MySQL database
- The previous supported schema version on each backend

## Consequences

### Positive
- Single codebase for all supported backends
- Clear testing requirements prevent untested claims
- Portable schema ensures consistency

### Negative
- Cannot use backend-specific optimizations without explicit branching
- Some operations may be less efficient on certain backends

### Mitigations
- Backend-specific branches are permitted inside the migration or database crate
- Every supported backend must be explicitly covered with tests

## References

- `Docs/ARCHITECTURE.md` - "Database portability"
- `Docs/TECHNICAL_OVERVIEW.md` - "Portable schema rules"
- `Docs/DEPLOYMENT.md` - "SQLite mode"
