# Operator-approved repository mirror peers

## Set up a mirror in SourceLab

Open **Repository settings → Mirrors → Add mirror destination** as a repository
administrator or owner. Save the Git HTTPS clone URL and optional credential
once, then choose **Map branch** on that destination or **Add branch mapping**.
Enter the remote Git branch and select an existing local Lore branch.
For example, map Git `Dev` to Lore `main`, then add another mapping from
Git `stable/1.0` to Lore `release` using the same destination. Each pair has
its own direction, schedule, checkpoints and conflict reviews. A destination
alone does not start a transfer, and each local Lore branch can have only one
mapping. Existing mirrors keep their branches and schedules after updating.
Operator-configured destinations and Lore peers still use their pinned remote
branch. To change an existing pair, remove its mapping and add the new one;
this does not delete either branch or its commits.

Public Git HTTPS does not require instance-level private-network approval. Connections
use only public IP addresses by default, with TLS verification and no redirects.
For a Git server on a private network, add its exact HTTPS origin once under
**Server settings → Mirroring → Trusted private Git mirror origins**. Add a
private LFS storage origin separately if it differs. Trust is checked at each
new connection; other origins remain public-only, and loopback, link-local
and platform metadata services are never allowed.

The standard Batch endpoints for [GitHub.com](https://docs.github.com/en/actions/reference/runners/larger-runners)
and [Bitbucket Cloud](https://support.atlassian.com/bitbucket-cloud/kb/troubleshoot-git-lfs-in-bitbucket/)
automatically recognize those providers’ documented LFS object hosts.
These exact defaults apply to existing mappings as well as new ones. They
do not forward Git credentials to the storage hosts or allow redirects.
Other Git providers can use the Git origin itself without configuration;
for separate storage, list the exact trusted origin in the destination's
**Advanced: Git LFS storage** settings. Private origins still require
instance-level approval.

For Lore, an instance administrator lists exact `lores://host:port` origins once
under **Server settings → Mirroring → Trusted Lore mirror origins**. Repository
administrators can then add destinations on those instances without separate
approval. This setting takes effect without a restart. Lore uses native service
discovery, so only list instances whose advertised services and network routes
you trust. Removing a trusted origin pauses self-service mirrors that use it.
Previously configured managed destinations and host-managed peers remain valid.

No TOML edits or service restart are required. SourceLab stores credentials
encrypted under a key derived from the instance's persistent signing key.
Keep that key with the database when restoring backups. Peer metadata views
do not return saved tokens. Native Lore peers must use TLS trusted by the
server; operators can use the optional file to supply a separate trust root.

## Cut over an existing Git pull mirror to Lore-first

Lore-first means normal development and release work happens in Lore. A
**Two-way sync** mapping still accepts a change merged into the mapped Git
branch, without using Git as the authoritative history. **Push from SourceLab**
would publish Lore changes but never import a Git pull request.

1. In **Repository settings → Mirrors**, verify the existing pair and record
   both tip IDs (for example, Lore `main` and GitHub `Dev`). While doing the
   cutover, pause merges on the Git side and keep the Lore branch quiet.
   Run **Sync now** in the existing pull direction if both branches are ready
   to receive pending updates. Confirm both have the same tracked files and
   that no resolution PR is outstanding. A previous review that intentionally
   left the trees different does not establish a shared snapshot. Resolve it
   explicitly before switching; do not use overwrite to force a match.
2. Confirm **Pull requests** are enabled on the SourceLab repository. The saved
   Git credential now needs write access to that GitHub repository (for a
   [fine-grained PAT](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/managing-your-personal-access-tokens),
   repository **Contents: Read and write**); a public read
   does not prove a push can succeed. Check any GitHub ruleset, branch
   protection, workflow-file permissions, and LFS quota with the intended
   identity. Normal mirror pushes are not force pushes. Do not disable branch
   protection simply to make mirroring succeed. For example, a GitHub rule
   that requires all changes to enter via PR can block the mirror's direct
   fast-forward push. If the hosted Git credential needs replacing and the
   destination has no credential edit action, capture every affected mapping
   and confirm the respective trees match before recreating them. A
   file-managed peer can update the mounted token without changing its ID.
3. **Edit** the existing branch mapping, choose **Two-way sync**, keep it
   enabled, set the desired interval and save. Editing the mode in place
   preserves the last shared snapshot; deleting and recreating a mapping
   does not. A running job or outstanding resolution can block a mode edit.
4. Push a small native Lore change, then verify that Git received it. Next,
   merge a small GitHub PR **into the mapped destination branch** while the
   Lore branch is unchanged and wait for the scheduled run. Check the new
   native Lore revision and actual tracked file contents; a successful GitHub
   merge alone does not prove import. A merge into an unmapped branch is not
   imported. This is snapshot sync: the PR's resulting file changes come
   over in a new Lore commit, not its Git SHA, parent graph, or discussion.
   The mirror watches branch contents, not GitHub PR events: a permitted
   direct Git push can also import. A clean import does not go through a
   SourceLab web PR, so apply any required external contribution review on
   GitHub before the merge.

If both mapped branches change before SourceLab observes a shared snapshot
again, the mirror opens a conflict-resolution pull request instead of choosing
a winner, even if the edits are in different files. For the first GitHub PR
after cutover, wait for the mirror's **Synced** status before editing the same
Lore branch again. To pause without losing the checkpoint, edit the existing
mapping and clear **Enabled** after the current run finishes. This does not
revert any previously published changes. Reconcile both tips before enabling
it again or changing direction. If the sync review is closed without merging,
the next manual or scheduled sync checks the current tips. Matching snapshots
settle without publishing. If both branches still exist and differ, SourceLab
opens a new pinned review and links to it. The old review stays closed. This
does not move either mapped branch or bypass normal merge checks. To stop
automatic retries, disable the mapping's schedule.

The native integration test
`TestOfficialMirrorResolveKeepsIndependentChanges` rehearses this with stock
Lore and a disposable authenticated Git HTTPS peer. It does not verify a
particular GitHub ruleset, account credential, or production deployment.

## Optional operator-managed peers

Operators may additionally supply a separate catalogue, for example to use
mounted secrets, an explicit LFS control URL or a dedicated quota volume.
Place approved TOML catalogues in the `mirror-manifests` directory beside
the instance TOML (normally `/data/mirror-manifests/`). Keep this directory
writable only by your deployment operator. In **Server settings → Mirroring**,
enter the filename (for example, `mirror-peers.toml`) and save. SourceLab
validates the catalogue and makes it available on the next request, without
a restart or signal. Clear the field and save to turn off file-managed peers
without affecting browser-managed destinations. The browser does not accept
arbitrary server paths or symlinks.

Existing operator-managed absolute paths continue to work. To set one, edit
the instance TOML directly:

```toml
[mirroring]
peer_manifest = "/config/mirror-peers.toml"
```

Alternatively, use the `SOURCELAB_MIRROR_PEER_MANIFEST` deployment override.
SourceLab re-reads the configured catalogue automatically. If you change its
path in the instance TOML, reload instance configuration (SIGHUP); this does
not restart the server. A missing or invalid catalogue disables file-managed
peers until it is corrected, without disabling browser-managed peers or
touching saved schedules. A local Lore branch needs an existing commit.

Example catalogue (the UUIDs and addresses are illustrative):

```toml
workspace_root = "/var/lib/sourcelab/mirror-spool"

[[peers]]
id = "engineering-git"
label = "Engineering Git remote"
kind = "git"
repository_id = "c0ae38d9-92ac-4fce-98a4-dc106b98f256"
url = "https://git.example.com/engineering/engine.git"
allowed_origin = "https://git.example.com"
branch = "main"
username = "sourcelab-mirror"
secret_file = "/run/secrets/engineering-git-token"
# ca_file = "/etc/sourcelab/git-ca.pem"
# lfs_url = "https://git.example.com/engineering/engine.git/info/lfs"
# lfs_allowed_origins = ["https://lfs-storage.example.com"]

[[peers]]
id = "secondary-lore"
label = "Secondary Lore server"
kind = "lore"
repository_id = "df722314-be5b-4e9c-b647-df8b1c3db20b"
url = "lores://lore.example.com:41337"
allowed_origin = "lores://lore.example.com:41337"
native_id = "44b5b9118a554e81b9e54e0f2392b8aa"
branch = "675934f156eb4740b174ace58b4362b1"
secret_file = "/run/secrets/secondary-lore-token"
# ca_file = "/etc/sourcelab/lore-ca.pem"
```

- `id` is a stable, unique identifier. Keep it unchanged for the same peer.
  Create a new ID if changing the destination or branch so saved mirror state
  is not mistaken for the state of the new peer. Existing jobs do not silently
  adopt a changed destination.
- `repository_id` is the UUID of the **local SourceLab** repository this peer is
  allowed for. `native_id` and the Lore `branch` are immutable IDs from the
  **remote** Lore repository, each written as 32 lowercase hexadecimal digits.
  A Git `branch` is a branch name such as `main` or `releases/2026`, not a URL,
  full ref, or revision expression.
- `allowed_origin` must match the effective scheme, host and port of `url`.
  Only HTTPS Git and secure Lore (`lores://` with an explicit port) are
  supported. For Lore, give the server origin and use `native_id` to identify
  the repository; mutable repository slugs are not accepted in the URL.
  The mounted repository-scoped Lore token is supplied directly to the
  stock client, without starting a browser session or needing a separate
  authentication URL. Use only delegated services you trust and restrict
  their network ACLs to the worker.
  Use unmodified upstream Lore binaries.
- Mount the catalogue, secret files, and optional CA files read-only, outside
  the workspace. Run SourceLab as an account that can read them but cannot
  change the catalogue or its parents. Use the smallest remote credential scope
  that permits the chosen direction. For private Git provide both `username`
  and `secret_file`; for public unauthenticated Git pulls omit both. For Lore,
  supply a token file and omit `username`. Files contain one token with an
  optional trailing line ending; never add tokens to the catalogue, URLs, logs,
  or source control. The engine reads the mounted token at runtime.
- Pre-create the workspace as a dedicated, mode `0700` directory owned and
  writable by SourceLab's service account. The root and its parents cannot
  traverse symlinks. Place it on a dedicated quota-backed volume or apply an
  enforced project quota, separate from the database, Lore store and backup
  location. The application checks the directory's shape and privacy; it
  cannot verify host or storage-driver quotas. Put the manifest, CA files and
  credentials elsewhere. Git can receive a large pack before snapshot-level
  verification. Files and LFS objects are streamed to disk without a fixed
  SourceLab payload or file-count limit, so the volume quota is important.
- Treat instance administrators who approve outbound peers as trusted operators.
  SourceLab blocks loopback and system-service addresses for browser peers.
  Restrict service egress to the approved peer and auth endpoints using
  deployment network controls. An origin hostname authorizes that logical
  origin; it does not pin DNS answers or impose a network firewall. Provision
  the operator's trust roots where needed rather than disabling TLS verification.

## Scheduling and conflicts

Choose a whole-minute interval from 1 minute to 30 days. A newly enabled job
runs as soon as the worker can claim it. Use **Sync now** to bring the next run
forward. Jobs are bound to the creator's repository administration; removing
that account's permission stops its jobs from accessing the endpoints. After
an administrator changes, remove and recreate the schedule with the new actor.

**Overwrite destination changes** is off by default. With it on, a one-way
mirror publishes a new child commit without bypassing branch protection.
With it off, push-only mirrors pause if the remote destination changed.
Pull-only mirrors open one SourceLab pull request when incoming changes would
overwrite the local branch, including on the first run if the trees differ.
Without pull requests enabled, clean pulls still work and conflicts pause.
Two-way mirrors open a resolution PR rather than overwriting either side.

For an open mirror-resolution PR, a contributor with repository **Write** access
can use **Resolve conflicts** to compare the two versions, pick source or target lines independently for each conflict,
or edit the resulting text. Non-conflicting changes from both sides are retained. Saving commits to the original temporary source branch
and updates the PR to review that new revision. It does not update the target,
approve the PR, merge it, or contact the Git peer. The normal review and merge
requirements still apply.
When a native conflict has a provable location in both pinned versions, the editor shows the **actual source and target files** with their own context and line numbers. Click a highlighted block, or its arrow in the middle, to use that side in the Result. Curved connectors join corresponding changes; **Link scrolling**, **Previous conflict** and **Next conflict** let you move through a file without changing any choices. Small screens stack the two panes. If repeated text or a missing position makes a location ambiguous, the editor shows the exact conflict alternatives instead of guessing a line number.

The source, target and Result preview use the file browser's syntax colours for supported file types. Unknown formats and files beyond the highlighting limit remain readable as plain text. **Edit entire result** opens a plain-text editor; **Preview edited result** shows your edits with highlighting without saving them. **Continue editing** returns to the same draft.

The browser supports up to eight existing ordinary UTF-8 text files modified
on both branches (256 KiB per file). It does not guess at binary, renamed,
deleted, linked, permission-changing or ambiguous marker-bearing files.
Reading the preview uses stock Lore's read-only, path-scoped three-way diff of
both exact revisions. A preview is limited to 512 conflict regions per file
and 8 MiB of JSON; it never commits or updates either branch. For unsupported conflicts, resolve them on the
temporary branch with stock Lore, push there, then refresh the PR's source
pin. If either reviewed branch moves while the editor is open, reload before
submitting. A protected or default source branch cannot be edited this way.

The save rechecks both tips and never forces a push. The native source push
and the database review refresh are separate operations: if publication
succeeds but refresh fails, check the source and use
**Refresh resolution branch** rather than applying the edits again. A target
change is never overwritten; it requires a new review of the current pins.

A sync also closes an open mirror PR if both tracked file snapshots already match after a direct
push. Pull-only jobs can also recognise a native merge of the reviewed Lore
branch. A native merge
does not use SourceLab's web review policy. Neither resolution writes back to
the pull mirror's remote. When a reviewer intentionally keeps local
differences, SourceLab does not re-open a PR for the same incoming contents;
any newer incoming snapshot goes to review, not straight to the
local branch. Two-way propagation of different contents still requires a
verified website merge and unchanged reviewed tips.


## Git LFS

LFS reads and writes use the standard HTTPS Batch/basic API. The default
control URL is the configured Git repository URL plus `/info/lfs`. If the
host uses a custom endpoint, set `lfs_url` to its base URL without
`/objects/batch`. Switches in repository `.lfsconfig` are not trusted to
retarget a mirror. Add any trusted object-store action origins explicitly to
`lfs_allowed_origins` as HTTPS origins only, not paths or wildcards. Approve
those hosts in the deployment egress policy as well.

SourceLab never forwards the Git Basic credential to a different origin.
An alternate Batch origin must accept anonymous requests or provide access
independently of the Git credential; signed object-action URLs and headers
are supported. Redirects from the Batch/action endpoints are not followed.
For the standard GitHub.com endpoint, SourceLab also accepts a signed
`lfs.github.com` upload-verification action only for the exact repository
and object being verified. This exception never authorizes Batch, download or
upload requests to that origin. When an origin is rejected, the mirror status
identifies whether it was the endpoint, download, upload or upload verification;
it never displays signed URLs or credentials.

Provider file limits and quotas still apply. Keep the intended Git tracking
rules in the mirrored `.gitattributes` files. A Git-to-Lore run copies the
real bytes, not the pointer, and an upload failure leaves the Git branch
unchanged.
