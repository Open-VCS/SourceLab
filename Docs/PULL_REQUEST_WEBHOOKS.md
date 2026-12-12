# Pull request webhooks

In **Repository → Settings → Webhooks**, choose which events each HTTPS
endpoint receives. Existing endpoints stay subscribed to `release.published`.
To add or remove pull events on an existing endpoint, choose **Edit events**.
Subscription changes apply to new events; previously queued deliveries remain
in the queue. Test deliveries send `ping` regardless of the subscription.

| Event | When VersionLab queues it |
| --- | --- |
| `pull_request.opened` | A user opens a native, ordinary pull request in VersionLab. |
| `pull_request.source_updated` | A user explicitly refreshes the source pin of an ordinary PR after pushing to Lore. |

A direct native push does not trigger these events on its own. Mirror automation,
mirror resolution PRs, and local-only repositories are not covered. Draft
opens and source refreshes include the `draft` flag, so CI can elect to skip
them. Changing draft readiness by itself does not emit a new event.

The signed event contains repository identity and a `pull_request` object with
the PR ID, draft flag, native source/target branch IDs and their exact immutable
revisions. A refresh also includes `previous_source_revision`. It does not
contain pull titles, descriptions, comments, participants, or source content.
Use the branch ID and exact source revision when
[reporting an external CI status](REVISION_STATUS_REPORTING.md).

The successful pull mutation and its outbox entries commit together. Stale,
unchanged, rejected or rolled-back refreshes do not enqueue events. When
creating a pull via the API, supply an optional UUID `request_id` for retries;
it is scoped to the caller and repository and must be reused for the same
submission. A committed retry returns the original PR ID with HTTP 200, rather
than opening a second PR. The web form sends this key automatically. Legacy
unkeyed create calls remain supported as independent submissions.

Receiver retries may redeliver a signed event; deduplicate using its delivery ID.
See [Repository webhooks](REPOSITORY_WEBHOOKS.md) for signatures, delivery
states, HTTPS restrictions and the queue capacity indicator.
