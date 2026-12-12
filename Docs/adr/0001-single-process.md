# ADR-0001: Single Application with a Supervised Lore Process

## Status

Accepted

## Context

VersionLab needs an operational model for development and deployment. It is one product with one web surface, one set of application permissions, and one repository authority. Lore ships as an official executable that VersionLab must not modify.

## Decision

VersionLab ships as one deployable application:

- one Go process built from `./cmd/versionlab`;
- compiled SvelteKit assets served by that process;
- application APIs, authentication, permissions, and persistence in the same process;
- the official, unmodified `loreserver` supervised as a child process;
- the official `lore` CLI used only for operations without a suitable RPC.

There must not be separate `versionlab-web`, `versionlab-server`, or `lore-server` production services.

VersionLab starts its authentication and key endpoints before launching Lore. Lore's gRPC and QUIC listeners are published by the supervised child on their own ports. Unexpected child termination makes the deployment unavailable rather than allowing an unauthenticated fallback.

## Consequences

### Positive

- One application to install and upgrade.
- One health and readiness surface.
- One log and lifecycle owner.
- No VersionLab fork or linked Lore library to maintain.
- VersionLab stays on the official Lore release and its supported APIs.
- Simpler self-hosting.

### Negative

- All components share the same failure domain.
- The Lore child adds one process to supervise.
- Native transport availability depends on the child process.

### Mitigations

- Readiness reports database and Lore components separately.
- The child is stopped with a bounded grace period during shutdown.
- A process boundary beyond the official `loreserver` child should be introduced only if measured isolation, security, or scaling requirements justify it later.

## References

- `Docs/ARCHITECTURE.md` — ownership, startup, and release gate.
- `Docs/LORE_INTEGRATION.md` — supervised process and authorization flow.
- `Docs/TECHNICAL_OVERVIEW.md` — "Single application design".
