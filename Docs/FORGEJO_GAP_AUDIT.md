# Forgejo → SourceLab Gap Audit

Baseline: `origin/Dev` at `15792632486fed334d482df3ceed3e9423b88956` (2026-12-06).
Only this committed baseline is audited. Unmerged feature branches in the worktree
(`feature/issues-ui`, `feature/labels-milestones`, `feature/repository-search`, and
others) are out of scope, so the gaps below describe what `Dev` actually ships.

This audit compares Forgejo's core forge capabilities with what SourceLab implements
today, what the official Lore v0.15.0 boundary actually supports, and what should be
built next. It is a planning document, not a claim of parity.

## Method and evidence rules

The review read the current repository only:

- `README.md`, `Docs/*`, `Docs/adr/*`;
- `internal/*` (API handlers, stores, Lore adapter, Lore auth, supervisor);
- `apps/web/src/*` (routes and API clients);
- `cmd/sourcelab/*` (process lifecycle and operator commands).

Each area is classified with one or more of these labels:

| Label | Meaning |
| --- | --- |
| **Implemented** | Backend, persistence, and a reachable UI or documented operator path exist. |
| **API only** | Backend endpoint exists but no user-facing route reaches it. |
| **Partial** | A useful subset exists; important parts are absent or inconsistent. |
| **Absent** | No code path or schema exists in this baseline. |
| **Upstream limit** | Official Lore v0.15.0 is documented as unable to perform the operation. |
| **Needs upstream verification** | This repository does not establish whether Lore supports it. Do not infer support. |

Absence of a Lore command in SourceLab is evidence of missing integration, not proof
that Lore lacks the capability. The reverse is also true: this audit does not invent
Lore features that the integration docs and CLI usage do not demonstrate.

Documented SourceLab↔Lore operations are listed in `Docs/LORE_INTEGRATION.md:32-48`.
Concrete CLI usage in this baseline is limited to:

- `--version`, `status`, `repository create`, `repository delete`, `repository info`;
- `repository dump`, `file write`, `history`, `diff --source --target`;
- `stage`, `commit`, `push`, `--cache sync`.

See `internal/lore/cli.go:30-63`, `internal/repoapi/browse.go:94-153`,
`internal/repoapi/browse.go:373-377`, `internal/repoapi/browse.go:572-585`,
`internal/repoapi/browse.go:694-700`, `internal/repoapi/compare.go:145`,
`internal/repoapi/repositories.go:394`, `internal/repoapi/repositories.go:722-737`.

## Executive summary

SourceLab already has a credible **repository-hosting core**: accounts and sessions,
organisations and projects, repository creation and provisioning, repository browsing,
file viewing, revision history, two-revision comparison, collaborator permissions,
repository settings, archive/transfer/delete, native Lore token login, and a supervised
official `loreserver`.

It does not yet have a credible **full forge**. The largest gaps are:

1. **Truthful navigation and public browsing.** The repository page links to
   `/issues` and `/pulls` routes that do not exist, `/explore` is a placeholder, and
   content endpoints require a session even for public repositories.
2. **Collaboration depth.** Issues and comments exist in the API but have no repository
   UI. Labels, milestones, pull requests, reviews, notifications, and webhooks are absent.
3. **Branch model.** There is no branch management, no branch selector, and no default
   branch configuration. The default-branch limitation is genuine upstream Lore v0.15.0
   behavior, not merely an unfinished SourceLab screen.
4. **Self-hosting operations.** Backup/restore is documented as a requirement but has no
   product command. Instance administration is limited to health, readiness, and an
   unauthenticated diagnostics endpoint.
5. **Permission consistency.** Repository APIs apply owner → collaborator → organisation
   precedence, while issue APIs only consult organisation membership. A repository owner
   or direct collaborator outside the organisation can be denied issue access.

The correct order is: make the existing repository core truthful and operable, finish
issues and their UI, then add collaboration only where Lore exposes a real workflow.
Do not build Git-shaped branch, merge, label, release, lock, or CI surfaces on
assumptions about Lore.

## Capability matrix

| Forgejo core area | SourceLab state | Lore v0.15.0 position | Priority |
| --- | --- | --- | --- |
| Repository browsing/navigation | Partial: tree, file, README, raw/download, commits, compare; dead Issues/Pulls tabs; no discovery | Tree/file/history CLI documented; no search or branch selector integration | P0 |
| Revision history, comparison, diffs | Partial: revision list and two-revision unified diff; no author/date, commit detail, or pagination | `history` and `diff` used successfully | P1 |
| Branch management | Absent: no branch APIs, UI, or default branch | No documented branch operations; default branch explicitly unsupported | P0 decision |
| Repository creation/admin/settings | Implemented core: create, visibility, settings, archive, transfer, delete, storage stats | `create`, `info`, `delete` supported; rename `UNIMPLEMENTED`; no default branch | P0 polish |
| Users/orgs/teams | Partial: users, orgs, memberships, projects; no teams | SourceLab-owned; not a Lore concern | P1 |
| Permissions/access | Partial: owner/collaborator/org precedence, native scopes; inconsistent issue auth; no teams or protection | `UrcAuthApi`/`RebacApi`; revocation only on new sessions/calls | P0 fix consistency |
| Issues/comments/labels/milestones | Partial: issue/comment API; no repository UI; labels and milestones absent | SourceLab-owned collaboration data | P1 |
| PRs/merging/code review | Absent: table and user listing only; no create/merge/review | No documented PR/merge API; needs upstream verification | P1 spike |
| Branch protection | Absent: archive only; Lore action vocabulary hints at protected refs | Needs upstream verification | P1 investigate |
| Native file locking | Absent | No documented lock command or API in this repo; needs upstream verification | P2 verify |
| Releases/archives | Partial: repository archive flag; no releases, tags, assets, or source archives | Revisions only; no release/export command evidenced | P2 |
| Repository/source search | Absent: only user search and exact owner/slug lookup | No search integration evidenced | P0 metadata, P2 code |
| Notifications/activity | Absent: dashboard lists own issues/pulls only | Lore `[notification] mode="local"` is daemon config, not SourceLab notifications | P2 |
| Webhooks/CI | Absent | No webhook/CI integration evidenced | P2/P3 |
| Backup/restore | Documentation only: requirements, no command or automation | Repository storage owned by Lore; must be copied consistently | P0 |
| Instance administration | Partial: health, ready, diagnostics, logs; no admin surface | Supervisor reports version/readiness; no admin API | P0 protect, P1 build |

## Detailed area audits

### 1. Repository browsing and navigation

**Current state**

- Tree browsing uses `lore repository dump` and filters to immediate children
  (`internal/repoapi/browse.go:120-180`).
- File reads use `lore file write` to a temporary file, with revision resolution,
  binary detection, truncation, raw preview, and download
  (`internal/repoapi/browse.go:234-430`).
- README discovery checks common README filenames (`internal/repoapi/browse.go:601-635`).
- The Svelte browser provides breadcrumbs, syntax highlighting, line selection,
  permalink state, line wrapping, copy, raw view, download, and Markdown preview
  (`apps/web/src/routes/[username]/[reponame]/RepositoryBrowser.svelte:187-221`).
- Repository routes exist for tree, file, raw, history, compare, README, and commit
  (`internal/repoapi/repoapi.go:167-173`).

**Missing or partial**

- Repository tabs for Issues and Pull requests link to nonexistent routes
  (`apps/web/src/routes/[username]/[reponame]/+page.svelte:157`,
  `:176`, `:179`). There are no `issues/` or `pulls/` route directories under the
  repository route.
- `/explore` is explicitly an interim placeholder
  (`apps/web/src/routes/explore/+page.svelte:3-8`). There is no repository discovery
  or search surface.
- Content endpoints require authentication even for public repositories
  (`internal/repoapi/browse.go:121`, `:235`, `:486`). Public repository metadata can be
  read anonymously, but tree, file, history, and compare cannot. This contradicts the
  usual public-browse expectation and should be either fixed or documented as a
  deliberate private-first policy.
- No branch selector, path/file finder, per-file history, blame, or "go to file".
- No commit detail page; the commits view is a flat list
  (`apps/web/src/routes/[username]/[reponame]/commits/+page.svelte`).
- No repository-wide navigation for releases, activity, or settings beyond the single
  settings page.
- No persistent repository sidebar/tree; navigation is a directory-by-directory view.

**Lore support and limits**

Tree browsing, file retrieval, and history are documented integration operations
(`Docs/LORE_INTEGRATION.md:32-48`) and are exercised through the official CLI. No
repository-search, branch-listing, or blame operation is used or documented. Whether
Lore can provide blame or file history directly is **needs upstream verification**.

**Recommendation (P0)**

1. Remove or disable dead Issues/Pulls tabs until their routes exist.
2. Decide and document the public-read policy. If public repositories should be
   browsable anonymously, relax the read endpoints without weakening write auth.
3. Add metadata repository discovery (name/description/owner) before code search.
4. Add a file finder using the existing `repository dump` output.
5. Do not add a branch selector until the branch model is verified (see §3).

### 2. Revision history, comparison, and diffs

**Current state**

- History is read through `lore history`, capped at 200 entries by the API, and parsed
  for revision hash and commit message only
  (`internal/repoapi/browse.go:487-599`).
- The frontend commits page fetches up to 200 revisions and displays revision plus
  summary (`apps/web/src/routes/[username]/[reponame]/commits/+page.svelte:38-62`).
- Two-revision comparison uses `lore diff --source <base> --target <head>`, parses
  `fileDiff` events, computes additions/deletions, detects binary patches, and caps
  output at 16 MiB (`internal/repoapi/compare.go:49-160`).
- The compare UI lets the user select two revisions and renders a `DiffView`
  (`apps/web/src/routes/[username]/[reponame]/compare/+page.svelte:60-140`).

**Missing or partial**

- No author, timestamp, parent revision, or commit body in history responses. The
  parser only maps `revisionHistoryEntry` and the `message` metadata
  (`internal/repoapi/browse.go:520-560`).
- No commit detail page, no per-file diff page, no "browse repository at revision"
  action from a commit, and no revert/cherry-pick.
- History pagination is not exposed in the UI; `has_more` is returned but the commits
  page does not load another page.
- Comparison is between arbitrary revisions only. There is no branch-to-branch or
  base-branch concept.
- No inline diff comments or review state.
- Very large comparisons return HTTP 413 rather than a paginated or summarized diff
  (`internal/repoapi/compare.go:100-112`).

**Lore support and limits**

History and two-revision diff are documented and used. Richer commit metadata may
exist in Lore events but is not parsed here. Whether Lore exposes parents, authors, or
per-file history in a supported shape is **needs upstream verification**.

**Recommendation (P1)**

1. Parse and display author, timestamp, and parent revisions if Lore emits them.
2. Add a commit detail route and pagination/load-more.
3. Keep comparison revision-based until branches are verified.

### 3. Branch management

**Current state**

- No branch model, API route, CLI call, or UI control exists in this baseline.
- `source_branch` and `target_branch` exist only as pull-request columns
  (`internal/store/models.go:120-133`); they are not backed by a branch service.
- The design contract describes a branch/path control
  (`DESIGN.md:140-144`), but the implementation has no branch selector.
- Repository settings explicitly report that default branch configuration is not
  supported (`internal/repoapi/settings.go:50-53`, `:162`;
  `apps/web/src/routes/[username]/[reponame]/settings/+page.svelte:395`).

**Missing or partial**

Everything: list, create, rename, delete, switch, compare across branches, default
branch selection, and branch-protected workflows. SourceLab effectively presents one
linear revision line per repository.

**Lore support and limits**

This is the most important area not to invent. The integration docs do not list branch
operations (`Docs/LORE_INTEGRATION.md:32-48`), and no branch command appears in the CLI
adapter or repository handlers. The only explicit upstream branch limitation is the
default branch: stock Lore v0.15.0 has no supported CLI or gRPC operation for setting
one (`Docs/LORE_INTEGRATION.md:213-215`). Repository **rename** returning `UNIMPLEMENTED`
(`Docs/LORE_INTEGRATION.md:188`, `:195`; `Docs/ARCHITECTURE.md:21`) is a different
operation and must not be conflated with branch rename.

Whether Lore has a first-class branch model, named lines of development, or only a
linear revision stream is **needs upstream verification**. Lore is pre-1.0 and its APIs
may change (`Docs/adr/0003-lore-integration-gate.md:45`).

**Recommendation (P0 decision, P1 build only if supported)**

1. Run an upstream verification spike against the pinned Lore v0.15.0 binaries:
   branch list/create/switch/delete, default branch, and how a revision maps to a
   branch.
2. If Lore exposes the operations, model branches explicitly and add a selector.
3. If it does not, document SourceLab's single-line model in the UI and docs. Do not
   render a branch selector that cannot work, and do not treat the Forgejo branch
   selector as a UI-only deliverable.

### 4. Repository creation, administration, and settings

**Current state**

- Creation is project-scoped, requires `manage_project`, validates name/visibility,
  allocates an immutable Lore repository ID, provisions the native remote, then inserts
  the SourceLab row (`internal/repoapi/repositories.go:170-293`,
  `:295-380`).
- Provisioning is idempotent by Lore ID and cleans up failed workspaces
  (`internal/repoapi/repositories.go:295-460`).
- Settings expose description, visibility, archive state, issues/pulls toggles,
  provisioning state, Lore remote name, clone URL, owner, collaborators, and storage
  statistics (`internal/repoapi/settings.go:20-180`).
- Archive caps native permissions at read; unarchive restores them
  (`internal/repoapi/settings.go:254-288`; `Docs/LORE_INTEGRATION.md:201-203`).
- Transfer changes the SourceLab owner without changing the native remote
  (`internal/repoapi/settings.go:290-345`).
- Delete requires the full repository name, marks `deleting`, deletes the native
  repository with the owner's credential, then removes metadata and workspace
  (`internal/repoapi/repositories.go:612-760`).
- The settings UI covers rename/slug, description, visibility, feature toggles,
  collaborators, storage, archive, transfer, and delete
  (`apps/web/src/routes/[username]/[reponame]/settings/+page.svelte`).

**Missing or partial**

- Rename is display/slug metadata only; the native remote name and clone URL stay
  stable. This is correctly disclosed in the UI
  (`apps/web/src/routes/[username]/[reponame]/settings/+page.svelte:367`).
- No default branch configuration (upstream limit).
- No topics, repository avatar, website field, licence selection, `.gitignore`
  template, or initial README.
- No fork, mirror, template, or import flow.
- No organisation-owned repository administration surface; creation uses the caller's
  default project, and transfer targets a user only.
- No repository units (wiki, packages, projects, actions).
- No repository-level audit table; administration is recorded as structured log lines
  (`internal/repoapi/settings.go:373-375`).

**Lore support and limits**

`repository create`, `repository info`, and `repository delete` are supported and used.
Repository rename returns `UNIMPLEMENTED` upstream
(`Docs/LORE_INTEGRATION.md:188`, `:195`). Default branch is unsupported
(`Docs/LORE_INTEGRATION.md:213-215`). Fork/mirror/template behaviour is **needs upstream
verification**; none is documented or integrated.

**Recommendation (P0 polish, P1 expansion)**

1. Keep the native-rename limitation visible wherever rename is offered.
2. Add organisation/project repository lists so self-hosted teams can administer more
   than a personal default project.
3. Add topics and a repository list/filter before larger repository features.
4. Do not add fork/mirror/template until Lore support is confirmed.

### 5. Users, organisations, and teams

**Current state**

- Registration, login, logout, `me`, cookie sessions, CSRF, and Lore token
  issue/list/revoke are implemented (`internal/authapi/authapi.go:91-97`).
- Lore tokens persist scopes (`lore:read` or `lore:read lore:write`) and revocation
  metadata (`internal/authapi/lore_scopes.go`, `internal/store/models.go:145-156`).
- Organisations support create, read, update, delete, and member roles
  (`internal/projectapi/server.go:29-48`).
- Membership roles are `owner`, `maintainer`, `developer`, `reporter`, and `guest`
  (`internal/repoapi/permissions.go:12-37`).
- Projects are organisation-scoped and CRUD-capable; a default project can be created
  on demand (`internal/projectapi/server.go:41-48`).

**Missing or partial**

- No team entity. Forgejo's teams (grouped users with repository grants) have no
  equivalent; permissions are per-user collaborator grants plus organisation roles.
- No team-to-repository assignment, nested teams, or team mentions.
- No user profile page, avatar upload, SSH keys, personal access tokens beyond Lore
  tokens, email verification, password reset, or account deletion.
- No invitation flow; adding a member or collaborator requires an existing account.
- No organisation or project management UI; APIs exist but the browser only exposes
  repository creation against the default project.
- No instance-level user administration.

**Lore support and limits**

Identity, organisations, and permissions are SourceLab-owned
(`Docs/ARCHITECTURE.md:5-9`); Lore only verifies issuer-signed tokens and calls back
for grants. There is no upstream dependency for teams, so this is a SourceLab product
gap, not a Lore limitation.

**Recommendation (P1)**

1. Add a team model only after the single-user/collaborator path is stable.
2. In the meantime, add organisation and project management screens and an invitation
   or add-existing-user flow.
3. Keep Lore token management distinct from future general-purpose access tokens.

### 6. Permissions and access control

**Current state**

- Repository permission precedence is owner, then explicit collaborator, then
  organisation membership (`internal/repoapi/permissions.go:67-117`).
- Collaborator roles are `read`, `write`, and `admin`
  (`internal/repoapi/repoapi.go:241-243`); organisation roles map to view, push, issue,
  project-management, and repository-admin permissions
  (`internal/repoapi/permissions.go:12-37`).
- Visibility is `public` or `private`; private repositories are concealed as 404 from
  unauthorised callers (`internal/repoapi/permissions.go:115-142`).
- Archive caps native permission sets at read and rejects web commits
  (`Docs/LORE_INTEGRATION.md:201-203`; `internal/repoapi/browse.go:656-659`).
- Native tokens intersect persisted scopes with repository grants; `lore:read` cannot
  push, administer, or delete (`Docs/LORE_INTEGRATION.md:80-88`).
- Lore calls SourceLab through the official `UrcAuthApi`/`RebacApi` services
  (`Docs/LORE_INTEGRATION.md:73-90`).

**Missing or partial**

- **Inconsistent issue authorization.** `internal/issueapi/store.go:159-191` resolves
  only organisation membership. It ignores repository ownership and direct
  collaborator grants, unlike `internal/repoapi/permissions.go:67-117`. A repository
  owner or collaborator outside the organisation can be denied issue access.
- No team-based grants, per-branch permissions, path restrictions, deploy keys, or
  anonymous public content access.
- Revocation is not immediate for an already-open QUIC session (upstream limit).
- No audit table or access-review surface; administrative actions are log lines only.
- User search is limited to collaborator management and returns only id/username
  (`internal/repoapi/settings.go:349-370`).

**Lore support and limits**

Lore enforces grants on new QUIC sessions and gRPC calls. Stock v0.15.0 has no
supported way to selectively disconnect an already-open QUIC session
(`README.md:39`; `Docs/ARCHITECTURE.md:15-17`;
`Docs/LORE_INTEGRATION.md:109-111`). SourceLab must omit the `resources` claim from
native tokens or Lore skips the permission callback
(`Docs/LORE_INTEGRATION.md:80`). These are real deployment limits and must stay
documented.

**Recommendation (P0 fix consistency, P1 expand)**

1. Make issue authorization use the same owner → collaborator → organisation
   precedence as repository access, or call the shared permission service.
2. Decide whether public repositories should allow anonymous read; document the answer.
3. Add team grants only after the team model exists.
4. Keep the QUIC revocation limitation in operator docs and UI where relevant.

### 7. Issues, comments, labels, and milestones

**Current state**

- Issue CRUD, close, delete, list by repository, list by user, and comment CRUD are
  implemented (`internal/issueapi/issueapi.go:31-43`, `:181-410`).
- Issue state is open/closed and list filters support state plus pagination
  (`internal/issueapi/issueapi.go:60-91`; `internal/issueapi/store.go:247-265`).
- Repository settings expose an `issues_enabled` switch, enforced by the issue store
  (`internal/issueapi/store.go:223-241`).
- The dashboard lists the signed-in user's issues
  (`apps/web/src/routes/dashboard/+page.svelte:47-75`).

**Missing or partial**

- No repository issue list/detail/create route in the Svelte app. The repository page
  links to `/{owner}/{repo}/issues`, which does not exist
  (`apps/web/src/routes/[username]/[reponame]/+page.svelte:157`, `:176`).
- No labels, milestones, assignees, due dates, reactions, subscriptions, cross
  references, or issue search. No label/milestone tables or routes exist in
  `internal/store/models.go` or `internal/issueapi`.
- Comments exist in the API but have no issue-detail UI to host them.
- Issue authorization only checks organisation membership (see §6).
- The package comment describes "read-only" endpoints although mutating handlers are
  present (`internal/issueapi/issueapi.go:1-5`), which is stale documentation.

**Lore support and limits**

Issues, comments, labels, and milestones are SourceLab collaboration data, not Lore
repository data. `Docs/ARCHITECTURE.md:5-9` assigns collaboration and permission
decisions to SourceLab. There is no upstream blocker for these features.

**Recommendation (P1, highest collaboration value)**

1. Add the missing repository issue routes and connect the existing API.
2. Add labels and milestones next; they are schema-only features with no Lore risk.
3. Fix issue authorization before exposing the UI broadly.
4. Keep issue data in SourceLab's database, consistent with the ownership boundary.

### 8. Pull requests, merging, and code review

**Current state**

- A `pull_requests` table exists with title, description, state, source branch, target
  branch, author, and timestamps (`internal/store/models.go:120-133`).
- The only pull-request endpoint is the signed-in user's list
  (`internal/issueapi/issueapi.go:43`, `:143-160`).
- The repository page renders a Pull requests tab pointing at a nonexistent route
  (`apps/web/src/routes/[username]/[reponame]/+page.svelte:179`).
- Repository settings expose a `pulls_enabled` switch, but no pull-request workflow
  consumes it (`internal/repoapi/settings.go:23-36`).

**Missing or partial**

Everything substantive: create, list by repository, view, comment, review, approve,
request changes, merge, close, reopen, and merge-strategy handling. There are no review
comments, no inline diff review state, and no changed-file view scoped to a change
request.

**Lore support and limits**

The integration docs list no pull-request, merge, or review operation
(`Docs/LORE_INTEGRATION.md:32-48`), and the CLI usage contains only `push`, not a merge
or change-request command. The roadmap still lists "Change requests based on
Lore-supported workflows" and "Inline review comments" as Phase 2 deliverables
(`Docs/ROADMAP.md:66-86`), which confirms they are not implemented.

Whether Lore v0.15.0 exposes any change-request, merge, or review primitive is
**needs upstream verification**. Git-style branches, pull requests, and merges must not
be assumed. If Lore only supports a linear pushed revision line, SourceLab should not
render a merge button or promise Git semantics.

**Recommendation (P1 spike, build only on real support)**

1. Verify the Lore change-request/merge surface before designing UI or schema changes.
2. If a supported workflow exists, model it faithfully and use Lore's operation for the
   actual state transition.
3. If none exists, either implement a metadata-only "review request" tied to a revision
   comparison and state clearly that it does not merge, or defer the feature.
4. Remove the dead Pull requests tab until a route exists.

### 9. Branch protection

**Current state**

- No branch-protection model, API, UI, or policy evaluation exists.
- Archive is the only write restriction: it caps every native permission set at read
  and rejects web commits (`Docs/LORE_INTEGRATION.md:201-203`).
- Lore's action vocabulary includes `push-protected` and `set-protected`
  (`internal/loreauth/service.go:193-203`), and SourceLab grants those actions to
  admin/owner levels (`internal/loreauth/sql.go:326-338`). This shows Lore has a
  protected-push concept in its authorization model, but SourceLab exposes no way to
  configure which refs are protected or what the policy is.

**Missing or partial**

No protected branches, required reviews, required status checks, signed-commit rules,
force-push restrictions, or per-branch permissions. The existing `push-protected` grant
is a capability name, not a configured policy.

**Lore support and limits**

The action names suggest upstream protection semantics, but the integration docs do not
describe how to set protection, and no CLI call configures it. This is **needs upstream
verification**: determine whether v0.15.0 has a supported set-protected operation, what
it protects, and how SourceLab would read or write that policy.

**Recommendation (P1 investigate, P2 build if supported)**

1. Verify the official set-protected surface and its semantics.
2. If supported, add repository settings for protected development lines and map them
   to the upstream operation.
3. If unsupported, document archive as the only write restriction and avoid a
   protection UI.

### 10. Native file locking

**Current state**

- Absent. There is no lock model, API route, UI, or Lore CLI call.
- The only "locking" references in the docs concern database/job concurrency for
  multi-replica deployments (`Docs/TECHNICAL_OVERVIEW.md:134`,
  `Docs/DEPLOYMENT.md:299`), not repository file locks.

**Missing or partial**

No lock/unlock, lock list, lock owner, or lock enforcement.

**Lore support and limits**

Forgejo's file locking is Git LFS locking. Lore is not Git and this repository contains
no evidence of a Lore lock primitive. Whether Lore v0.15.0 has repository file locking
is **needs upstream verification**. Do not describe Lore as supporting LFS locks.

**Recommendation (P2 verify, otherwise document unsupported)**

1. Check the official Lore CLI/gRPC surface for lock operations.
2. If absent, state plainly that native file locking is unsupported rather than
   emulating it with mutable metadata that native clients ignore.

### 11. Releases and archives

**Current state**

- "Archive" currently means a read-only repository flag, not a release artefact
  (`internal/repoapi/settings.go:254-288`).
- No releases, tags, assets, checksums, or release notes exist in the schema or API.
- Source archive download (zip/tar at a revision) is absent. The only download is a
  single raw file (`internal/repoapi/browse.go:309-360`).
- Revision history is available; revisions are hashes, not named tags.

**Missing or partial**

Release creation, release listing, asset upload/download, tag management, generated
source archives, and release-based comparison. The draft UI has no Releases tab.

**Lore support and limits**

Lore provides revisions and history. No release, tag, or archive-export operation is
documented or used. Whether Lore can export a repository snapshot at a revision is
**needs upstream verification**. Releases could be implemented as SourceLab metadata
plus artefacts, but the source snapshot still depends on a supported export or a safe
server-side archive of the managed workspace.

**Recommendation (P2)**

1. Prefer a source archive at a revision first if Lore can export it; it is useful even
   without release management.
2. Add releases as SourceLab metadata with attached artefacts only after that.
3. Do not call the existing repository archive flag a "release".

### 12. Repository and source search

**Current state**

- The only search endpoint is registered-user search for collaborator management
  (`internal/repoapi/repoapi.go:160`; `internal/repoapi/settings.go:349-370`).
- Exact repository lookup exists by owner/slug (`internal/repoapi/repoapi.go:150`).
- The dashboard lists only the signed-in user's repositories
  (`internal/repoapi/repoapi.go:159`).
- `/explore` is a placeholder (`apps/web/src/routes/explore/+page.svelte:3-8`).

**Missing or partial**

Repository name/description search, global repository discovery, code search, filename
search, path search, issue search, and search result ranking. There is no index or
background indexer.

**Lore support and limits**

No search operation is integrated. Lore's `repository dump` can enumerate paths, which
could support a naive file-name search, but there is no documented full-text code
search. Whether Lore offers an index/search API is **needs upstream verification**.

**Recommendation (P0 metadata, P2 code)**

1. Add SQL-backed repository search and a real Explore page first; this is cheap and
   directly useful for self-hosting.
2. Add filename search from the tree dump.
3. Treat full-text code search as a separate indexing project; do not scan every
   repository per query.

### 13. Notifications and activity

**Current state**

- Absent as a product feature. There are no notification, subscription, watch, mention,
  or activity tables.
- The dashboard aggregates the user's repositories, issues, and pull requests
  (`apps/web/src/routes/dashboard/+page.svelte:38-100`), which is a personal summary,
  not an activity feed.
- `[notification] mode = "local"` in the generated Lore config
  (`internal/loreserver/render.go:112`) is Lore daemon configuration, not a SourceLab
  notification system.

**Missing or partial**

In-app notifications, unread state, email delivery, watch/subscribe, mentions, and an
event feed for repository activity.

**Lore support and limits**

No Lore notification API is documented or used. Notifications are SourceLab-owned
collaboration data. `Docs/ROADMAP.md:79` lists notifications and activity feeds as
Phase 2, confirming they are future work.

**Recommendation (P2, after issues and review events exist)**

1. Build an event/outbox model once there are meaningful events (issue, comment,
   review, push).
2. Add in-app notifications before email.

### 14. Webhooks and CI

**Current state**

- Absent. There are no webhook models, routes, delivery workers, secrets, or delivery
  logs.
- There is no CI status, check run, pipeline, or runner integration.
- The roadmap lists webhooks in Phase 2 and automation runners in Phase 4
  (`Docs/ROADMAP.md:66-86`, `:110-122`).

**Missing or partial**

Outbound webhooks, event selection, signed deliveries, retries, delivery history, CI
status reporting, and runner orchestration.

**Lore support and limits**

No webhook or CI operation is documented or used. Whether Lore emits events suitable
for webhooks is **needs upstream verification**. A SourceLab webhook system can be
built from SourceLab events independently of Lore, but native push events must be
observed or reconciled first.

**Recommendation (P2 webhooks, P3 CI)**

1. Add webhooks after a SourceLab event model exists (see §13).
2. Do not promise CI until there is a real runner or external status integration.

### 15. Backup and restore

**Current state**

- `Docs/DEPLOYMENT.md:269-293` specifies the requirement: database-consistent backup,
  Lore repository storage, instance configuration, secrets and signing keys, active
  SourceLab and Lore versions, and tested restore in a clean environment.
- There is no `sourcelab backup` or `sourcelab restore` command. The operator commands
  are only `serve`, `migrate`, and `healthcheck` (`cmd/sourcelab/main.go:271`).
- `Docs/LORE_INTEGRATION.md:229-247` requires backup and restore coverage in integration
  tests, but this baseline contains no product backup automation and no backup test.
- Repository storage is owned by Lore and lives under the managed data root; SourceLab
  metadata lives in the configured SQL database.

**Missing or partial**

A supported, repeatable backup/restore workflow with quiescing or snapshot semantics,
version manifest, checksums, and verification. This is especially important for
self-hosting, where an operator cannot safely copy a live SQLite file or a live Lore
workspace without coordination.

**Lore support and limits**

Lore owns repository storage and integrity (`Docs/LORE_INTEGRATION.md:50-72`). A
backup must capture that storage consistently with SourceLab metadata. Lore's own
backup/export surface, if any, is **needs upstream verification**; SourceLab currently
has no supported way to quiesce or snapshot a live Lore repository beyond stopping the
managed process.

**Recommendation (P0 for self-hosting)**

1. Define a supported backup procedure per database backend and for Lore storage.
2. Implement or ship a tested script/command that stops or quiesces writes, snapshots
   the database and repository root, records versions and checksums, and restores into
   a clean instance.
3. Exercise restore in CI for every claimed backend; do not call documentation a
   deliverable.

### 16. Instance administration

**Current state**

- `GET /health` reports process liveness (`cmd/sourcelab/main.go:156`).
- `GET /ready` checks database and supervised Lore readiness
  (`cmd/sourcelab/main.go:196-235`).
- `GET /api/v1/diagnostics` reports build version, database backend, migration state,
  connection-pool size, and Lore CLI availability
  (`cmd/sourcelab/main.go:613-660`).
- This diagnostics endpoint is registered before authentication and has no caller
  check, so it is reachable without a session.
- Administrative repository actions emit structured `repository_audit` log lines
  (`internal/repoapi/settings.go:373-375`); there is no audit table.
- The supervisor validates the Lore binary/version, renders config, probes readiness,
  and stops the child with a bounded grace period
  (`internal/loreserver/supervisor.go`; `Docs/LORE_INTEGRATION.md:19-30`).

**Missing or partial**

- No instance-admin role or UI.
- No global user, organisation, project, or repository administration.
- No audit log storage, filtering, or export.
- No quotas, rate limits, abuse controls, or tenant isolation review.
- No metrics endpoint, alerting, upgrade/rollback tooling, or queue/worker view.
- Diagnostics exposes backend and pool details without authentication; at minimum it
  should be protected or reduced in production.

**Lore support and limits**

The supervisor exposes process status for readiness, and the integration records the
active Lore version (`Docs/LORE_INTEGRATION.md:174-188`). Lore has no instance-admin
API used here. Instance administration is a SourceLab product gap.

**Recommendation (P0 protect, P1 build basics)**

1. Put diagnostics behind an operator/admin check or restrict it to a private
   listener; do not expose migration and pool details publicly.
2. Add a read-only admin surface for users, organisations, repositories, and recent
   administrative events.
3. Persist audit events before adding more mutating admin actions.
4. Add metrics and upgrade/rollback only after backup/restore is trustworthy.

## Genuine upstream Lore limitations

These are documented constraints. They must not be presented as SourceLab bugs or
papered over with UI that cannot work.

1. **No default branch configuration.** Stock Lore v0.15.0 has no supported CLI or gRPC
   operation for setting a repository default branch
   (`Docs/LORE_INTEGRATION.md:213-215`; `internal/repoapi/settings.go:50-53`).
2. **Repository rename is `UNIMPLEMENTED`.** SourceLab renames display metadata only;
   the native repository name, identity, and clone URL stay stable
   (`Docs/LORE_INTEGRATION.md:188`, `:195`; `Docs/ARCHITECTURE.md:21`).
3. **Revocation is not instantaneous for open QUIC sessions.** Lore checks permissions
   when a QUIC session or gRPC call starts. New sessions and calls are denied, but an
   already-open QUIC session can retain the grants it established
   (`README.md:39`; `Docs/ARCHITECTURE.md:15-17`;
   `Docs/LORE_INTEGRATION.md:109-111`).
4. **The `resources` claim bypasses the permission callback.** SourceLab-issued native
   tokens must omit it (`Docs/LORE_INTEGRATION.md:80`).
5. **Lore is pre-1.0.** APIs may change between releases, so the version is pinned and
   checked at startup (`Docs/adr/0003-lore-integration-gate.md:45`;
   `Docs/LORE_INTEGRATION.md:174-188`).
6. **No documented Git-style branches, pull requests, merges, labels, milestones,
   releases, tags, webhooks, code search, or file locking.** These are not integrated
   and must be treated as **needs upstream verification**, not assumed capabilities.
   Labels, milestones, issues, comments, and notifications are SourceLab-owned and do
   not depend on Lore; branches, merges, releases, and locks would.

## Prioritised recommendations

### P0 — make the self-hosted repository core truthful and operable

1. **Remove dead navigation.** Disable Issues/Pulls tabs until routes exist; do not ship
   links to 404s.
2. **Decide public-read policy.** Either allow anonymous browsing of public
   repositories or document that all content requires a session.
3. **Fix issue authorization consistency.** Use owner → collaborator → organisation
   precedence, matching repository access.
4. **Protect diagnostics.** Require an operator/admin check or bind it privately.
5. **Ship backup and restore.** A tested procedure/command for database plus Lore
   storage is a self-hosting requirement, not a later nicety.
6. **Resolve the branch model.** Run an upstream spike; implement only what Lore
   supports, and document the single-line model if it does not. This also settles the
   default-branch limitation.
7. **Add metadata repository search and a real Explore page.** Cheap, high-value, and
   independent of Lore.

### P1 — core collaboration

8. **Finish the issue UI** (repository list, detail, create, comment) on the existing
   API, then add labels and milestones.
9. **Enrich history** with author/date/parents if Lore emits them; add commit detail and
   pagination.
10. **Add a team model** and team-based repository grants, with organisation/project
    management screens.
11. **Verify pull-request/merge/review support in Lore.** If it exists, implement it
    faithfully; if not, offer a metadata-only review request over revision comparison
    and say it does not merge.
12. **Add notifications** once issues and review events exist.

### P2 — ecosystem and parity

13. **Releases and source archives**, starting with a revision snapshot if Lore supports
    export.
14. **Webhooks** built on a SourceLab event/outbox model.
15. **Branch protection** only if upstream set-protected semantics are verified.
16. **Native file locking** only if Lore exposes a real lock primitive; otherwise
    document it as unsupported.
17. **Full-text code search** as a separate indexing project.

### P3 — broader platform

18. CI/check runs and runners.
19. Quotas, billing hooks, and abuse controls.
20. Enterprise identity and compliance features.

## Open questions for upstream verification

Record answers against the pinned `config/lore.version` before building UI or schema
around them.

1. Does Lore v0.15.0 expose named branches or only a linear revision line? Can a branch
   be created, listed, switched, renamed, or deleted?
2. Is there any supported way to set a default branch in a later release?
3. Does Lore expose change requests, merges, or review state, and if so what is the
   state transition and authorization model?
4. Does Lore expose protected refs/policies beyond the `push-protected` and
   `set-protected` action names?
5. Does Lore expose repository file locking?
6. Does Lore expose release/tag/archive-export operations?
7. Does Lore expose blame, per-file history, commit author/time/parents, or code
   search?
8. What is the supported way to quiesce or snapshot a live repository for backup?

Until these are answered, SourceLab should not claim Forgejo parity for branches,
merges, releases, locks, search, or CI.
