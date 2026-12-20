# SourceLab-owned CI jobs

A separate [SourceLab Runner](https://github.com/Open-VCS/sourcelab-runner)
requests jobs from the forge over outbound HTTPS. No webhook, incoming runner
port, Git connection, or local branch observer on the runner is required.

1. In **Repository settings → Revision status → SourceLab runners**, select a
   Lore branch and a check context, choose an expiry, and register the runner.
   The token is shown once. Save it in a mode-0600 file.
2. Give the runner a separate read-only native Lore token for this repository.
   Configure the SourceLab and native repository IDs shown on registration,
   the HTTPS forge origin, the `lores://` repository URL and the local build
   settings from the runner's README. Set `trigger = "server_jobs"` and
   `runner_token_file`. Use a new runner state directory when switching modes.
3. Start the standalone runner. SourceLab queues the initial verified pin and
   then checks the branch on the server roughly once a minute, with a quiet
   retry on errors. Multiple pushes between observations can coalesce into a
   single exact tip. This does not backfill branch history.
4. The runner claims one exact revision, verifies the stock Lore checkout,
   and reports that job's result. Use the normal revision status UI and
   required checks. Build logs and optional outputs stay on the runner host.

The forge owns the durable queue and result. A lease expires after 90 seconds
without a heartbeat; a subsequent claim retries an abandoned assignment with
a new lease. Stale leases cannot report results for reclaimed jobs. After three
expired assignments a subsequent claim cancels the job. A duplicate identical
finish after a lost HTTP response is harmless. Revocation immediately stops
new claims and rejects in-flight results; local build cancellation follows the
next heartbeat. A token has no browse, write, native or external status API
access. Repo authorization and active ownership are rechecked on every
assignment and result.

This version supports one active registration per repository/check context and
one selected Lore branch per registration. SourceLab Runner normally uses an
operator-configured command and digest-pinned image. On a compatible runner,
you can instead opt in to its repository YAML mode; the operator still owns the
image, limits and isolation. Runner tags and one-job-per-push delivery are not
included. External status reporters and repository webhooks continue to work
independently.

### Pause new job assignments for maintenance

Under **Administration → Settings → CI/CD policies → Runner dispatch**, turn off **Allow runners
to claim new CI work**. This live policy applies to SourceLab-managed pipelines
on repository, Team and instance runners and to managed revision checks. New
jobs can still queue. A claim that already passed the admission check can
complete as usual; pausing does not revoke a lease, block checkout for a live
lease, or prevent cancellation. Re-enable dispatch to let runners pick up
queued work again. External CI, status reports and native Lore are unaffected.

Repository **Pipelines** and the instance **Background jobs** CI queues
show the pause when active. Queued items stay queued and creation times
remain visible; refresh either page to see a changed policy.

The default is enabled. Set `[ci] runner_claims_enabled` in `sourcelab.toml` or
use `SOURCELAB_CI_RUNNER_CLAIMS_ENABLED` to pin the setting at deployment.

### Build exact pull-request pins (optional)

When registering a runner select **Include pull requests targeting this branch**.
The forge checks open pull requests within the same repository in addition to
the selected branch. It verifies the stored source pin against official Lore,
then queues the exact source branch ID and revision. A later native push
does not move this job; update the pull request source to request a new pin.
This is a source-revision check, not a simulated merge result. The scope does
not include forks, external repositories, or historical tip backfill. At most
one unbuilt pull pin is checked per observation for the registration; stale or
unreachable pins do not advance a pull request or use a newer revision instead.

Opt in only on a dedicated runner allowed to execute repository contributors'
code, including draft PRs. An existing registration remains branch-only
unless replaced. A PR result uses the normal exact-revision check context
and can satisfy that named required check under existing pull settings.

### Manage a queued job

In **SourceLab runners**, select **View jobs** next to a registration to view the
latest 30 retained entries. If a running job loses its lease, refreshing shows
it as queued again under the same registration. The assignment count is kept
and increases when the job is reclaimed. A repository administrator can cancel
a queued or running job. The existing lease immediately stops accepting results, and a
connected runner stops the build at its next heartbeat. Retry a finished job to
queue the same branch and exact revision under a fresh run ID, resetting its
check to pending. The replacement occupies the previous run's history slot;
this view is not an indefinite audit of all attempts. Use **Refresh jobs** to
see updated results. Run controls do not change the contents of Lore branches.

On the repository’s **Pipelines** page, **Retry pipeline** queues a fresh run
from a failed or cancelled manual pipeline. It keeps the original result and
reuses its exact Lore branch, revision, executor and tags. The original pin
must still be verifiable on the active branch. The retry uses current runner
grants and CI/CD variable policy, not the previous run’s credentials or
variable values. An already queued or running retry from the same entry is
reused. Normal pipeline history retention still applies.

### Cap simultaneous jobs

Under **Repository Settings → Runners → CI concurrency**, a repository
administrator can set a limit of 1–64 simultaneously active job leases, or
0 for no additional repository-wide limit. The same limit covers legacy
branch checks, project pool runners, shared serial pipelines, and individual
parallel pipeline jobs. A full repository leaves other work queued; it does
not revoke existing leases. Lowering the cap waits for active jobs to finish,
be cancelled, or expire. The cap governs admission, not runner CPU or RAM.

Settings saves compare the displayed limit with the current value. If another
administrator changes it first, your draft stays visible, and the saved limit
continues to govern new claims. Select **Discard edit and reload current limit**
to review the current value before editing again. API clients can include
`expected_max_active` in a PUT to `/api/v1/repos/{repo_id}/ci-concurrency`:
a mismatch returns HTTP 409 with no change. It compares the value, not edit
history. An expected value of 0 means unlimited; omitting the field retains
the original unconditional update behaviour.


### Require approval for an individual deployment job

Use `requires_approval: true` on a job in a version 2 repository pipeline.
For example, this plan runs its ordinary checks first and holds Deploy for a
separate decision:

```yaml
version: 2
stages: [verify, deploy]
jobs:
  - name: Verify
    stage: verify
    steps: [[./scripts/test]]
  - name: Deploy
    stage: deploy
    requires_approval: true
    steps: [[./scripts/deploy]]
```

On **Pipelines**, select the current protected Lore branch revision, choose
**Preview pipeline plan**, select **Run jobs in parallel**, and queue it.
Use a compatible repository-scoped Linux Docker runner. For **View jobs**,
another active repository administrator can approve or revoke the individual
job. Approval permits one attempt of the exact revision and pipeline; a decision
expires after five minutes. The person who queued the pipeline cannot approve
their own jobs. Dependencies still have to pass. Only pending or running
decisions can be revoked; a workload that already took an external action
cannot be undone by revocation.

When the revision or branch protection changes, new checkout, heartbeat and
completion requests for the old pin are denied. A running container stops at
its next rejected heartbeat. Newly opened native checkout connections recheck
the live lease and approval; SourceLab cannot interrupt a native session
already admitted by Lore. A new attempt requires a fresh decision. To rerun a
finished approval-aware pipeline, preview the current protected pin and queue
a new run.

Approval-aware runs are manual only. Scheduled, legacy serial and unapproved
named paths reject gated plans rather than stripping the requirement.
SourceLab does not queue or assign these runs while the repository has any
[managed CI/CD variables](CI_VARIABLES.md), even when the gated job does not
reference them. It rechecks this policy at checkout and heartbeat. Managed log
and artifact upload is not available for these runs; local Runner logs remain subject
to its normal retention. This is an approval gate for a job, not a managed
external deployment environment or an issuer of deployment credentials.
For a narrow freeze control, [name an existing gated job on one protected
branch](CI_DEPLOYMENT_TARGETS.md).

### Optional managed output

On a compatible standalone runner set `publish_logs = true` and/or
`publish_artifacts = true`. Both are off by default. Artifacts require optional
local archive collection on the runner. Upgrade SourceLab before switching
these options on. SourceLab advertises output support in the leased assignment.
It accepts only the exact registered job's active lease, then shows output to
repository administrators under **View jobs** after the result is final.
Publishing cannot replace existing output from that lease or change job status.

The forge accepts up to 64 KiB of plain-text log tail and a 4 MiB downloaded
archive per run, with a 32 MiB repository-wide output budget and seven-day
retention (or earlier when the run is removed or retried). It limits transfer
concurrency and uses read/write deadlines. The browser never runs or previews
an archive and can only view the log as plain text. Treat both as untrusted
build output that may contain sensitive material. Failure to transfer an
optional output does not alter the build result or remove local output.

**Run jobs in parallel** is an explicit opt-in for version 2 definitions and
compatible repository-scoped shared Docker runners. Separate runner
registrations can claim independent jobs from the same stage concurrently. All
earlier stages and named dependencies must pass; failed prerequisites skip
dependent jobs. Each job uses a fresh pinned checkout. Shared files, automatic
artifact passing, other executor types and team/instance-wide workers are not
part of this job protocol. Unselected pipelines retain their existing serial
execution behavior.

Repository administrators can expand **View jobs** to inspect per-job
states and attempt counts. **View dependency graph** groups jobs by stage.
Select a job to see what must pass before it can run and which jobs depend
on it. This includes earlier stage barriers as well as named `needs`.
Compatible shared Docker runners can opt in to
`publish_logs` and `publish_artifacts` for finished isolated jobs. Jobs with
managed CI variables do not publish output through this protocol. Existing
revision-check upload limits apply: 64 KiB text logs, 4 MiB opaque artifact
archives, 32 MiB combined active output per repository, and seven days of
retention. Output from an expired, cancelled, or superseded lease is not
published to the view. On a compatible runner, `publish_live_logs = true`
together with `publish_logs = true` adds a periodically refreshed plain-text
tail while the job executes. It is off by default and is not retained after
a job stops. Configuring a repository CI/CD variable while a job is running
makes its live log unreadable immediately; **View live log** disappears on
the next job-status refresh. This does not remove retained output from
completed jobs that ran without managed variables.

**Preview pipeline plan** on the Pipelines page checks the repository’s
`.sourcelab-ci.yml` at the selected exact Lore revision. It shows the stages,
jobs, dependencies and step counts without showing step arguments or running
anything. This check applies to repository YAML mode; it does not verify
operator-configured commands or guarantee runner availability.

### Schedule recurring runs

A repository administrator can use **Pipelines → Scheduled pipeline** to
save one schedule per managed Lore repository. Select an active protected
native branch and an interval from 15 minutes to seven days. The first
run is due after one interval. Each occurrence verifies the branch is still
protected and queues its exact current revision using an eligible existing
runner; it does not track a moving tip during checkout. Schedule creation,
removal and evaluations are audited as the same repository administrator.
Losing repository administration or branch protection prevents new runs.
The same configuration can be managed at
`/api/v1/repos/{repo_id}/ci-pipeline-schedule`.

After downtime a schedule coalesces missed occurrences rather than
backfilling every interval. An outstanding scheduled run also absorbs the
next occurrence. The current schedule is independent of queued or completed
runs: pausing or removing it stops future scheduling, but does not cancel
them. Use **Pause schedule** to keep the branch, interval, execution mode,
owner, and latest result. **Resume schedule** starts a new interval without
backfilling missed runs. An administrator can send `{"paused": true}` or
`{"paused": false}` with `PATCH` to the same schedule endpoint; editing a
schedule does not implicitly resume it. If the owner is no longer a repository
administrator, an active administrator must explicitly save the schedule
before resuming it.

Read-only mode and the instance pause for new runner assignments both defer
scheduling independently of this per-repository setting. The schedule panel
shows each applicable pause and hides the next run time until both are lifted.
Resuming a repository schedule does not lift the instance pause. In the
schedule API, `paused` is the repository setting and the read-only
`instance_paused` field reflects live instance policy. `next_at` remains the
saved scheduling cursor, not an expected run time while either pause applies.
Schedules use the existing serial pipeline path by default.

| Pipeline | Schedule settings |
| --- | --- |
| Trusted command without a plan, version 1 or ordinary serial version 2 | Leave both options off. |
| Parallel version 2 | Select **Run scheduled jobs in parallel**. |
| [Version 3 with job caches](#reuse-a-job-cache) | Select **Run scheduled jobs in parallel** and **Use version 3 job caches**. |
| Deployment approval required | Queue manually for independent approval. |

Parallel jobs require a repository-scoped shared Linux Docker runner.
For a cached schedule, enable `pipeline_cache` on the runner and do not
configure managed CI/CD variables. SourceLab checks the protected tip
again after reading the plan and checks variable policy when queueing.
An incompatible revision skips that occurrence with an explanation under
**Last attempt**. It never falls back to another mode or cancels a previous
run. Version 3 is never scheduled as a serial command.

In the schedule API, use `"parallel": true, "cache": true` for version 3.
Existing schedules remain uncached after upgrade. Omitting `cache` on an
interval edit preserves a saved choice for the same branch. Set `cache`
to `false` to switch back to version 2. Turning off parallel mode clears
cache access; changing branches requires a fresh cache opt-in.

### Example: check SourceLab itself

For a trial against a disposable SourceLab mirror, add this
`.sourcelab-ci.yml` at the root of that Lore repository:

```yaml
version: 1
steps:
  - [go, vet, ./...]
  - [go, test, ./...]
  - [go, build, ./...]
  - [/bin/sh, -ec, "mkdir -p /work/.npm-cache && cp -R /opt/npm-cache/. /work/.npm-cache/"]
  - [npm, --prefix, apps/web, ci, --offline, --no-audit, --no-fund]
  - [npm, --prefix, apps/web, run, lint]
  - [npm, --prefix, apps/web, run, check]
  - [npm, --prefix, apps/web, test]
  - [npm, --prefix, apps/web, run, build]
```

Use a digest-pinned **operator-built Linux image**, not a mutable tag. It must
provide `/bin/sh`, `cp`, Go **1.27.5**, Node **24**, npm, and offline dependency
caches for this exact `go.sum` and `apps/web/package-lock.json` (including
platform-specific packages such as esbuild). Prepare the caches without
credentials in the final image. Set `GOTOOLCHAIN=local` and `GOPROXY=off` in
the image; point `GOMODCACHE` to the baked modules and `GOCACHE` and
`npm_config_cache` to writable directories within the job's `/work`, with
`npm_config_cache=/work/.npm-cache`. Store the npm cache at `/opt/npm-cache`
in the image so the explicit copy step prepares it before `npm ci --offline`. Choose a work/memory budget large enough for modules, Node
dependencies and the frontend build. Enable `repository_pipeline` in the
runner and remove its local `command`.

Register a `ci/build` check on the target branch, enable pull-request pins on
that registration, and add `ci/build` under the repository's required revision
checks. This example runs the core SourceLab build/test group, not the separate
browser, databases, or native binary integrations in GitHub CI. It is an
operator setup example, not a published image or a production rollout.

### Optional S3 artifact storage

Output stays in SourceLab's database unless an instance operator configures
`[ci_artifacts]`. S3 applies only to **new artifacts from named parallel CI
jobs**. Logs, legacy CI outputs, and previously uploaded artifacts keep their
existing storage and behavior. The runner does not get bucket credentials or
upload/download URLs.

Set `s3_bucket`, `s3_region`, and a dedicated `s3_prefix`; optionally set
`s3_endpoint` to a trusted HTTPS origin and `s3_path_style = true` for providers
that need it. Mount credentials through `s3_access_key_file` and
`s3_secret_key_file`. Deployment environments can set
`SOURCELAB_CI_ARTIFACT_S3_BUCKET`, `SOURCELAB_CI_ARTIFACT_S3_PREFIX`,
`SOURCELAB_CI_ARTIFACT_S3_REGION`, `SOURCELAB_CI_ARTIFACT_S3_ENDPOINT`,
`SOURCELAB_CI_ARTIFACT_S3_PATH_STYLE`, `SOURCELAB_CI_ARTIFACT_S3_ACCESS_KEY`,
`SOURCELAB_CI_ARTIFACT_S3_SECRET_KEY` and an optional
`SOURCELAB_CI_ARTIFACT_S3_SESSION_TOKEN`. Mount secret files instead of
using inline credentials when possible. Restart SourceLab to apply settings.

Provision a private bucket or isolated prefix with permissions to put, head,
get, and delete objects only under that prefix. Do not nest it inside the
package-storage prefix or share it between installations. The endpoint must
support conditional immutable writes and S3 SHA-256 checksums. SourceLab checks
sizes and SHA-256 before downloads and never serves an artifact while its job
is running. The same 4 MiB regular artifact cap, shared 32 MiB repository
output budget and seven-day download expiration apply. The retryable reaper
only deletes objects tracked by this database after their output expires or
is retired. Keep the namespace configured until all cleanup receipts drain;
rotating credentials does not change the namespace.

These are short-lived CI outputs, not package or release storage. SourceLab
database and full instance backups contain their metadata, not the external
object contents. If the artifacts must survive disaster recovery until their
normal expiration, protect the bucket alongside the database with the
provider's backup controls. To restore the database against that namespace,
stop the original deployment first; never run two databases against the same
prefix. Starting an independent copy with a different prefix while restored
receipts remain is not supported. No S3-compatible vendor should be
assumed compatible solely because it offers the S3 API.

### Reuse a job cache

Repository admins can preview and queue a version 3 plan in parallel mode
with a compatible repository-scoped shared Docker runner. In the Runner
configuration enable `repository_pipeline = true` and `pipeline_cache = true`.
For a manual run, select **Preview pipeline plan**, enable **Run jobs in parallel**,
then select **Run pipeline**. If the pinned plan uses version 3, SourceLab rejects
serial or non-cache submissions without queuing a run. The API equivalent is
`"parallel": true, "cache": true`. Retrying does not change the original mode.
Pending serial runs admitted by an older server are rechecked before a new
claim; if a run needs caches, cancel it and queue it in the correct mode.

Do not configure managed CI/CD variables or managed job output on these runs.
Deployment approval remains a separate version 2 mode. One worker can
accept both kinds of run, but a single run cannot combine them.
The version 3 plan requires one or more explicit literal `cache_key` fields:

```yaml
version: 3
stages: [build]
jobs:
  - name: Compile
    stage: build
    cache_key: toolchain-v1
    steps: [[./scripts/build-using-cache]]
```

**View jobs** and **View dependency graph** show **Cache enabled** only on
jobs that opted in at the queued revision. This indicates configuration,
not a cache hit. Neither view shows the cache key or its digest.

Use the directory named by `SOURCELAB_CACHE_DIR` for small reusable build data.
The runner checks out a fresh exact source revision even when the cache hits.
After a successful build it can publish up to 1 MiB of cache archive data.
A miss, unavailable transfer, or oversized cache does not make an otherwise
successful build fail. Do not write credentials or private logs there.

Entries are separate by repository, exact native branch ID, protected vs
unprotected branch state, job name, cache key, runner architecture, and pinned
build image. The first successful upload is immutable for 24 hours. Use a new
key when you need to invalidate an entry; each repository can retain eight
entries. Cache scope is rechecked against the current native pin and lease.
Eligible manual and scheduled jobs share the same cache when all these
fields match. Schedules only use the protected namespace. Older runners
and serial jobs do not participate.
