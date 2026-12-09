# Organisation invitations

From **Your work → Organisations → Organisation invitations**, an owner can
invite an existing active SourceLab account by its exact username. The
recipient signs in to SourceLab and opens the same page to accept or decline.
No email or shareable token is sent. The existing **Add member** action is
separate and still grants membership immediately.

Choose a role for a new member and, optionally, a team. To invite an existing
member, select a team; their organisation role stays the same. Before
acceptance, the recipient gets neither organisation permissions nor team
grants. After acceptance, ordinary team policy governs repository access.

Invitations expire after seven days. An owner can revoke a pending invitation.
If the sender loses ownership, their invitations are removed; a suspended
sender cannot authorise an acceptance. Recipient accounts, membership
identity, and team repository scope are checked at acceptance. If the scope
changes, revoke the outdated invitation and send a new one. A separate
change to the team's membership list does not change the repository scope, so
other invited accounts can still accept.

Acceptance atomically claims the invitation and applies the grants. Repeated,
expired, declined or revoked invitations cannot add access. There is one
pending invitation per recipient per organisation, and up to 100 pending
invitations per organisation. The inbox shows up to 100 newest at once;
refresh after resolving entries to see any older invitations.

See [Organisation management](ORGANISATION_MANAGEMENT.md) for the distinction
between organisation roles, direct repository grants, and team grants.
