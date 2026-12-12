# VersionLab operational logs

The default is human-readable text. To select JSON for VersionLab-owned
operational events, set:

```toml
[logging]
format = "json"
```

This is available under **Server settings → Logging** and applies when
saved. To change TOML on disk, reload VersionLab configuration with `SIGHUP`.
The environment override `VERSIONLAB_LOG_FORMAT` accepts `text` or `json`
and takes precedence; change the process environment through your normal
deployment configuration.

The JSON records are emitted as individual lines to standard error. They
have `time`, `level`, `msg`, and a stable `event` name:

| Event | Additional fields | Meaning |
| --- | --- | --- |
| `lore.ready` | `transport`: `tls` or `plaintext` | The supervisor confirmed the native Lore child was ready. This is not the current health of every service. |
| `lore.start_failed` | `reason` | The supervisor could not start or complete readiness for Lore. A normal startup cancellation does not count as failure. |
| `service.stopped` | `outcome`: `clean` or `failed`; `reason` if failed | An active VersionLab service finished shutting down. |
| `backup.finished` | `kind`: `scheduled_database` or `independent_database`; `outcome`: `verified` or `error`; `reason` on error | An online scheduled backup was verified or reported an error. A backup that is not due produces no record. An error can include a failure after an archive was verified, such as retention or status persistence; check Server settings → Backups. |
| `mirror.run_failed` | `reason` | A mirror run reported a bounded reason such as `git_tls_failed`, `network_policy_blocked`, or `sync_failed`. Check the repository's Mirrors settings for individual job status. |
| `worker.state_unavailable` | `component`: `mirror` or `webhook` | The worker could not access its persistent state. |

Where the operation exposes a recognizable error, `reason` is a safe
classification, such as `timeout`, `permission_denied`, or
`required_file_unavailable`. Other errors report `operation_failed`. These
events contain no URLs, paths, identifiers, credentials, or raw error text.

This option does not transform the entire process stream into JSON. Output
from the unchanged Lore child, third-party libraries, general diagnostics,
and operator commands (including manual/offline backups) keeps its existing
format. Separate or filter JSON records by their VersionLab `event` field in
a log collector. Command output, exit codes, and HTTP readiness responses
are unchanged. Under the default text mode, some daemon event messages have
new wording and omit previously printed endpoint, job, and error details.

## Readiness during startup and shutdown

Use `/health` for HTTP liveness and `/ready` to decide whether to route
applications to VersionLab. In the production server, readiness requires the
database, completed startup and a successful live probe of the native Lore
child. A check in progress reports 503 if the server starts shutting down
or the child stops being ready before that check completes. This does not
drain traffic or provide a maintenance or backup lock.
