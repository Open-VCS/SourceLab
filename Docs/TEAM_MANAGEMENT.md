# Team management

Go to **Your work → Teams** to browse teams you belong to or
create one. When you create a team, VersionLab makes you its owner.
Choose a team to open its own namespace page, for example `/testing`.
From **View as**, members can switch between **Member** and **Public**. The
member view contains repositories and team tools; it uses the same
permissions as before. Public is a preview until an owner chooses **Publish
profile**. It shows the team name and active public repositories,
never private repositories or membership and access group management. Existing teams
are not published by default. Instance-wide sign-in requirements still apply.

### Team READMEs

Create the following repositories in a project owned by your team
and commit a root `README.md` using VersionLab or a stock Lore client:

| Repository | View | Repository visibility |
| --- | --- | --- |
| `.versionlab` | Public and its member preview | Public |
| `.versionlab-private` | Member only | Private |

Both names are reserved per team. VersionLab fixes their visibility
and uses repository permissions to read their existing native Lore history.
Nothing is generated if a README is absent. Publishing a profile does not
change any repository's visibility. In particular, the public README
repository follows the same visibility rules as other public repositories,
even before the team profile itself is published.

Under **Members**, owners can add an existing active VersionLab account by its
exact username, change non-owner roles or remove a membership. This grants
membership immediately; it does not send an email invitation. Account emails
are never shown in this directory. Members can see the roster of their own
team, but cannot manage it unless they are an owner.

| Role | Team permissions |
| --- | --- |
| Guest | View repositories. |
| Reporter | Also create and comment on issues. |
| Developer | Also push to repositories. |
| Maintainer | Also manage projects and administer repositories. |
| Owner | Also manage team settings and memberships. |

An team contains projects; a project contains repositories. Each
repository still has its own user owner and may have direct collaborators.
Removing a team membership does not remove separately granted
repository access. Branch rules and repository features still apply within
the permissions listed above.

## Transfer ownership

Under **Members**, an owner can choose **Transfer ownership to …** on an
existing active non-owner member, type that account’s exact username, and
confirm. VersionLab promotes the selected member to owner and makes the
previous owner a guest in the same transaction. Other owners are unchanged.
Accounts that are no longer active, stale confirmation names, and members
from another team are rejected. A previously opened browser session
does not retain team administration after the transfer.

Projects and repositories stay in place. Repository ownership, direct
collaborator grants and any independently assigned access group grants are unchanged.
Only team-derived permissions change; existing stock Lore transport
sessions retain their usual upstream revocation behavior.

## Access groups

Team owners can open **Access groups**, select **New access group**, and choose a name.
Open a group to change **Members**, grant write access to active
**Repositories**, manage access-group-scoped CI **Runners**, or rename and delete it
under **Settings**. Deleting a group removes its grants, not the team
members or repositories themselves.

The creator automatically joins as the access group owner. Keep at least one group
member. To remove the owner from the group or the team, transfer group
ownership in **Settings** first. Group ownership is separate from team
and repository ownership: a group owner can rename their group, but only a
team owner can assign access group membership, repository grants, ownership,
and runners. Older access groups have no recorded owner or creator. Team
owners can assign an owner explicitly in **Settings** without guessing who
created the group or modifying existing grants.

New and renamed groups cannot contain whitespace. Use a name such as
`build-tools`. Existing names with spaces and all existing access remain
unchanged; the rule only applies when creating or renaming a group.

The top-bar **Create → New access group** shortcut is available when you own a
team. If you own multiple teams, choose where to create it.
It opens the same access group form and does not change who can manage groups.

Access group grants are additive. Team-wide read access remains unchanged and
a separate direct or team role is never weakened by access group membership.
A group member can contribute to issues, reviews, pull requests, and ordinary
branches in the assigned repositories, including through the unmodified Lore
client. Access groups do not grant administration, protected-branch bypass, or
repository-scoped mirror token issuance. They are not a way to hide projects
from other members of the team.

Removing or deleting an account's team membership invalidates its
access group assignments. Reinviting that account starts with a new membership ID.
Archiving, transferring, or deleting a repository removes its access group grants;
unarchiving or transferring it back does not restore them. Deleting a
team removes its access groups. A suspended account cannot use its access group
grants. Other forms of access, such as direct collaborator permissions or
public visibility, have their own lifecycle.

Access groups use three additive database tables and an assignment generation on each
repository. A grant must match the current member, current repository
generation, and repository's current team. There is no conversion
of existing memberships or credentials. Owner mutations use session/CSRF
checks and optimistic revisions; a stale group or repository selection is
rejected without partially applying an edit. Native callbacks and guarded web
writes evaluate current access, not a role snapshot stored in a token.

In-app team and access group invitations are described in [Team invitations](TEAM_INVITATIONS.md). No email invitations, nested access groups,
project-wide access group grants, or restrictions on baseline team read are
provided by this workflow.

## API and configuration compatibility

Existing API routes, response fields, TOML keys, and saved links use their established identifiers; no data or permissions change with this naming update.
