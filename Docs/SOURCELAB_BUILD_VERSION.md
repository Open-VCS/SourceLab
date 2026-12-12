# SourceLab build identity

The server reports its build version and full source revision in
`/health` and `/ready`. The instance statistics and diagnostics report the
same build version. The container labels `org.opencontainers.image.version`
and `org.opencontainers.image.revision` match the running server.

## Published image channels

- `:latest` follows published GitHub Releases from `stable`. A merge into
  `stable` prepares a candidate and a draft but does not update it.
- `:dev` follows successful builds from the `main` branch. Other branches do
  not update either channel.
- Final and prerelease Git tags publish their exact version with and without
  the leading `v`. A tag push alone does not move either branch alias.
  Dev and standalone tag builds also get a `sha-<short revision>` tag;
  use the registry digest for an immutable pin.

A tagged build reports its exact version without the leading `v`. Each CI run
on `main` gets a Dev version such as `0.1.0-dev.710`. Retrying the same CI
run keeps its number, while a new push or manual run gets a new one. Numbers
can skip because other CI runs also consume them. Stable candidates use
`config/stable.version`. The published image index supports Linux AMD64 and
ARM64.

Local container builds can pass `SOURCELAB_BUILD_VERSION` and
`SOURCELAB_BUILD_REVISION` as Docker build arguments. Without build metadata,
the default version is `0.1.0-dev` and the revision is `unknown`. Neither
value can be changed with a runtime configuration override.

## Prepare a Stable release

In GitHub Actions, select **Promote commit to Stable** and use workflow branch
`main`. Enter the exact next Stable version, such as `0.2.0`. Leave **commit**
blank to use the current main commit at dispatch, or supply a full SHA to
select an older main commit. Use the SHA shown on that commit's **main push
CI run**, not the SHA from the pull request. If the exact commit's main CI
is queued or running, promotion waits up to 90 minutes. If the run fails
or is cancelled, no promotion PR is opened. It never falls back to an older
commit. The workflow prepares a PR into `stable`; it does
not merge it. The PR must pass its checks, including validation that the
version is higher than the current Stable version. The proposed merge retains
Stable hotfixes and stops if the candidate conflicts with them. Use **Create
a merge commit** on this PR to keep the selected commit and prior Stable
commits in the release history.

If repository policy allows Actions to create pull requests, the workflow
opens the PR. Otherwise, it prepares the same tested branch and puts an
**Open the prepared Stable PR** link in the run summary. A maintainer can open
it without changing repository permissions or rerunning the workflow. If
GitHub shows **Approve workflows to run**, approve the checks before merging.

For a patch that should not include unreleased features, open a PR from a
branch cut from `stable` instead. Include the next patch version in
`config/stable.version`. Forward the hotfix to `main` as appropriate; Dev
build identity does not use that file.

## Publish a Stable release

A successful push to `stable` builds an AMD64/ARM64 candidate and records
its full commit and image digest in a GitHub Release draft. The candidate
is available by explicit candidate tag or digest. Neither the draft nor
the candidate build moves `:latest` or publishes the final Docker tags.
A retry reuses the same candidate and draft.

Review the draft, retaining its candidate digest, then choose **Publish
release** in GitHub. The publish workflow verifies the tag against the Stable
commit and copies the tested manifest index to the two version tags (for
example `:0.2.0` and `:v0.2.0`) and then `:latest`. No image is rebuilt.
The workflow refuses to replace a version tag with different content or to
move `:latest` back to an older version. If qualification or promotion fails,
the previous `:latest` stays in place; inspect the failed workflow and
retry that run. Dev publishing and prerelease tags do not move `:latest`.
