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

This is an outbound event integration, not a CI runner. It does not yet
trigger CI on pull requests or native Lore pushes. Stock Lore’s client
supports a live repository notification subscription, but this slice does
not use it or promise replay/backfill across disconnections.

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
new release events increment the visible dropped counter without blocking
the release. Test delivery reports a full queue as an error.

Public HTTPS on port 443 only. Credentials, queries and fragments are not
accepted in receiver URLs. Proxy environment settings and redirects are not
used. At each connection the server resolves DNS, checks all returned
addresses against the public network policy, and dials only a vetted numeric
IP while verifying TLS for the configured hostname. LAN, loopback and cloud
metadata targets are not supported. Configure the receiver on an
independently managed public HTTPS endpoint.
