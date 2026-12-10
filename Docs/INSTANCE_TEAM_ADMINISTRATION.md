# Instance team administration

An active instance administrator can use **Teams** at `/admin/teams` to
search all organisations by team, organisation, or owner's username.
Results show the recorded owner, active and assigned member totals, and
current repository assignments. Legacy teams without a verifiable owner
are shown as such; the page does not infer a historical owner.

**Rename** changes only the name. **Transfer ownership** or **Repair
ownership** requires selecting an active account already assigned to that
exact team in its organisation. It never enrols anyone, drops the previous
owner's membership, or adds or removes repository assignments. A team
without an eligible candidate must first gain an active member through
the existing organisation-owner workflow.

The ordinary organisation and team-owner screens retain their existing
permissions. Being an organisation owner does not grant instance-wide
access. Instance administrators authenticate through the regular web
session and CSRF checks; changes recheck their authority in the transaction,
use the current team revision and record a durable minimal audit entry. An
audit write failure rolls back the corresponding change.
