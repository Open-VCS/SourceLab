# Repository issue board

From a repository's **Issues** page, open **Issue board**. Each repository
has one board with **To do**, **In progress**, and **Done** columns. Search
existing issues, choose a card's starting column, then move or order the
cards with their labeled controls. The board stores up to 100 cards, one
per issue. Columns and card positions are independent of issue state:
moving a card to **Done**, or removing a card, does not close or delete
the linked issue. Issue titles and state are read live from the issue.

Anyone who can read the repository can see its board. Repository writers
can edit. An archived repository retains a read-only board; disabling
issues hides its cards without deleting them. Deleting the linked issue
does remove its card. Cross-repository issue links are not accepted.

The board stores placement and a revision separately from issue content.
Updates compare the caller's revision and recheck current repository
permissions and the issue's repository in the same transaction as the
placement change. A concurrent edit can result in a conflict: reload the
board and reapply the change rather than overwriting someone else's
ordering. Moves append to the destination column; use Up/Down to adjust
that ordering. Existing repositories start with empty boards.
