# Native issue description templates

To give contributors a reusable starting point, commit a UTF-8
`ISSUE_TEMPLATE.md` at the root of the repository's native Lore default
branch. It must be nonempty, no larger than 16 KiB, and contain Markdown
only; no front matter, required fields, or executable directives are interpreted.

In the issue composer, choose **Use issue template** to copy that Markdown
into an empty description. This works in both the issue-list modal and the
direct new-issue page. The description remains editable and the template
never replaces a draft or submits an issue. Without an available valid
template, users can file issues normally.

The composer reads the template at a verified default-branch revision using
the existing repository read permissions. A template committed only to
another branch is not used.
