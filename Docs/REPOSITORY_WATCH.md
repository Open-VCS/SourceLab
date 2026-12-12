# Repository watches

**Watch** follows new VersionLab web collaboration on a repository. The
repository's watcher count is an aggregate: the API does not list identities,
and only watchers who currently have read access are counted.

Open **Your work → Notifications** to see issues and pull requests opened by
other users, their comments and reviews, and recorded pull request merges.
Notifications are visible only while you are watching and can still read the
repository and the relevant feature is enabled. You can mark each entry as
read; that choice survives reloads and server restarts. Your own activity and
activity before you began watching are excluded. Unwatching removes that
repository's entries; watching again starts a new watch without backfill.

The inbox is an on-demand view of persisted VersionLab collaboration records,
not a separate message transport. It does not send email, external alerts, or
browser push notifications. Native Lore events are not included: the stock
live subscription has no replay cursor or notification history. Deleted
collaboration records no longer appear in the inbox.
