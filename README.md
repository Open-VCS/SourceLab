# SourceLab

> A hosted and self-managed collaboration platform for Lore repositories.

SourceLab is the web platform for hosting, browsing, reviewing, and managing projects that use Lore.

It provides the surrounding collaboration layer that a source-control system does not need to implement itself: accounts, organisations, permissions, repository pages, issues, reviews, releases, automation, and administration.

SourceLab is intended to support both:

- **SourceLab Cloud** — a managed hosted service;
- **SourceLab Self-Managed** — a deployment operated on the user's own infrastructure.

## Project goals

- Provide first-class hosting for Lore repositories.
- Preserve Lore's native terminology and behaviour.
- Offer a polished web interface for files, history, revisions, and changes.
- Support users, organisations, teams, projects, and repository permissions.
- Provide issues, change review, releases, webhooks, and automation over time.
- Make self-hosting, upgrades, backup, restore, and observability core product features.
- Keep repository-format logic inside Lore rather than duplicating it in SourceLab.

## Non-goals

The initial releases also do not need to implement a complete DevOps suite, package registry, broad project-management system, or enterprise compliance platform.

## Documentation

- [Product Vision](Docs/PRODUCT_VISION.md)
- [Technical Overview](Docs/TECHNICAL_OVERVIEW.md)
- [Architecture](Docs/ARCHITECTURE.md)
- [Lore Integration](Docs/LORE_INTEGRATION.md)
- [Deployment Model](Docs/DEPLOYMENT.md)
- [Initial Roadmap](Docs/ROADMAP.md)
- [Agent Implementation Prompt](AGENT_PROMPT.md)

## Repository location

```text
OpenVCS/SourceLab
```

The product name is **SourceLab**.

## Status

SourceLab is currently a documentation-only greenfield project. The first implementation milestone is a working vertical slice that can create and browse a real Lore repository through a local self-hosted deployment.
