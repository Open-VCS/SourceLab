# Native advisory file locks

Open a tracked file from the current branch tip and choose **File lock** to
check its status. VersionLab queries the native Lore server for the exact
branch and path. It shows who holds the lock and when it was acquired. A
repository writer can acquire an available lock or release their own lock;
readers can inspect status. Refresh to see changes made in another client.

These are **advisory** file locks, not push protection. Stock Lore 0.15.0
refuses a second user’s acquire or release on an owned lock, but it still
accepts that writer’s push of an edit to the locked file. For game assets,
use a lock to coordinate editing with collaborators; it does not replace
permissions, reviews, or communication.

VersionLab makes no private copy of lock state. Mutations use the signed-in
caller’s native credential and a disposable bare checkout verified against
the repository ID, branch ID, and full revision. It stages no files and
supplies neither a lock-owner override nor force. VersionLab rechecks the
branch tip and permissions before changing a lock and queries native state
afterwards. Lore does not provide a single atomic operation combining a
branch-tip comparison and a file lock; its lock itself is a branch/path
operation, not a lock on historical file bytes.

File locks require an active managed native Lore repository and an ordinary
tracked file in a verifiable tree. Linked/unsupported trees, old revisions,
archived branches and unverified paths are not eligible for this first
implementation. Native branch or repo state may change independently; when
the tip advances, reopen the file at the current tip and refresh status.
