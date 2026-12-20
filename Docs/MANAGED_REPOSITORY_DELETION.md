# Repository deletion policy

Under **Administration → Server settings → Repositories**, disable
**Allow repository deletion through SourceLab** to pause managed repository
deletions from its website and API. Authorized users can still archive
repositories. Existing repository roles, confirmation rules and protections
still apply when deletion is allowed.

The live TOML setting is `repositories.allow_managed_deletion` and its
environment override is `SOURCELAB_ALLOW_MANAGED_REPOSITORY_DELETION`.
It defaults to `true`. While disabled, SourceLab rejects all new delete
requests, including retries, before marking a repository as deleting or
calling Lore. It does not undo a deletion already admitted.

A shared Team owner can additionally choose **Deletion policy → Pause managed
deletion** on the Team page. The pause applies to repositories currently in
that Team's projects, regardless of repository owner, administrator or access
group. Personal namespaces and unrelated Teams are unaffected. Choose **Inherit
instance default** to remove the Team pause; this cannot lift an instance pause.
The repository settings show which scope is blocking deletion. Neither pause
changes native privileges or stops an already-admitted deletion.

This is a SourceLab admission policy, not a lock on native Lore
administration. It does not remove native privileges or rewrite official
Lore authorization rules.

## Retrying an ordinary managed deletion

SourceLab targets the repository's saved Lore ID, not a mutable native name.
It keeps repository metadata and the workspace until it has recorded a
successful acknowledgement from Lore. A timeout, unavailable remote or
not-found response is not confirmation: Lore can also report not found when
access is denied.

If the native repository still exists, restore connectivity or the repository
owner's native access and retry the same confirmed deletion. If SourceLab
recorded a successful native deletion but could not finish its database
cleanup, the retry continues local cleanup without calling Lore again.
Current instance and Team deletion policies and repository permissions still apply.

If the settings page is no longer available, the existing repository DELETE
API accepts the repository ID and name confirmation from an authorized caller.
An instance administrator can find a pending row in **Administration →
Repositories** with status **Unavailable**.

If the native identity is unknown, or the native deletion succeeded but the
acknowledgement could not be recorded, SourceLab retains its metadata and
workspace. Contact your instance administrator and preserve the data and
backups while checking the native and SourceLab logs. There is no automatic
cleanup based on an ambiguous result. Restore paired database and Lore
backups from the same quiescent snapshot; the acknowledgement belongs to
that installation's repository state.
