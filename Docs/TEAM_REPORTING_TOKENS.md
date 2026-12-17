# Team reporting tokens

Open your Team and select **Reporting tokens**. Only a current Team owner can
issue, rotate or revoke these credentials. A Team owner can select one to 20
existing, active Lore repositories in that Team where they already have
repository administration rights. Selecting a repository explicitly grants
access to that one token. The token never gains access to later repositories.

Choose one or both read scopes:

| Scope | Requests |
| --- | --- |
| team:repositories:read | GET /api/v1/teams/{team_id}/automation/repos |
| team:issues:read | GET /api/v1/teams/{team_id}/automation/repos/{repo_id}/issues and the same path ending in /{issue_id} |

The repository list includes IDs, slugs, projects and visibility for the selected
repositories with current consent. The issue requests require live access and
enabled Issues on that repository. The token cannot sign in, read pull requests
or CI data, clone or push with Lore, or make any changes. It does not act as a
service account or confer any browser or native Lore authority.

Set a lifetime of 1 to 90 days. A Team can have up to 16 active tokens. Save the
one-time value in your tool's secret store and send it as an Authorization:
Bearer header on the scoped routes. Do not paste it into a URL or terminal logs.
SourceLab stores a digest and keeps the secret out of lists and audit history.

**Remove repository access** takes effect on the next request and does not
change other repositories on the token. **Revoke** disables the full token.
**Rotate** issues a new value and revokes the previous one in the same
transaction. Reconfirm the selected repositories and scopes; any failed
replacement leaves the previous token unchanged.

Archiving, transferring or deleting a repository permanently removes its
grants. Unarchiving or transferring it back does not restore them. A token
also stops working after its issuer loses Team ownership, is suspended, is
deleted, or has credentials reset by an administrator. Returning as an owner
does not restore old tokens. Required web Terms still apply to the active token
issuer. Explicit grants and revocations appear under each repository's audit
log without any token value or digest.
