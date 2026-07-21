# SourceLab

> A VCS-agnostic software collaboration platform for hosting, reviewing, and managing source repositories.

SourceLab is a hosted and self-managed development platform intended to support multiple version-control systems through a common provider architecture. Git and Lore are the initial targets, with room for additional systems where their concepts can be represented cleanly.

SourceLab belongs under the OpenVCS GitHub organisation, but remains a separate product:

- **OpenVCS** — a VCS-agnostic desktop client.
- **SourceLab** — a VCS-agnostic web hosting and collaboration platform.
- **Lore** — a version-control system supported by both products.

## Project goals

- Host repositories from more than one VCS.
- Provide a consistent web experience without pretending every VCS behaves identically.
- Support both self-hosted installations and a managed SaaS service.
- Keep VCS-specific logic isolated behind provider interfaces.
- Offer modern collaboration features such as issues, change review, releases, automation, and access control.
- Avoid making Git-specific assumptions part of the core domain model.

## Non-goals

The first releases are not intended to reproduce every GitLab feature. In particular, the project should not begin with a full CI/CD platform, package registry, enterprise compliance suite, or project-management system.

## Documentation

- [Product Vision](PRODUCT_VISION.md)
- [Technical Overview](TECHNICAL_OVERVIEW.md)
- [Architecture](ARCHITECTURE.md)
- [VCS Provider Model](VCS_PROVIDER_MODEL.md)
- [Deployment Model](DEPLOYMENT.md)
- [Initial Roadmap](ROADMAP.md)

## Proposed repository location

```text
OpenVCS/SourceLab
```

The application and documentation should use the product name **SourceLab**, not **OpenVCS SourceLab**.

## Status

SourceLab is currently a project concept and architectural proposal. Interfaces, implementation language, storage layout, and deployment details remain subject to change until an initial prototype validates the design.
