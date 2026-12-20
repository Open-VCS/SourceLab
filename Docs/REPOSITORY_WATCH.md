# Repository watches

**Watch** follows new SourceLab web collaboration on a repository. The
repository's watcher count is an aggregate: the API does not list identities,
and only watchers who currently have read access are counted.

Open **Your work → Notifications** to see issues and pull requests opened by
other users, their comments and reviews, and recorded pull request merges.
Notifications are visible only while you are watching and can still read the
repository and the relevant feature is enabled. You can mark each entry as
read; that choice survives reloads and server restarts. Your own activity and
activity before you began watching are excluded. Unwatching removes that
repository's entries; watching again starts a new watch without backfill.

The inbox is an on-demand view of persisted SourceLab collaboration records,
not a separate message transport. In-app preferences do not send email,
external alerts, or browser push notifications. Native Lore events are not included: the stock
live subscription has no replay cursor or notification history. Deleted
collaboration records no longer appear in the inbox.

## New issue emails

If the deployment operator enables watched issue email and configures [SMTP](ADMIN_SMTP.md),
[verify your current email](ACCOUNT_CREDENTIALS.md#verify-your-email). Under **Preferences → Email notifications**,
turn on **New issues on watched repositories**. This is off by default and separate
from the three in-app categories and read marks. There are no email options for
issue comments, pull requests, or reviews yet.

Only new issues opened by another user while your watch, access, mailbox verification
and opt-in are current qualify. Turning the preference on never sends an older
event. Unwatching, turning mail off, losing repository access, or changing your
mailbox cancels pending sends that have not reached SMTP admission.
Changing the email address clears eligibility until you verify the new address and
opt in again. Email contains a link to the signed-in inbox, not an issue title,
author, description or repository name.
