# Runner scopes and leased checkout

The repository pool remains compatible with existing workers. The shared
worker protocol uses a different credential. A runner registration is not a
repository read credential and cannot select a checkout URL.

The registry lists unexpired, non-revoked registrations. **Registration
blocked** means the original authorisation no longer matches the current
scope. A current administrator can still revoke that registration and create
a replacement. This is not a runner heartbeat or a guarantee that a job will
be assigned: repository consent, tags and dispatch policy are checked separately.

| Scope | Who registers | What may be assigned |
| --- | --- | --- |
| Repository | Active repository administrator | The one native repository identity on the registration |
| Team | Current, unsuspended Team owner | Same-Team repositories with a live team assignment and an explicit opt-in to that team |
| Instance | Current, unsuspended instance administrator | Repositories whose administrators explicitly enabled instance runners |

A team registration remembers the issuing membership ID. Team assignment
epochs survive edits that retain the same assignment, but unlinking and
relinking creates a new epoch. An opt-in is bound to the exact native
repository, lifecycle generation and, for a team, assignment epoch. Removing
and recreating an opt-in also generates a new grant ID. An old attempt never
inherits the new grant.

## Scheduling and credentials

The forge checks the queued repository administrator, runner scope, repository
consent, and capability before claiming a job. A worker must have every tag
requested by a run; untagged work requires its separate opt-in. Tags never
substitute for actual platform or executor capability, repository authority,
or an eligible isolation policy. The initial queue runs one manually requested
pipeline at one exact Lore pin. Tags select the worker for that run, not
individual parallel jobs.

The repository **Pipelines** page shows retained manual runs in batches of
30. Use **Older pipelines** and **Newer pipelines** to move between batches.
New runs do not shift the older-page boundary. The newest page refreshes
automatically while a run is queued or running. Historical pages can be
refreshed manually; the existing retention limit still applies.

For API clients, `GET /api/v1/repos/{repo_id}/ci-pipelines` returns the
latest 30 as an array. Use `GET /api/v1/repos/{repo_id}/ci-pipeline-history`
for a page with an `items` array and an optional `next_before` cursor.
Pass that cursor as `before` to retrieve the next older page. These reads
require repository administration access and do not change runner behaviour.

Machine requests use HTTPS and the dedicated `sl_shared_runner_` bearer
credential. The worker may claim or submit an action for an exact job ID and
lease; it cannot choose a repository. A successful claim contains immutable
repository, native, branch and revision identifiers but no native token. Just
before checking out, the worker uses the `checkout` action to obtain a
short-lived read-only Lore token for its current lease. The path returned by
the forge is relative to the native origin pinned by the operator in the
worker's configuration. Responses containing credentials must not be cached.

The forge rechecks the live lease and scope before minting and during native
token exchange. It does not claim to kill open native sessions or override
stock Lore's already validated native token lifetime. Lease and grant
identity are also checked for heartbeat and completion. A later lease receives
a different ID, even if it retries the same original source pin.

The worker verifies the checkout with stock Lore, uses the pipeline YAML at
that exact revision and never passes its native credentials to build jobs.
Pooled jobs deliberately do not set required status checks or publish managed
output in this protocol version.

## Verification boundaries

An implementation must prove every scope and cross-repo denial, membership
and consent changes, exact pins, reassignment, and tags that include the
entire requested set. Test both current and legacy runners. A native
checkout fixture is not a real container execution test, and a generated
Kubernetes manifest does not prove cluster isolation. Offer only executors
that were actually verified, and keep the native Lore release unmodified.
