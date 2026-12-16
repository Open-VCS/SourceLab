# User-owned managed repository limit

In **Administration → Server settings → Repositories**, set **User-owned
managed repository limit** to cap the repositories credited to each account.
The TOML setting is `repositories.user_owned_limit`; set the environment
override `SOURCELAB_USER_OWNED_REPOSITORY_LIMIT` if your deployment manages
the value. The default, zero, means unlimited. The limit applies to every
account, including administrators, when creating a managed repository or
accepting its ownership. It does not grant repository permissions.

SourceLab counts repositories owned directly by an account, including those in
ordinary Team projects. Repositories durably governed by a team and
reserved Team profile repositories are exempt. An ordinary repository
does not become exempt just because it is visible to a Team or
assigned to a team for access. The policy is not inferred from mutable
Team or project names.

All published ownership rows count while stored, including archived and
legacy pending or failed repositories, as well as deletions that have not
completed. Active creation reservations take a slot before native work
starts, but expired or inactive reservations do not count. Recovering an
existing repository row does not consume a second slot. If you lower the
limit, no existing files or ownership records change. Existing users above
the new limit can keep working but cannot add another counted repository.
Deletion or a transfer out frees a slot; archiving does not.

A change applies without a restart. Creation checks at reservation and
publication each read the current policy before acquiring database locks.
A transfer similarly captures the policy before its audited transaction.
Concurrent managed additions for one account are serialized in the database,
even across teams and servers sharing the database.

This is **not** a disk quota or a ceiling on native Lore storage. Direct Lore
creation is governed separately by the existing **Allow users to create
repositories** policy. Native create authorization does not have a SourceLab
project or governance context, and does not itself publish a SourceLab
repository row. A subsequent SourceLab-managed publication must still pass
its own admission checks.

## Shared Team repository quota

Instance administrators can set **Managed repositories per Team** in
**Administration → Repository policies**. The TOML key is
`repositories.team_limit`; deployments can override it with
`SOURCELAB_TEAM_REPOSITORY_LIMIT`. An active Team owner can set or reset a
local cap under **Repository creation → Managed repository quota**. The lower
nonzero limit wins. A local value of zero inherits the instance limit. Both
limits default to zero so existing installations are unaffected.

SourceLab counts managed repositories across that Team's projects, including
archived repositories and live creation reservations. Retained reservations
for governed native creation also count until recovered or resolved. Personal
namespaces, reserved Team profile repositories and Wiki companions do not
count. A repository can count against both this limit and the owner's limit.
Changing the owner does not move it to another Team or release a Team slot.

A lower limit never removes repositories. New creation and final publication
recheck the limit under the Team's lock, so a change can stop a pending creation
from publishing. An already-started native operation is not reversed; its
creation receipt allows recovery without silently creating a replacement. This
limit governs SourceLab-managed creation, not bytes stored or repositories
created directly through native Lore.
