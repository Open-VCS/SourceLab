# Report a Lore revision status from external CI

This endpoint receives statuses; the SourceLab server does not run the
build or send code to a CI provider. Use a custom external CI system or
[the self-hosted Lore runner](https://github.com/Open-VCS/sourcelab-runner). Repository administrators
can [require reported statuses for web merges](REQUIRED_REVISION_CHECKS.md).

1. In **Repository Settings → Revision status**, create a credential for a
   check context such as `ci/build`. Use one credential per check context.
   Store the token as a CI secret; SourceLab shows it only once.
2. After checking out an exact native Lore revision, send its complete
   64-character revision ID and immutable 32-character branch ID. The check
   context and repository come from the credential. The optional
   `repository_id` assertion rejects a credential for a different repository
   rather than changing its scope.

Example `report.json`:

```json
{
  "branch_id": "dfffa6d85cc34ff08bd13e7bd826328c",
  "revision": "0d16d77b84e536648282f251127ae35fa8ebe72d1c3708b761487db34bbbe9f0",
  "state": "success",
  "description": "Linux and Windows builds passed",
  "target_url": "https://ci.example.com/builds/642"
}
```

```sh
printf 'Authorization: Bearer %s\n' "$SOURCELAB_STATUS_TOKEN" |
  curl --fail-with-body --request POST --header @- \
    --header 'Content-Type: application/json' --data-binary @report.json \
    https://sourcelab.example.com/api/v1/ci/revision-status
```

- States: `pending`, `running`, `success`, `failure`, and `cancelled`. Plain
  text descriptions (up to 512 bytes) and HTTPS build links (up to 1,024 bytes)
  are optional. Links may not contain credentials, queries, or fragments.
  SourceLab never fetches them. Anyone who can read a revision’s repository
  can see its reported descriptions and links, including anonymous visitors
  on public repositories when the instance allows anonymous browsing. Don't
  include secrets, private project names, or private build details in public
  reports.
- The stock Lore server must confirm the report is for the named active
  branch’s current tip or within its latest 128 first-parent history entries.
  This allows an older build to finish shortly after a branch advances.
  Reports for unrelated repositories, unverified history or archived branches
  are not accepted.
- Each context has one **last accepted** result per exact repository and
  revision. SourceLab does not use the pipeline's clock or run number; if
  several builds report against the same revision and context, make sure an
  older build cannot report after a newer one if this matters to your pipeline.
  Moving a pull request's source pin shows only reports for the new revision.
- The credential allows only reporting, not sign-in, repository reads, push,
  or Lore authentication. Expiry, revocation, repository archiving, and the
  issuer losing its repository administration grant stop new reports.
  Previously accepted statuses stay visible. Rotation means issuing a new
  credential and revoking the old one.
- For temporary errors or HTTP 429, retry after the supplied delay (otherwise
  wait at least five seconds). Reporting is limited to one native verification
  attempt every five seconds per credential and six concurrent native checks
  across the service. Each repository can have 32 active credentials, and
  each revision can store up to 64 contexts.
- The repository audit log records credential creation, revocation and report
  acceptance without tokens or external build details. The actor on a machine
  report records the administrator who issued the credential.

Review statuses are shown under **Source revision statuses** on a pull
request and on the **Commits** page when you select an exact revision.

## Named CI service identities

Repository administrators can create a named bot in **Settings → Revision
status → CI service identities**. Give it a non-secret name such as
`studio-ci`. In **Status-report credentials**, choose that identity in
**Report as**, then issue a one-time secret for each required context
(for example, `ci/build` and `ci/test`). The machine reporting endpoint and
credential format do not change. Previously issued standalone credentials
continue to work.

A bot is only a repository-scoped identity for this reporting endpoint. It
has no SourceLab user, web login, API management privileges, or native
Lore access. It cannot decide merge policy. SourceLab verifies exact native
branch/revision membership using its own short-lived reader scoped to that
repository and still requires the credential's issuing user to be an
active repository administrator. Choose names safe to display to anyone
who can read the repository. Accepted statuses show the bot's name.

Revoke a single key to rotate that context without disrupting the bot's
other keys. Permanently disable the bot to atomically revoke all of its
credentials and stop new reports after the disable commits. A disabled
identity cannot issue or reactivate keys, even through an owner session.
Existing accepted statuses and their attribution remain visible. A
repository can retain up to 64 names including disabled identities.
