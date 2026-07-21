# SourceLab

SourceLab is a hosted and self-managed web platform for creating, hosting, browsing, and collaborating on Lore repositories.

SourceLab is designed as one deployable application. The frontend, web API, background jobs, Lore transport endpoints, and Lore repository integration are built and shipped together as one `sourcelab` application.

Docker is optional. Developers can run SourceLab natively with SQLite and no external database service.

## Database support

SourceLab uses **SeaORM** for application persistence.

Supported database families are:

- SQLite for native development and lightweight single-node hosting;
- PostgreSQL for hosted, larger, and multi-replica deployments;
- MySQL for installations that standardise on the MySQL ecosystem;
- MariaDB through the MySQL-compatible SeaORM driver, once the release has passed the MariaDB compatibility suite.

The selected backend is determined by `SOURCELAB_DATABASE_URL`. SourceLab domain code must not depend on a particular database dialect.

## Supported runtime modes

### Native development

```text
SvelteKit development server
SourceLab Actix Web server
SeaORM
SQLite database file
Local Lore repository storage
```

A root development script should start the frontend and backend together with one command:

```bash
./scripts/dev.sh
```

### Lightweight self-hosting

```text
sourcelab process or container
├── compiled web interface
├── Actix Web API
├── background jobs
├── Lore transport endpoints
├── embedded Lore integration
├── SeaORM persistence layer
└── SQLite database file
```

This mode is intended for a single SourceLab instance serving an individual or small team.

### Hosted and larger deployments

```text
Native services or Docker Compose
├── sourcelab
└── PostgreSQL, MySQL, or MariaDB
```

PostgreSQL is the recommended default for SourceLab Cloud, larger installations, and multi-replica operation.

A normal deployment must not require separate `sourcelab-web`, `sourcelab-server`, or `lore-server` services.

## Documentation

- [Product vision](Docs/PRODUCT_VISION.md)
- [Technical overview](Docs/TECHNICAL_OVERVIEW.md)
- [Architecture](Docs/ARCHITECTURE.md)
- [Lore integration](Docs/LORE_INTEGRATION.md)
- [Deployment and development](Docs/DEPLOYMENT.md)
- [Roadmap](Docs/ROADMAP.md)
- [Implementation prompt](AGENT_PROMPT.md)
