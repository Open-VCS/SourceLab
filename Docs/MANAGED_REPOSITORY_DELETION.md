# Repository deletion policy

Under **Administration → Server settings → Repositories**, disable
**Allow repository deletion through SourceLab** to pause managed repository
deletions from its website and API. Authorized users can still archive
repositories. Existing repository roles, confirmation rules and protections
still apply when deletion is allowed.

The live TOML setting is `repositories.allow_managed_deletion` and its
environment override is `SOURCELAB_ALLOW_MANAGED_REPOSITORY_DELETION`.
It defaults to `true`. While disabled, SourceLab rejects all new delete
requests, including retries, before marking a repository as deleting or
calling Lore. It does not undo a deletion already admitted.

This is a SourceLab admission policy, not a lock on native Lore
administration. It does not remove native privileges or rewrite official
Lore authorization rules.
