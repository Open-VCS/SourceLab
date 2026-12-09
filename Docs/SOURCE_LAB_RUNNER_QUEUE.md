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

This version supports one active registration per repository/check context
and one exact selected branch per registration. The command and image remain
operator-configured on the runner: pipeline YAML, managed job logs, runner tags
and one-job-per-push delivery are not included. External status reporters and
repository webhooks continue to work independently.
