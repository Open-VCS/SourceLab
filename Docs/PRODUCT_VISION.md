# SourceLab Product Vision

## Summary

SourceLab is a VCS-agnostic source-hosting and software-collaboration platform available as both a managed SaaS service and a self-hosted application.

Its defining feature is not simply support for several repository formats. SourceLab is designed so that Git is one provider rather than the assumption around which the entire product is built.

## Problem

Most modern source-hosting platforms are structurally Git platforms. Other version-control systems are either unsupported, treated as import formats, or forced through Git-shaped workflows.

That creates several limitations:

- New VCS projects must build their own hosting and collaboration tools.
- Teams cannot use a single platform across multiple VCS technologies.
- Web interfaces often expose Git-specific concepts as universal concepts.
- Alternative VCS designs are pressured to imitate Git merely to gain tooling support.

## Product proposition

SourceLab provides common development-platform features across multiple VCS providers while allowing provider-specific features to remain visible.

The platform should offer a familiar experience for:

- repository creation and administration;
- source browsing;
- revision history;
- branch, bookmark, channel, or equivalent reference views;
- change comparison and review;
- issues and project discussion;
- releases and downloadable artefacts;
- users, teams, organisations, and permissions;
- webhooks and automation.

## Product relationship

SourceLab may live in the same GitHub organisation as OpenVCS, but the products have separate responsibilities.

| Product | Responsibility |
|---|---|
| OpenVCS | Local, desktop interaction with supported VCS tools and repositories |
| SourceLab | Hosted and self-managed repository collaboration |
| Lore | A version-control system and one SourceLab provider |

No SourceLab component should require the OpenVCS desktop application.

## Target users

### Individual developers

Developers who want a lightweight self-hosted forge without being restricted to Git.

### Small teams

Teams that need repositories, issues, review workflows, releases, and access control in one service.

### VCS authors

Version-control projects that need a reusable hosting platform instead of building an entire web forge from scratch.

### Organisations

Companies that need self-managed repository hosting, central authentication, auditability, and control over storage location.

## Product principles

### VCS capability over false uniformity

SourceLab should expose a common experience where concepts genuinely overlap. It should not erase meaningful differences between providers.

### Self-hosting is a first-class product

The self-hosted edition must not be treated as a crippled export of the SaaS service. Installation, upgrades, backup, restore, and observability are core product features.

### The core remains provider-neutral

Core services should operate on SourceLab domain concepts and capability declarations rather than importing Git terminology into every layer.

### Sensible initial scope

The first useful release should be closer to an early Gitea-style forge than a complete GitLab replacement.

### Extensibility without uncontrolled plugins

Providers require stable contracts, compatibility tests, and explicit security boundaries. Extensibility should not mean arbitrary in-process code with unrestricted access.

## Initial product scope

The first public milestone should support:

- user accounts;
- organisations and teams;
- Git repository hosting;
- Lore repository hosting;
- repository creation and deletion;
- clone, fetch, and push endpoints;
- repository file browsing;
- revision history;
- revision and diff views;
- basic issues;
- provider capability display;
- Docker-based self-hosting;
- a simple hosted deployment path.

## Future scope

Potential later capabilities include:

- change requests across supported providers;
- inline code review;
- CI runners and pipelines;
- package and artefact registries;
- project boards;
- wikis;
- code search;
- mirroring and migration;
- enterprise identity and compliance controls;
- additional VCS providers.

## Positioning

A concise product description:

> SourceLab is a VCS-agnostic development platform for hosting, reviewing, and managing software projects, available as both a hosted service and a self-managed deployment.
