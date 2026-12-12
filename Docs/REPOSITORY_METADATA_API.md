# Read repository metadata from automation

Owners and repository administrators can issue a separate **Repository
metadata API token** from **Repository settings → Access tokens**. Open the
metadata section below the native Lore tokens, give it a name, choose an
expiry of 1–365 days, and save the token in a secret store. VersionLab shows it
once. Only a signed-in repository administrator can list, issue or revoke a
token; write actions also require the browser session's CSRF protection.

The only scope is `repository:metadata:read`. The token can call
`GET /api/v1/repos/{repository-id}/metadata` for its one repository, including
on instances that require sign-in for browser routes. Use the VersionLab
repository UUID displayed next to the example command in settings. The
response contains the repository UUID, owner username, slug, description,
visibility and creation timestamp; for a managed repository it can also
include the immutable native Lore repository ID and published native URL.
It does not grant file or revision reads, native Lore sign-in, web sessions,
CI status reporting, administrative access, or any writes. Access to public
routes otherwise remains the same as for an anonymous request.

## Use it from the CLI

Build the existing `versionlabctl` command from the VersionLab repository or
run it where your build is installed:

```sh
versionlabctl metadata https://forge.example.org dfffa6d8-5cc3-4ff0-8bd1-3e7bd826328c
```

Enter the token when prompted. For automation, send it over standard input
from a protected secret file instead. The command prints JSON, needs no
database connection, doesn't follow redirects, and never accepts the token
as an argument.

```sh
versionlabctl metadata https://forge.example.org dfffa6d8-5cc3-4ff0-8bd1-3e7bd826328c < /run/secrets/versionlab_metadata
```

If you use the HTTP API directly, supply the token as an
`Authorization: Bearer …` header, never a query parameter. A browser
session alone does not authorize this endpoint. Use TLS and validate the
instance's certificate. Responses cannot be cached.

## Expiry, access changes, and rotation

VersionLab stores only a hash of the randomly generated token. Each request
checks its expiry, revocation, repository identity, repository state, and
whether the issuer is still an active repository administrator. Archiving a
repository or removing the administrator's access denies new requests; if
both are restored before an unrevoked token expires, it becomes usable
again. Revoke it to make that denial permanent. Repository deletion removes
all its tokens. Revocation cannot recall a response already authorized.

Create a new token and revoke the old one to rotate it. Configuration is
limited to 32 unexpired, unrevoked tokens per repository with up to 128
retained records. Issuance can prune the oldest expired or revoked records.
Creation and revocation are audited without the token or its hash.

The same scope supports the [optional local VersionLab MCP server](VERSIONLAB_MCP.md).
