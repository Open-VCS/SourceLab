# Required external checks for web merges

In **Repository settings → Pull requests → Merge checks**, enter the external
status context names, one per line, and save. Up to 20 unique names are
supported. Leave the field empty to clear the rule. Existing repositories
start with no required external checks.

Issue a dedicated context credential in **Repository settings → Revision
status** and follow [external CI revision status reporting](REVISION_STATUS_REPORTING.md).
A credential is independent of the rule: revoking a credential does not remove
the requirement or delete past reports. An admin can deliberately require a
context before issuing its credential. Until it reports success, merges are blocked.

A result applies only to the exact immutable pinned **source** revision of the
pull request. Missing, pending, running, failed and cancelled checks block
web merges. Refreshing the source pin requires results on the new revision;
retained approvals do not retain check results. The merge readiness checklist
shows whether the statuses could be read and why any required check is still blocking.

SourceLab checks before native preparation, at atomic SQL reservation of the
merge candidate, and in one final SQL authorization statement immediately
before starting the native push. That last statement is the admission point:
a status or rule change after admission applies to later attempts and does not
recall an in-flight native push. The database does not remain locked during
transfer. A prepared attempt denied at final authorization may be retried;
an already accepted native merge is reconciled based on its exact native
revision without requiring the checks to pass again.

This policy does not constrain stock Lore clients pushing directly to the
repository. Native branch protection and web merge policy are separate.


## Inheriting required checks

- **Administration → Repository policies:** set `repositories.required_web_merge_checks`
  in `sourcelab.toml` or use `SOURCELAB_REQUIRED_WEB_MERGE_CHECKS` as a
  comma-separated environment override.
- **Team → Merge policies:** Team owners can add requirements for their repositories.
- **Repository Settings → Pull requests:** repository admins can require extra contexts.

Each scope can add up to 20 names. The effective policy is the union, with repeated
names counted once. Clear a local list and save to return to inheritance. A missing
report, a non-successful report, or a success for a different source revision does not
satisfy the policy. Reports and their credentials stay scoped to the individual repository;
adding an instance-wide context does not create credentials or make reports global.

SourceLab checks the effective requirements on readiness, admission and before native
publication, including queued merges whose policy changes after enqueue. A push already
admitted cannot be recalled. Direct native Lore pushes are not SourceLab web merges.
