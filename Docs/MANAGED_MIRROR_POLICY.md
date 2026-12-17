# Pausing managed repository mirroring

Use **Administration → Server settings → Mirroring → Allow managed repository mirroring**
to pause and resume SourceLab-managed Git and Lore mirroring in both directions.
The default is enabled. The persistent setting is `mirroring.enabled`. A
deployment can override it with `SOURCELAB_MANAGED_MIRRORS_ENABLED`.

While paused, SourceLab does not claim scheduled jobs, accept new mirror
destinations or mappings, re-enable mappings, or accept manual sync requests.
Repository admins can inspect records, disable individual schedules, and
remove mappings and unused destinations. Admins can still edit instance
configuration. Existing credentials, schedules, pending jobs and history
are not removed by the instance toggle. Resuming the instance policy will
process due jobs that remain enabled, without requiring a restart.

Already admitted operations, including remote writes, cannot be recalled.
An active worker rechecks the policy before opening a destination, reading or
publishing a snapshot, and creating or settling a resolution review. If a
pause stops an active lease, the worker preserves its scheduling and recovery
state for when it is allowed to resume. Ordinary native Lore operations,
external mirroring systems, and manual work on existing pull requests remain
independent.

## Pausing one Team

Open the Team and choose **Mirroring policy**. Active Team owners can pause
managed mirroring for every repository owned by that Team. **Inherit instance
default** removes only the Team restriction; it does not reopen mirroring when
the instance is paused. Repositories outside that Team keep their own policy.
Repository Settings → Mirroring shows which scope paused transfers, while
retaining inspection, disable and removal controls.

The worker checks the repository's current Team before claiming work and
again before starting protected mirror operations. A pause is not a rollback
or cancellation of a transfer that has already started.

## Pausing one repository

Open **Repository Settings → Mirroring → Managed mirroring policy**.
Repository administrators can choose **Pause managed mirroring** or
**Inherit parent policy**. Existing repositories inherit after upgrade.
The page shows the saved setting and the scope responsible for an effective
pause. A reset removes only the repository pause. It never overrides a Team
or instance pause and never changes a mapping's individual enabled setting.

The same restrictions apply to manual scheduling and the worker. As with
parent pauses, an operation which has already started cannot be recalled;
existing mappings, stored credentials, queued work and recovery state are
kept. The repository audit log records changes, not credentials. Ordinary
native Lore operations and manual pull request actions are unchanged.
