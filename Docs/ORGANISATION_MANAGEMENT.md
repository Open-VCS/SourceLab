# Organisation management

Go to **Your work → Organisations** to browse organisations you belong to or
create one. When you create an organisation, SourceLab makes you its owner.
Choose an organisation to open its own namespace page, for example `/testing`.
From **View as**, members can switch between **Member** and **Public**. The
member view contains repositories and organisation tools; it uses the same
permissions as before. Public is a preview until an owner chooses **Publish
profile**. It shows the organisation name and active public repositories,
never private repositories or member and team management. Existing organisations
are not published by default. Instance-wide sign-in requirements still apply.

### Organisation READMEs

Create the following repositories in a project owned by your organisation
and commit a root `README.md` using SourceLab or a stock Lore client:

| Repository | View | Repository visibility |
| --- | --- | --- |
| `.sourcelab` | Public and its member preview | Public |
| `.sourcelab-private` | Member only | Private |

Both names are reserved per organisation. SourceLab fixes their visibility
and uses repository permissions to read their existing native Lore history.
Nothing is generated if a README is absent. Publishing a profile does not
change any repository's visibility. In particular, the public README
repository follows the same visibility rules as other public repositories,
even before the organisation profile itself is published.

Under **Members**, owners can add an existing active SourceLab account by its
exact username, change non-owner roles or remove a membership. This grants
membership immediately; it does not send an email invitation. Account emails
are never shown in this directory. Members can see the roster of their own
organisation, but cannot manage it unless they are an owner.

| Role | Organisation permissions |
| --- | --- |
| Guest | View repositories. |
| Reporter | Also create and comment on issues. |
| Developer | Also push to repositories. |
| Maintainer | Also manage projects and administer repositories. |
| Owner | Also manage organisation settings and memberships. |

An organisation contains projects; a project contains repositories. Each
repository still has its own user owner and may have direct collaborators.
Removing an organisation membership does not remove separately granted
repository access. Branch rules and repository features still apply within
the permissions listed above.

## Transfer ownership

Under **Members**, an owner can choose **Transfer ownership to …** on an
existing active non-owner member, type that account’s exact username, and
confirm. SourceLab promotes the selected member to owner and makes the
previous owner a guest in the same transaction. Other owners are unchanged.
Accounts that are no longer active, stale confirmation names, and members
from another organisation are rejected. A previously opened browser session
does not retain organisation administration after the transfer.

Projects and repositories stay in place. Repository ownership, direct
collaborator grants and any independently assigned team grants are unchanged.
Only organisation-derived permissions change; existing stock Lore transport
sessions retain their usual upstream revocation behavior.

## Teams

Organisation owners can open **Teams**, select **New team**, and choose a name.
Open a team to change **Members**, grant write access to active
**Repositories**, manage team-scoped CI **Runners**, or rename and delete it
under **Settings**. Deleting a team removes its grants, not the organisation
members or repositories themselves.

The creator automatically joins as the team owner. Keep at least one team
member. To remove the owner from the team or the organisation, transfer team
ownership in **Settings** first. Team ownership is separate from organisation
and repository ownership: a team owner can rename their team, but only an
organisation owner can assign team membership, repository grants, ownership,
and runners. Older teams have no recorded owner or creator. Organisation
owners can assign an owner explicitly in **Settings** without guessing who
created the team or modifying existing grants.

New and renamed teams cannot contain whitespace. Use a name such as
`build-tools`. Existing names with spaces and all existing access remain
unchanged; the rule only applies when creating or renaming a team.

The top-bar **Create → New team** shortcut is available when you own an
organisation. If you own multiple organisations, choose where to create it.
It opens the same team form and does not change who can manage teams.

Team access is additive. Organisation-wide read access remains unchanged and
a separate direct or organisation role is never weakened by team membership.
A team writer can contribute to issues, reviews, pull requests, and ordinary
branches in the assigned repositories, including through the unmodified Lore
client. Teams do not grant administration, protected-branch bypass, or
repository-scoped mirror token issuance. They are not a way to hide projects
from other members of the organisation.

Removing or deleting an account's organisation membership invalidates its
team assignments. Reinviting that account starts with a new membership ID.
Archiving, transferring, or deleting a repository removes its team grants;
unarchiving or transferring it back does not restore them. Deleting an
organisation removes its teams. A suspended account cannot use its team
access. Other forms of access, such as direct collaborator permissions or
public visibility, have their own lifecycle.

Teams use three additive database tables and an assignment generation on each
repository. A grant must match the current member, current repository
generation, and repository's current organisation. There is no conversion
of existing memberships or credentials. Owner mutations use session/CSRF
checks and optimistic revisions; a stale team or repository selection is
rejected without partially applying an edit. Native callbacks and guarded web
writes evaluate current access, not a role snapshot stored in a token.

In-app organisation and team invitations are described in [Organisation invitations](ORGANISATION_INVITATIONS.md). No email invitations, nested teams,
project-wide team grants, or restrictions on baseline organisation read are
provided by this workflow.
