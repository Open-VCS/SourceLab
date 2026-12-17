# Repository overview traffic

SourceLab does not record repository overview traffic by default. An instance
operator can opt in for up to 128 specific repositories using their
**SourceLab repository UUIDs**, not their slugs or native Lore IDs. While
signed in and able to open a repository, its SourceLab UUID is the `id` field
in `/api/v1/repos/by-path/<owner>/<slug>`. For example:

~~~toml
[metrics]
overview_traffic_repositories = ["00000000-0000-4000-8000-000000000001"]
~~~

The equivalent environment override is
`SOURCELAB_OVERVIEW_TRAFFIC_REPOSITORIES` (comma-separated UUIDs). Empty
disables recording. Restart to apply. This option is independent of the
Prometheus listener. Use the same allowlist on every web replica sharing the
database and stop old replicas before changing that list across the deployment.
Running with different lists during an upgrade may prune each other's counts.

**Usage → Overview traffic** is visible only to current repository
administrators. Open the traffic page directly to avoid running a storage
measurement. It shows persisted daily counts over 14 UTC dates. An omitted
date means no counts were saved, not confirmed zero traffic. Read-only mode
pauses collection and pruning without exposing or modifying repository data.

Only the initial default Code overview's root-tree request is marked. The
marker adds no separate request and gives no access. A successful HTTP
response after the usual repository authorization can increment the count.
Folder navigation, live-tip polling, retries, unmarked tools and failed
reads do not count. A proxy that removes `X-SourceLab-Web-Overview`, or
serves a response without forwarding the request to SourceLab, can lead
to fewer recorded responses. Clients can repeat authorized reads; this
is not a count of distinct people, rendered page views or Lore clones.
The existing no-store repository response policy is unchanged.

The collector temporarily holds only repository UUID, UTC date and a count.
It never stores addresses, account/session identifiers, user agents, referrers
or individual request events. It batches increments once a minute, with
no extra database write or Lore operation for each browse. In-memory pending
counts are capped; a process restart or failed batch may lose one interval.
Failed batches are not replayed after an uncertain commit, so they cannot
double-count. Expired, removed and no-longer-selected repositories' rows
are pruned on a successful flush. Disabling the allowlist hides existing
counts immediately and the next successful cleanup removes them from the
live database. Historic backups follow their own retention policy.
