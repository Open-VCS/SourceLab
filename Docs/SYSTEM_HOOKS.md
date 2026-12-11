# System hooks

From **Server settings → System hooks**, an instance administrator can add
a trusted external HTTPS receiver. Enter its URL and a 32–256-byte signing
secret, then use **Send test delivery** and **View deliveries** to confirm
the receiver. Remove and recreate a hook to change its URL or secret.
The secret is never returned by the API; the existing persistent webhook
key encrypts it at rest.

## Supported events

| Event | When it is sent | What it contains |
| --- | --- | --- |
| `release.published` | A new SourceLab release for any active, public repository on the instance. Editing a release does not trigger it. | Repository ID and slug, release ID and version, Lore branch ID and pinned revision. No source content, release notes, author information, or credentials. |
| `ping` | An administrator selects a hook to test. | Event type, delivery ID and timestamp, with no repository information. |

System hooks do not send private or archived repository events, although a
separately configured repository or organisation webhook can have its own
scope. A repository that becomes private or archived after the event was
queued fails revalidation before delivery. A sender already in flight
cannot be recalled. A hook pauses if the administrator who set it up is
suspended, demoted or deleted; another administrator can remove it and
register a replacement. Only enable the integration when you intend the
documented metadata to leave the instance.

## Receiver and API

System, repository and organisation webhooks share the same [signature,
retry schedule, queue limits and public HTTPS network rules](REPOSITORY_WEBHOOKS.md).
System hooks have a separate instance-wide limit of five endpoints. History
shows delivery metadata but not the payload, response body or signing secret.
After a terminal receiver failure, you can request one retry if the event is
still eligible.

The administrator-only API is rooted at `/api/v1/admin/system-hooks`. Use
`GET` to list endpoints and supported events, `POST` to create an endpoint with
a URL and signing secret, and `DELETE /{hook}` to remove it. `GET
/{hook}/deliveries` shows history. `POST /{hook}/ping` and `POST
/{hook}/deliveries/{delivery}/retry` request delivery and return `202` when
queued. Every mutation uses the administrator session and normal CSRF token.

System hooks are HTTPS webhooks, not server-side executable scripts.
SourceLab does not offer File hooks or arbitrary command execution through
this page.
