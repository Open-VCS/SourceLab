# SourceLab

SourceLab is a hosted and self-managed web platform for creating, hosting, browsing, and collaborating on Lore repositories.

SourceLab is designed as one deployable application. The frontend, web API, background jobs, Lore transport endpoints, and Lore repository integration are built and shipped together as one `sourcelab` application.

Docker is optional. Developers can run SourceLab natively with SQLite and no external database service.

## Supported runtime modes

### Native development

```text
SvelteKit development server
SourceLab Actix Web server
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
└── SQLite database file
```

This mode is intended for a single SourceLab instance serving an individual or small team.

### Hosted and larger deployments

```text
Docker Compose or native services
├── sourcelab
└── PostgreSQL
```

PostgreSQL is recommended for hosted deployments, larger installations, and any future multi-replica configuration.

A normal deployment must not require separate `sourcelab-web`, `sourcelab-server`, or `lore-server` services.

## Documentation

- [Product vision](Docs/PRODUCT_VISION.md)
- [Technical overview](Docs/TECHNICAL_OVERVIEW.md)
- [Architecture](Docs/ARCHITECTURE.md)
- [Lore integration](Docs/LORE_INTEGRATION.md)
- [Deployment and development](Docs/DEPLOYMENT.md)
- [Roadmap](Docs/ROADMAP.md)
- [Implementation prompt](AGENT_PROMPT.md)
