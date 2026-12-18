# Team issue board

Open a team’s **Member** view and select **Issue board**. This combines cards already on the team’s repository issue boards. Each card identifies its original repository and opens the original issue.

Cards keep their repository’s **To do**, **In progress**, or **Done** column. The board pages through up to 60 cards at a time. Counts are for the current page. Use **Refresh** to load changes after someone edits a repository board.

The team board does not duplicate or edit cards. To add, move, reorder or remove a card, use the issue board in its repository. Moving a card and opening or closing the issue remain separate actions.

A signed-in, active team member sees a card only while they can read its repository and issues are enabled there. Archived repositories retain read access where permitted. Becoming a repository collaborator does not grant access to the team board. The public team profile does not show the board.

## Project board

The team member view also has a **Project board**. It is independent of the
repository-board rollup under **Issue board**. Team owners can search accessible
issues from team repositories and place up to 100 cards across **To do**,
**In progress**, and **Done**. Adding, moving, or removing a card changes
the project board only, never the issue status or a repository board.
Team members can read only cards whose issues they can currently access.

If a card becomes unavailable, owners can explicitly remove unavailable placements
to free up space. This never removes the original issue or its repository card.

On a read-only instance, members can still browse permitted cards and open
their issues. Owners can inspect capacity and unavailable placements, but
cannot add, move, remove, or clear cards until the instance accepts writes.

## Team milestones

In the team's **Member** view, open **Milestones**. A Team owner can create a
milestone, select it, search for issues by title, and add issues from several
of that Team’s repositories. Each issue opens in its original repository.
Rename, close or reopen a Team milestone from the same view. Closing it freezes
its issue list; it does not close issues. Removing an issue removes only that
planning link. Each issue’s existing repository milestone stays unchanged.

Team members see only the linked issues they can currently read. The number
closed and the total use the same rule, across all pages, so two people may
see different progress. Nonmembers and anonymous visitors cannot browse a
Team's milestones. The find/add/remove controls require Team ownership and
repository issue-write access; turned-off issues never appear. Archived
repositories keep their permitted read-only history. Deleting an issue or
repository removes its planning links. Transferring repository ownership
clears its links so a later transfer back cannot restore an old placement.
Team ownership transfer changes who can manage milestones, not their IDs.
