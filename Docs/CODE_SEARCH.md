# Repository code search

From a repository's Code page, choose **Code search**, select an active
native Lore branch, then **Build index**. In a large repository, enter a
repository-relative folder such as `Source/Game` and click **Apply folder**
before building. A blank field targets the whole repository. A folder index
does not inspect sibling content; it uses a dedicated native subtree dump, with
ordinary ancestors independently verified, and has its own file and tree
budgets. Paths can be up to eight components and 256 bytes. This is separate
from the existing
Find file (paths) and Find in file tools. Sign-in and current read access
are required, including for public repositories. Each result links to the
first matching line in the exact indexed revision. Search is literal and
case-sensitive, and accepts 3–128 characters on one line. At most 50 files
are returned. Branch movement requires choosing the new revision and
building again; VersionLab never substitutes an older index.

An index only covers UTF-8 text files in the repository's own ordinary
tree. Linked and layered content, symlinks, unsupported native nodes, binary
and unresolved Git LFS-pointer files are not searched. The coverage line
reports exclusion and budget limits, including the source viewer's
20,000-line per-file ceiling. Files over 128 KiB are not fetched. A job
considers up to 300 files and 4 MiB of source data, even for files that turn
out to be binary. Ambiguous or oversized native manifests, read errors and
job timeouts fail the build rather than producing unmarked partial results.

The build uses stock native Lore branch and immutable tree/file reads, not
a working checkout. VersionLab verifies the repository identity, exact
revision, ordinary ancestor nodes and expected file sizes. It rechecks
current web and native rights before starting and publishing. Every status
and query request rechecks the active branch and authorization; a warm
search does not hydrate files. Transient native congestion can be retried.
Build requests for the same requester, pin and folder coalesce; a different build
waits until the single worker is available. Native admission has a global
burst of six, refill of two probes per second, and a short hard deadline.
The build worker's two fixed authorization checks use its own bounded lane.

Indexes are in-memory SQLite FTS5 databases scoped to requester, repository,
native identity, branch, pin and folder. They expire after 15 minutes; at most four
entries including the active build are retained. SQLite database pages for
each are independently capped at 24 MiB; this is distinct from the 4 MiB
source budget and does not represent total process RSS. Query concurrency and
result/snippet sizes are bounded. No search index or bearer token is written
to a database on disk or backed up. A build may stage one attested-size blob
in a private OS temporary directory; it is removed on completion/cancellation.
Operators should use their normal private temporary storage cleanup after an
abrupt process kill. Search is unavailable rather than falling back to a
slow uncapped scan if the installed binary lacks SQLite trigram support.

For API clients, send the optional `folder` field in the build JSON body
and the same `folder` query parameter on status and search requests. Responses
include the normalized scope as `folder`; an empty string means the root.
