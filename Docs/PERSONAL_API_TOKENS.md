# Personal API tokens

In **Account settings → Preferences → Personal API tokens**, open **Manage personal API tokens**, find and select one repository, name the token, select its read permissions and choose a lifetime of 1–90 days. Save the one-time value in your automation's secret store before hiding it. The repository UUID is shown in the token list. The token stays bound to that repository, including after a rename, and never picks up newly created repositories.

The scopes are independent. Select only what your automation actually reads:

| Scope | Allowed requests on the selected repository |
| --- | --- |
| `repository:read` | `GET /api/v1/repos/{repo_id}` (repository overview) |
| `issues:read` | `GET /api/v1/repos/{repo_id}/issues` and `GET /api/v1/repos/{repo_id}/issues/{issue_id}` |
| `pull_requests:read` | `GET /api/v1/repos/{repo_id}/pulls` |

Issue and pull request lists use the existing search and pagination options. If repository issues or pull requests are switched off, their scoped reads stop. Issue detail returns no editing actions. This does not grant issue comments, PR details or diffs, source files, repository settings, registry, CI operations, administration, or any write. To use native Lore, use a [native Lore token](repository-access-tokens.md). Repository-owned [metadata API tokens](REPOSITORY_METADATA_API.md) are a separate credential with a separate endpoint.

Supply the single bearer header over validated HTTPS. Do not pass existing tokens in a URL or write the header to logs. For example, if the secret store set `SOURCELAB_PERSONAL_API_TOKEN` and the token includes `issues:read`:

```sh
printf 'Authorization: Bearer %s\n' "$SOURCELAB_PERSONAL_API_TOKEN" |
  curl --fail-with-body --header @- \
    'https://forge.example.org/api/v1/repos/REPOSITORY-UUID/issues?page=1'
```

An active personal token proves identity only for these four GET routes, including on instances that require authentication. It does not create a web session. The token owner must still be active and able to see the repository, and must accept the current Terms when the instance requires them. A later permission or visibility change takes effect on subsequent reads. Public visibility remains governed by the usual repository policy.

To rotate a token, create a replacement, deploy it, then revoke the old token in the same settings panel. Revocation is permanent. Suspending an account or resetting its sign-in credentials through Administration revokes its tokens; reactivation does not restore them. A token cannot recover an already-served response.

Each account can have up to 32 active tokens; up to 128 records are retained, with the oldest expired/revoked records pruned when needed. SourceLab stores a hash of each secret. Repository audit entries record creation and revocation without the bearer or its hash. A new instance table is added automatically; existing sessions and other credential types are unchanged.
