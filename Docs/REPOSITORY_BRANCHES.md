# Repository branches

Open **Branches** in the repository navigation, the code branch picker, or the
project information panel. Overview shows the first five branches in each
activity group. Active, Stale, and All are separately linkable views. Search
matches the full native branch name, including its category.

The catalog comes from the unmodified Lore server and identifies the actual
native default branch. A branch is stale when both its creation and last
known revision date are more than 90 days old. The default branch always
appears under Active. When Lore cannot supply tip metadata, an old branch
with an unknown activity date is shown under All, not labelled stale.
Metadata is loaded with one native request at a time in bounded batches.

Use **Browse** to open an immutable revision, **Compare** to compare that
revision with the default branch, and **Pull request** to preselect both
branches in the new pull request form. The copy button copies the complete
branch name. Compare and pull request actions are hidden when the selected
and default branches have the same revision.

Repository writers can publish a new branch from a current source tip. The
server checks the user's permissions, clones the pinned source into an
isolated temporary workspace, verifies the repository and branch identities,
and uses a normal Lore push for the new branch only. It never force-pushes
or changes the source. The remote must confirm the published tip before
SourceLab reports success. Local-only deployments cannot publish branches.
Native archive, protection edits, downloads, and ahead/behind counts are
not exposed by this page.
