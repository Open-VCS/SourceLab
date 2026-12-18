# Freeze a named deployment target

In **Repository → Settings → Deployment targets**, a repository administrator
can name one existing approval-required job on an active protected Lore branch.
For example, bind **Staging** to **DeployStaging** on the protected **main**
branch. SourceLab verifies the exact current branch revision and checks that the
job already sets `requires_approval: true` in a version 2 plan. The binding
continues to follow that exact branch ID and job name; job names are case
sensitive. A job renamed in a later plan is not bound to the earlier target.

Use the existing manually queued, parallel
[approval-aware pipeline](SOURCE_LAB_RUNNER_QUEUE.md#require-approval-for-an-individual-deployment-job)
with a compatible shared Linux Docker repository runner. In **Pipelines →
View jobs**, the bound job shows the deployment target and freeze state. A
different current repository administrator still needs to approve the exact
revision and job. A target does not provide a shortcut around that approval.

- **Freeze** blocks new approvals, worker claims, and fresh checkout
  authorization for this exact job. An active compatible runner stops at its
  next rejected heartbeat. Previously admitted native Lore sessions are not
  disconnected, and SourceLab cannot undo external changes already made.
- **Unfreeze** never restores an earlier approval or checkout lease. Wait for
  a previous attempt’s lease to end if one was active, then independently
  approve the current protected revision again.
- Creating a target also requires fresh approval for any matching attempt
  previously approved without a target. Existing decisions on unrelated jobs,
  branches and repositories are not affected.

A target controls only the bound, approval-required job. It does not police
ordinary pipeline scripts, create or fetch deployment credentials, or add
deployment support for other executors. Scheduled, legacy serial, variable,
cache and managed-output restrictions still apply to approval-aware runs.

The API is `/api/v1/repos/{repo_id}/ci-deployment-targets`. Freeze changes are
audited and use the displayed policy generation to reject a stale change.
Configuration survives restarts and database backup/restore. Upgrade all
SourceLab server processes before configuring targets; older processes do not
enforce target freezes.
