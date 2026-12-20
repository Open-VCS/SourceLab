# Repository webhooks

Repository administrators can add a public HTTPS receiver in **Settings →
Webhooks**, queue a test delivery, view recent outcomes, and remove the
endpoint. Add the same high-entropy random signing secret on both ends. The
secret is write-only in SourceLab and encrypted at rest using the instance’s
persistent signing key. To rotate a secret or change the URL, replace the
endpoint. An already in-flight request cannot be recalled by removal.

Supported events:

- `ping`: sent only to the endpoint selected by an administrator.
- `release.published`: queued in the same transaction as a new SourceLab
  release. Carries the immutable Lore release revision and branch IDs,
  version, repository ID and slug. It does not include the release notes,
  source contents, or credentials. Editing a release does not trigger it.

- `pull_request.opened` and `pull_request.source_updated`: opt-in events for
  SourceLab-managed native pull request activity. See [Pull request
  webhooks](PULL_REQUEST_WEBHOOKS.md) for payload details and coverage.

This is an outbound event integration, not a CI runner. Native branch tip
observations are opt-in and do not provide historical backfill.

The receiver handles a JSON POST. `X-SourceLab-Signature` contains
`sha256=<lowercase hex HMAC-SHA256>`, using the signing secret over the exact
bytes `<X-SourceLab-Timestamp>.<X-SourceLab-Delivery>.<raw HTTP body>`.
The timestamp is decimal Unix seconds and changes between attempts. The
delivery ID stays stable. Verify the signature in constant time, check
timestamp freshness, and deduplicate by delivery ID. The JSON body includes
the delivery and event identities. A 2xx acknowledges delivery.

The worker leases queue records and retries network failures, HTTP 429 and
5xx after 1 minute, 5 minutes, 30 minutes and 2 hours (at most five attempts).
Other HTTP statuses are terminal. A restart preserves the delivery ID,
backoff and attempt history; a request already acknowledged by the receiver
can be repeated if SourceLab stopped before recording it. Configuration is
limited to five endpoints per repository and fifty recent/queued records per
endpoint. Terminal history is evicted first; if the queue is all pending,
new subscribed events increment the visible dropped counter without blocking
the repository operation. Test delivery reports a full queue as an error.

### Retry a failed delivery

After fixing your receiver, go to **Settings → Webhooks → View deliveries**
and choose **Retry delivery** for a retained failed event. An administrator
can queue one additional attempt after a receiver rejection, outage or
exhausted automatic retries. The delivery ID, original event timestamp and
payload stay the same; the retry has a fresh signing timestamp. Keep receiver
deduplication enabled: a failed request may already have been processed at
the receiver. The attempt count is cumulative. Refresh the delivery list to
see the outcome.

A retry does not restart automatic backoff or recreate an evicted delivery.
SourceLab still requires the current event subscription, an active repository
and any native branch observation authorization. It does not retry deliveries
blocked by destination policy. The repository audit log records who queued it,
not its payload or signing secret.

The authenticated API action is
`POST /api/v1/repos/{repo_id}/webhooks/{hook}/deliveries/{delivery}/retry`.
Send the session's CSRF header. An accepted retry returns `202`; a delivery
that is no longer eligible returns `409`. The delivery history response
includes `can_retry` to indicate eligibility at the time it was read.

Public HTTPS on port 443 only. Credentials, queries and fragments are not
accepted in receiver URLs. Proxy environment settings and redirects are not
used. At each connection the server resolves DNS, checks all returned
addresses against the public network policy, and dials only a vetted numeric
IP while verifying TLS for the configured hostname. LAN, loopback and cloud
metadata targets are not supported. Configure the receiver on an
independently managed public HTTPS endpoint.

### Observed native branch tips

Select **Observed branch tip changed** to receive `branch.tip_changed` after
SourceLab sees an existing Lore branch move to a different immutable revision.
It works for direct native Lore pushes as well as changes made through
SourceLab. Use the repository and revision from the event to report exact
[external CI revision statuses](REVISION_STATUS_REPORTING.md); never infer that the
observed revision is still the current branch tip when a job runs.

Along with the signed delivery envelope, this event contains
`repository_id` (SourceLab), `native_repository_id` (Lore), and a
`branch` object with immutable `id`, `previous_revision`, and
`revision`. It does not contain a branch name, identity of the person who
pushed, file paths, contents, or credentials.

This is an observation, not a native receive hook. The first successful
scan establishes a silent baseline. New, archived, and empty branches do
not trigger events. Multiple pushes between observations may coalesce,
and a branch that returns to an already observed tip before the next scan
does not generate an event. No historical backfill is performed.

Only opted-in endpoints are scanned. A scan uses a short-lived
repository-bound read-only Lore credential for the administrator who opted
in; it does not clone repositories or read files. If the administrator
loses access or the repository is archived, observation pauses and unsent
branch events are suppressed. On observed loss of access the baseline is
cleared; an eligible administrator can resave the event subscription to
rebind it. An HTTP request already admitted cannot be canceled retroactively.

On a writable Linux SourceLab instance supervising its pinned stock Lore server,
a successful native `BranchPush` wakes the existing observer. SourceLab sends
only the native repository and branch IDs through a private, per-start local
FIFO. The requested revision is **not** a trusted tip: the observer still
checks the current remote revision using the subscribing administrator’s
scoped credential. This is a post hook, not a condition for accepting a push.
No public listener, script, token, or extra container configuration is needed.

The same hint lets an authorized, signed-in Code view recheck the selected
live branch (not a pinned revision). An eligible outbound mirror that is
**already due** can wake its existing worker. This does not shorten a mirror’s
configured interval, change direction, bypass a pause/retry/lease, or start CI.
Read-only mode and unsupported platforms do not install the helper.

Repeated hints can coalesce and unavailable/busy helpers can drop them.
Regular polling continues without a hook: under light load each subscribed
endpoint is due once a minute. The worker
is globally bounded within each process, and busy instances can take
longer. A listing is accepted only when complete, with at most 32 branch entries, each independently verified to discard stale
listing metadata. Larger listings and transient native errors leave the previous
baseline untouched and emit an operational warning. If an endpoint queue is full, unqueued branch changes
retain their previous observed revision and are reconsidered on the next
scan, subject to the same coalescing rules.

### TeamNamespace release webhooks

a team owner can open **Your work → Teams → [team]
→ Webhooks** and add a public HTTPS endpoint. This independently delivers
`release.published` for active repositories in that Team, including
private repositories. The receiver sees the Team ID, repository
ID and slug, release version, and exact immutable Lore branch and revision.
Notes, file contents, access tokens and user information are not included.
Repository subscriptions remain independent; if one receiver subscribes
at both scopes it will see two different delivery IDs for the same release.

The owner who configured the endpoint must still be a current, active owner.
A new owner can remove it and add a new endpoint and signing secret if the
original owner's access has been lost. A release whose repository is moved
out of the Team or archived before dispatch is no longer eligible
for delivery or retry. A request already admitted cannot be recalled.
Test pings, delivery history and one manual retry use the same signatures,
public-network checks, receipt limits and retry rules as repository hooks.
There is no historical backfill, native branch observation or pull request
subscription at Team scope. Remove the endpoint to discard its queue.

## Pausing outbound delivery

Instance administrators can turn off **Allow outbound webhook delivery** in
**Administration → Server settings → Webhooks**. The authoritative setting is
`webhooks.delivery_enabled`, with deployment override
`SOURCELAB_WEBHOOK_DELIVERY_ENABLED`. The change is live. The Webhooks queue in
Background jobs displays when instance policy pauses deliveries. The Webhooks
settings page also shows the running policy to each authorised repository
administrator, Team owner or system-hook administrator. Reload the page or
refresh delivery history to see an updated policy. Paused delivery is not a
receiver failure. In instance read-only mode, history remains readable but
changes, test pings and retries are unavailable. The endpoint and delivery list
responses include `delivery_pause_reason`: `instance_read_only`, `instance_policy`
or the empty string for no instance pause. An endpoint can still be paused
independently when its configuring owner loses access.

The pause applies to SourceLab's repository, Team and system webhooks. It does
not remove destinations or consume attempts. Events and manual retries can
still queue within the usual limits; watch the queue if delivery remains off.
A request that already started may finish. Resuming sends eligible work with
its saved retry history. Third-party systems and native Lore are unchanged.
