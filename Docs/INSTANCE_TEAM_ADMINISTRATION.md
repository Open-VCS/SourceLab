# Instance access group administration

An active instance administrator can use **Access groups** at `/admin/access-groups` to
search by access group, owning team, or owner's username.
Results show the recorded owner, active and assigned member totals, and
current repository assignments. Legacy access groups without a verifiable owner
are shown as such; the page does not infer a historical owner.

**Rename** changes only the name. **Transfer ownership** or **Repair
ownership** requires selecting an active account already assigned to that
exact access group within its owning Team. It never enrols anyone, drops the previous
owner's membership, or adds or removes repository assignments. An access group
without an eligible candidate must first gain an active member through
the existing team-owner workflow.

The ordinary Team and team-owner screens retain their existing
permissions. Being a Team owner does not grant instance-wide
access. Instance administrators authenticate through the regular web
session and CSRF checks; changes recheck their authority in the transaction,
use the current access group revision and record a durable minimal audit entry. An
audit write failure rolls back the corresponding change.

**View history** on an access group shows the administrative renames, ownership
transfers and ownership repairs recorded for that exact group, newest first.
The administrator’s current username is shown when available. Missing accounts
and legacy email-shaped usernames are represented by the recorded actor ID. Historical names, previous/new owner identities,
email addresses and repository data are not displayed. No-op saves, ordinary
Team-owner changes and actions predating these audit records are not inferred.
This read-only view does not change permissions or audit retention.

`GET /api/v1/admin/access-groups/{id}/history` requires an instance administrator.
Pages contain up to 25 entries. Pass the response’s `next_before` as `before`
to read the next page; cursors are scoped to the selected access group. The
history remains available when the instance restarts in read-only mode;
rename and ownership controls are not offered there.
