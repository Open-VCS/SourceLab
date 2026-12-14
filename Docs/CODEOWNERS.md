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

Suggestions never assign a reviewer, change permissions or enforce an approval.
Use the existing reviewer picker and **Save** to make an explicit request.
The match is bounded to a 64 KiB rules file, 256 rules, 2,048 changed paths,
512 KiB of changed path text, and 30 distinct matched names. SourceLab reports unavailable data when a
limit is exceeded or Lore cannot prove the pinned comparison.
