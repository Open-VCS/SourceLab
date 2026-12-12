# Repository access tokens

For the web API, use a separate [repository metadata token](REPOSITORY_METADATA_API.md). Native Lore credentials do not gain metadata API access.

Use **Repository settings → Access tokens** to give a build agent, mirror, or other automation read-only access to one native Lore repository. A repository administrator can create or revoke these tokens. A repository must have been provisioned on the VersionLab-managed native Lore server before tokens can be created.

1. Choose a descriptive name and an expiry from 1 day to the instance maximum shown on the form (365 days by default).
2. Save the new token directly in your automation platform's secret store. VersionLab only displays it in the creation response.
3. Inject the secret as `LORE_TOKEN` and use the official Lore CLI with the repository's native clone URL:

   ```sh
   # The automation secret store sets LORE_TOKEN. Do not put its value in this file.
   lore auth login 'lore://example.com:41337/team/repository' --token-type lore --no-browser --non-interactive
   unset LORE_TOKEN
   lore clone 'lore://example.com:41337/team/repository' workspace
   ```

Use the actual URL shown by VersionLab. Isolate the build agent's Lore session/credential store from other jobs and personal identities. To rotate a token, create and deploy a replacement, then revoke the old token. A revoked token cannot be recovered. Already downloaded content is not recalled.

## Permissions

Tokens can clone and read their bound repository, including an archived repository. They cannot access a second repository, push data, modify branches, create repositories, or sign in to VersionLab's web UI/API. These are not personal access tokens or service accounts. The token follows the issuing administrator's explicit repository read access: public visibility alone will not keep the token usable if their private grants are removed. Suspend or remove the creator's account, revoke the credential, or delete its repository to cut off future authenticated reads. Revoke the token explicitly if you need the credential to stay disabled even if the creator later regains access.

## Storage and enforcement

VersionLab stores token metadata only: the creator, opaque identifier, expiry, revocation, and both the local and canonical native repository IDs. It does not persist the signed bearer. The official CLI and server use the existing JWT exchange and authorization endpoints. The identifier and earliest expiry survive exchange; both original and exchanged credentials are subject to the same online revocation and repository checks. The server checks the exact resource and only returns the native `read` action. Repository listing resolves the bound resource directly rather than filtering a global listing. Existing personal and device credentials are unchanged.

The database table is added by the existing additive migration. The JWT survives a VersionLab restart as long as the instance keeps its existing signing key and database.

## Instance lifetime limit

In **Server settings → Authentication**, set **Maximum repository Lore token
lifetime** to a whole number between 1 and 365 days. The live TOML key is
`authentication.repository_token_max_days`; `VERSIONLAB_REPOSITORY_TOKEN_MAX_DAYS`
can override it.

The repository token list exposes the current limit as `max_expiry_days`.
The limit applies to newly issued read-only and mirror-write repository
Lore tokens. Issuance requires an explicit `expires_in_days` within the
limit. Existing tokens keep their original expiry. Revoke and replace a
token explicitly if needed. Personal/device credentials, repository
metadata API tokens, CI checkout credentials, and other automation
credentials are not governed by this setting.
