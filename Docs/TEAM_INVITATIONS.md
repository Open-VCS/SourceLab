# Team invitations

From **Your work → Teams → Team invitations**, an owner can
invite an existing active VersionLab account by its exact username. The
recipient signs in to VersionLab and opens the same page to accept or decline.
No email or shareable token is sent. The existing **Add member** action is
separate and still grants membership immediately.

choose a role for a new member and, optionally, an access group. To invite an existing
member, select an access group; their team role stays the same. Before
acceptance, the recipient gets neither team permissions nor access group
grants. After acceptance, ordinary team policy governs repository access.

Invitations expire after seven days. An owner can revoke a pending invitation.
If the sender loses ownership, their invitations are removed; a suspended
sender cannot authorise an acceptance. Recipient accounts, membership
identity, and access group repository scope are checked at acceptance. If the scope
changes, revoke the outdated invitation and send a new one. A separate
change to the access group’s membership list does not change the repository scope, so
other invited accounts can still accept.

Acceptance atomically claims the invitation and applies the grants. Repeated,
expired, declined or revoked invitations cannot add access. There is one
pending invitation per recipient per team, and up to 100 pending
invitations per team. The inbox shows up to 100 newest at once;
refresh after resolving entries to see any older invitations.

See [Team management](TEAM_MANAGEMENT.md) for the distinction
between team roles, direct repository grants, and access group grants.
