# VersionLab Product Vision

## Summary

VersionLab is a source-hosting and software-collaboration platform built specifically for Lore.

It is available as both a managed service and a self-hosted application. The same core product should power both deployment forms.

VersionLab does not attempt to hide Lore behind generic source-control terminology. Its purpose is to give Lore a first-class web home and collaboration workflow.

## Problem

Lore can provide repository storage, history, revisions, and remote source-control operations, but a complete team workflow needs more than the repository engine alone.

Teams also need:

- repository discovery and administration;
- browser-based source viewing;
- accounts, teams, access groups, and permissions;
- project discussion and issue tracking;
- change review and collaboration;
- releases and downloadable artefacts;
- webhooks, automation, auditability, backup, and operational tooling.

Building these concerns directly into Lore would unnecessarily couple the repository engine to a large web application. VersionLab supplies that platform layer while Lore remains responsible for source-control behaviour.

## Product proposition

VersionLab provides:

- hosted Lore repositories;
- repository creation and administration;
- source-tree and file browsing;
- history and revision views;
- revision comparison and change review;
- project issues and discussion;
- users, teams, access groups, and access control;
- releases and artefacts;
- webhooks and automation;
- supported self-hosting;
- a managed hosted service.

## Product relationship

| Product | Responsibility |
|---|---|
| Lore | Repository format, history, revisions, change operations, and remote source-control behaviour |
| VersionLab | Hosting, web experience, collaboration, identity, permissions, administration, and operations |
| OpenVCS | Optional local desktop client for working with Lore repositories |

VersionLab must not depend on the OpenVCS desktop application.

VersionLab should integrate with stable Lore libraries or Lore server APIs rather than reimplementing Lore internals.

## Target users

### Individual developers

Developers who want a hosted or private web home for their Lore projects.

### Small teams

Teams that need repositories, permissions, issues, reviews, and releases in one service.

### Self-hosters

Individuals and studios that want control over repository storage, backups, upgrades, and access policy.

### Hosted-service users

Teams that want the VersionLab experience without operating their own infrastructure.

## Product principles

### Lore is first-class

VersionLab should use Lore's real concepts and strengths rather than forcing them into an artificial compatibility model.

### Clear ownership boundaries

Lore owns repository behaviour. VersionLab owns hosting and collaboration. Shared contracts should remain explicit and versioned.

### Self-hosting is a first-class product

Installation, upgrades, backup, restore, configuration, and observability are product features rather than afterthoughts.

### One core product

The hosted and self-managed forms should share one core codebase. Operational services may differ, but collaboration fundamentals should not be artificially restricted.

### Build a useful forge before a broad platform

The first release should solve repository hosting and normal team collaboration well before adding a large automation or enterprise feature set.

## Initial product scope

The first useful milestone should support:

- local user accounts;
- teams and access groups;
- projects and Lore repositories;
- repository creation and deletion;
- supported Lore remote operations;
- repository tree and file browsing;
- history and revision views;
- revision comparison;
- repository visibility and permissions;
- basic issues and comments;
- native and Docker-based self-hosting;
- GORM-backed SQLite for easy development and lightweight single-node installations;
- PostgreSQL as the recommended hosted and multi-replica database;
- MySQL and verified MariaDB versions as supported deployment alternatives;
- backup and restore;
- a straightforward hosted deployment path.

## Future scope

Potential later capabilities include:

- change requests;
- inline review comments;
- protected lines of development or equivalent Lore policies;
- notifications and activity feeds;
- webhooks;
- release management;
- automation runners;
- artefact storage;
- project boards and milestones;
- source search and indexing;
- enterprise identity and compliance controls.

## Positioning

> VersionLab is the hosted and self-managed collaboration platform for Lore repositories.
