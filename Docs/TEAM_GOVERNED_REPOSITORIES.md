# Team-governed repository creation

Open an organisation's **Repository creation** section. An active
organisation owner can choose a governing team for a project, then name the
team members permitted to create repositories there. The designated team's
active owner can edit only that project's list; they cannot change which
team governs the project, join users to a team, or give anyone an
organisation or repository role. Transferring team ownership also passes
this specific policy-editing responsibility to the replacement owner.

| Project | Who may create a repository |
| --- | --- |
| No governing team | Existing organisation Maintainer/Owner permission remains unchanged. |
| Governed | Named, active Developer, Maintainer, or Owner organisation membership assigned to the exact governing team. Unlisted administrators cannot create here; the organisation owner can change the policy first. |
| Governed, empty list | No one can create, until an organisation owner or the designated team owner changes the list. |

An instance restriction still applies. Reporters, guests, suspended accounts,
repo-only administrators or collaborators, and unrelated team members cannot
create by using this workflow. Removing a person from the team prunes their
assignment from the allowlist. Rejoining the team does not restore permission.
The New Repository page shows the governing team before submission.

This authorises **creation in one project only**. Repositories still belong
to their SourceLab project and the creator remains the individual repository
owner. A repository created under the policy also has a durable governing
team association, distinct from access grants. It confers no extra access to
existing repositories and creates no team write grant for the new one.

A team cannot be deleted while any repositories created under its governing
policy remain, including archived or unavailable ones. Remove the project's
governing policy explicitly before deleting the team; that does not erase
the association for past creations. Project and organisation deletion also
cannot be used to circumvent this check. Delete each repository through its
normal repository deletion flow; unarchive it first so stock Lore permits
the verified deletion. An uncertain native response leaves the durable
association in place. Nothing is cascade-deleted. Teams which
only had ordinary access grants do not gain ownership retroactively.

A safely abandoned pre-native reservation expires; a receipt which may have
created native storage is not treated as absent. It remains a blocker until
the original creation completes under its authorized scope and can be
deleted normally. If the original workflow cannot be recovered, contact an
operator rather than altering the database or assuming external state was
never created. Stock Lore native-only resources have no SourceLab project
creation context; this rule controls managed SourceLab project repositories.
