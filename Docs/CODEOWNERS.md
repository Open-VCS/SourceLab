# Suggested code owners

Commit a case-sensitive file called `CODEOWNERS` at the repository root. In an
open pull request, a user who can request reviews can open **People** and choose
**Find code owners**. SourceLab reads the file from the pinned target revision
and compares the two pinned revisions. Edits to CODEOWNERS in the source
revision cannot change the suggestions for that review.

```text
# The last matching pattern wins.
*        @maintainer
/engine/ @engine-reviewer
*.md     @docs-reviewer
```

Use GitHub-style patterns and individual `@username` owners, mapped to SourceLab
usernames. Multiple users may share a rule on one line. Team slugs, email
owners, and alternative file locations are not supported. A parser error or
an unsupported owner makes the result unavailable, rather than silently
returning a partial list. Unknown or ineligible users, the pull request author,
and existing reviewers are not suggested. When a file is moved, both the old
and new path can match a rule.

Finding suggestions does not assign anyone or change permissions. Select one
or more suggested owners and choose **Request selected reviews**. Each new
request appears in the normal reviewer list and review queue. Existing
requests are left unchanged; retrying the same valid selection does not
re-request reviews or add duplicate audit events. The request is all-or-nothing
if someone is no longer eligible, the requester loses permission, or the
pinned comparison changed. Reload and find Code Owners again if the comparison
has changed. The ordinary participant picker still requests reviews or assigns
a pull request one person at a time.
The match is bounded to a 64 KiB rules file, 256 rules, 2,048 changed paths,
512 KiB of changed path text, and 30 distinct matched names. SourceLab reports unavailable data when a
limit is exceeded or Lore cannot prove the pinned comparison.

## Require approvals

Instance administrators can require Code Owner approvals under **Instance
Settings → Repositories**, Team owners under **Merge policies**, and repository
administrators under **Settings → Pull requests**. Any one scope can require
approval. Unchecking a Team or repository rule removes only that scope's
requirement, and the page shows what remains inherited. The instance TOML key
is `repositories.require_code_owner_approval` and the environment override is
`SOURCELAB_REQUIRE_CODE_OWNER_APPROVAL`. Both new parent settings default to
off. SourceLab requires a current non-author reviewer to approve the exact source
revision for each applicable last-match owner set. One eligible owner in a rule
is enough for that rule; separate rules may require different reviewers.
Matching evidence comes from the pinned target file. A missing or unreadable
file, unverifiable comparison, or applicable rule with no eligible owner
blocks the merge. A verified file with no applicable rules does not.

The rule applies to SourceLab direct and queued merges without changing native
Lore pushes. If a direct merge is already prepared and requires a new owner
approval, a Code Owner who still has permission to review can use **Approve
prepared merge as Code Owner**. This checks live source and target revisions
and records only an approval for the exact candidate and source pin, without
editing the candidate, changing a branch, publishing drafts or reopening a
discussion.
The action is shown only after SourceLab verifies the signed-in reviewer against the pinned rules and both live branch tips. If that verification is unavailable, the discussion remains readable and **Check again** retries the read without submitting an approval.
