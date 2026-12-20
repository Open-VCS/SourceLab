# Issue and pull request numbers

Each repository has two independent sequences. Its first issue is **#1** and
its first pull request is also **#1**. Numbers do not change when you close,
reopen or merge work, archive or transfer a repository, or rename it. Deleting
a record leaves a gap instead of making its number available again. Existing
UUID links and API identifiers still work; display numbers do not replace them.

## Upgrade

On an existing instance, take your regular backup and stop all older SourceLab
processes that write to this database. Start one upgraded process and wait for
its startup migration and readiness checks to complete before starting the
remaining upgraded processes. Don't mix old and new writers: a legacy process
doesn't allocate work numbers. No setup is needed on a fresh instance.

The upgrade adds numbers to existing records in each repository and work type,
from oldest creation timestamp to newest, with the UUID resolving ties.
Malformed legacy timestamps are assigned after parseable timestamps, ordered
by their stored text and UUID. The migration leaves the UUIDs, contents and
relationships unchanged and does not renumber records it already assigned.
Historical records deleted before this upgrade cannot be numbered
retroactively.
