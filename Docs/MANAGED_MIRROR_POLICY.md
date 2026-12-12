# Pausing managed repository mirroring

Use **Administration → Server settings → Mirroring → Allow managed repository mirroring**
to pause and resume VersionLab-managed Git and Lore mirroring in both directions.
The default is enabled. The persistent setting is `mirroring.enabled`. A
deployment can override it with `VERSIONLAB_MANAGED_MIRRORS_ENABLED`.

While paused, VersionLab does not claim scheduled jobs, accept new mirror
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
