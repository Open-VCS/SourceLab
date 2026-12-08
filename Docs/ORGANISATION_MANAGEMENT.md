# Organisation management

Go to **Your work → Organisations** to browse organisations you belong to or
create one. When you create an organisation, SourceLab makes you its owner.
Open it to browse repositories by project or view its members.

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

Ownership transfer, email invitations, and separate teams with per-project or
per-repository grants are not implemented by this workflow.

A separate team feature would need organisation-scoped team records and
memberships plus explicit grants to projects or repositories. Those grants
would need a common resolver for web and native Lore authorisation so adding,
moving, or removing a team member has the same effect in both.
