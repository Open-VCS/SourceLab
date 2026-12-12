# SourceLab development roadmap

SourceLab is a self-hosted development platform for **Lore repositories**.
Git is an interoperability and mirroring format, not a repository-hosting
backend. The goal is to develop, review, build, release and distribute
SourceLab itself without a dependency on GitHub Actions or GHCR. GitHub may
remain a public discovery and bidirectional mirror.

## Implementation inventory

Inspected SourceLab `main` at `8e18ba0631093f3440488aaea24e58369c1ae2de`
and SourceLab Runner `Dev` at `bbd26acdca09c61169b7117e25636c6487ee74f9`
on 12 December 2026. The inventory is based on source, documentation and
checked-in tests. It is not a report that those tests were rerun or that
production was exercised.

| Area | Implemented | Partial, missing or upstream-dependent |
| --- | --- | --- |
| OCI registry | [Packages](repository-packages.md) have SQL, filesystem and S3 backends and separate recovery; the release workflow publishes an image to GHCR. | **Missing:** a SourceLab OCI registry, scoped registry authentication, registry browser, multi-arch and artifact listings, anonymous public pulls, tag protection/immutability, retention/GC and registry usage. Package storage is not an OCI registry. |
| Repository Wiki | Shared [Markdown embeds](MARKDOWN_EMBEDS.md), repository creation and native revision operations. | **Missing:** a Wiki tab, immutable parent/child association, reserved names, wiki editing, histories and search. **Upstream-dependent:** proving native name reservation and clone/discovery with stock Lore. Do not promise native URL renames; see [Lore integration](LORE_INTEGRATION.md). |
| Runner and CI | [Durable exact-revision leases](SOURCE_LAB_RUNNER_QUEUE.md); [instance, Team and repository runners](SOURCE_LAB_SHARED_RUNNER_DESIGN.md), compatible tags/executors, Linux Docker and Kubernetes, pipeline cancellation and [protected CI variables](CI_VARIABLES.md) for eligible shared Linux Docker runners. | **Partial:** stages and dependencies are parsed, but run serially within one lease. Separate pipelines can run on different runners; jobs within one pipeline cannot. Optional final logs and archives are not live logs or per-job S3 artifacts. Registration expiry/revocation is not auto-rotation or fleet health. **Missing:** durable job DAG, parallel/distributed jobs, reconnectable logs, dependency outputs, distributed cache, native Windows and Linux host execution, schedules, job-level approvals, deployments, protected deployment credentials, OCI job credentials and graph visualisation. |
| Collaboration | [Draft and inline review](PENDING_INLINE_REVIEW.md), [exact-revision merge checks](PULL_REQUEST_MERGE_CHECKLIST.md), [background merges](BACKGROUND_PULL_MERGES.md), [native branch protection](NATIVE_BRANCH_PROTECTION.md), [issue boards](ISSUE_BOARDS.md) and [watches](REPOSITORY_WATCH.md). | **Partial:** queued web merges are not automatic merge on green or a merge train. In-app notifications are not email/push; README and license initialization are not templates. **Missing:** ownership/path rules and automatic reviewers, reusable repo/issue/PR templates, cross-repo references and issue dependencies. Web merge rules do not police direct Lore writes. |
| Documentation hosting | Release, package and artifact downloads. | **Missing:** Pages publishing, isolated origins/custom domains, public and restricted hosting, deployment history and rollback, quotas and retention. |
| Plugins and APIs | [Declarative preview packages](DECLARATIVE_PREVIEW_PACKAGES.md), optional [preview providers](PREVIEW_PLUGINS.md), installed versions, [OpenAPI](../internal/apidocs/apidocs.go), [scoped metadata APIs](REPOSITORY_METADATA_API.md) and [read-only MCP](SOURCELAB_MCP.md). | **Partial:** current plugin facilities cover previews, not a general compatibility/dependency contract, isolated backend/webhook extension points or inherited availability. Existing APIs/MCP do not cover every workflow. |
| Unreal inspector | Optional bounded [Unreal Engine Asset Inspector](UNREAL_METADATA_PREVIEW.md): saved graph/scalar comparisons, supported Data Table values, authored UMG hierarchy and partial Blueprint conflict evidence. | **Partial:** semantic comparisons, direct dependency metadata, Animation Blueprint graph inspection and supported UMG data are not complete graph/layout/rendering parity. **Missing or unverified:** repo-wide dependency/referencer search, revision-pinned node reviews, fuller Animation state machines, Behaviour Trees/Blackboards, Niagara, Control Rig, PCG, and reliable asset-specific merge inspection beyond proven formats. No SourceLab Unreal Editor plugin. |
| Governance | [TOML schema and precedence](INSTANCE_CONFIGURATION.md), [admin, authorization and policy inventory](INSTANCE_GOVERNANCE.md), selected inherited web merge policies, [background jobs](ADMIN_BACKGROUND_JOBS.md), [usage](INSTANCE_STATS.md) and [audit history](REPOSITORY_AUDIT_LOG.md). | **Partial:** no universal inheritance mechanism yet. Extend only when operation boundaries can honor it. New registry/wiki/Pages/CI/environment/plugin policies are missing. |
| Reliability and performance | [Mixed native concurrency and navigation drills](SOURCE_LOAD_DRILL.md), bounded search, streaming transfer, [backups](BACKUP_RESTORE.md), [recovery drills](PRODUCTION_DRILLS.md), [metrics](PROMETHEUS.md) and the four-engine CI matrix. | **Partial:** repeatable browser budget, resource/fault scenarios and one combined SQL/S3/Lore upgrade/recovery qualification are not the same as the existing small drills. Multi-terabyte and cross-store online consistency are unproven. |
| Self-hosting | [Native offline Linux packaging rehearsal](NATIVE_RELEASE_REHEARSAL.md), [Lore-first mirroring](REPOSITORY_MIRRORING_DESIGN.md), [repository releases](repository-releases.md) and [versioned Dev/Stable release automation](SOURCELAB_BUILD_VERSION.md). | **Partial:** an offline tarball build is not a complete GitHub-free build/review/release loop. End-to-end OCI distribution and two disposable self-hosted releases are still required. |

## Delivery order and acceptance gates

1. **OCI Container Registry.** Qualify an upstream Distribution engine first.
   Then connect repository-based authorization and deployment, with no global
   catalog access for normal credentials. Prove private tenant isolation
   (including blobs, manifests and cross-repository mounts), read-only and
   write grants, custom URL behind TLS, non-root runtime and restart persistence.
   Test actual Docker and Podman logins/pushes/pulls against filesystem and
   S3-compatible storage and the [OCI conformance suite](https://github.com/opencontainers/distribution-spec/tree/main/conformance).
   Add repository inventory, immutable digest and multi-arch/artifact details,
   inherited policy, protected/immutable tags, retention/GC and measured
   usage as independent slices. Back up and restore real bytes before claiming
   recovery. Finish with short-lived credentials tied to an authorised job.
2. **Repository Wiki.** Prove stock-Lore provisioning and clone/read/write ACLs
   for a hidden ordinary `<repo>.wiki` repository keyed by immutable IDs.
   Test first-write races, reserved-name collisions, archived/disabled
   behavior, access changes and parent rename/transfer/delete/recovery;
   never adopt a preexisting lookalike. Only then ship the Wiki tab with
   existing Markdown editor, nested pages, wiki links, navigation overrides,
   attachments, Mermaid and cross-work references. Add bounded search,
   pinned revision comparisons/restore and refresh after a native push.
3. **CI/CD and Runner.** Persist a server-validated pinned DAG before admitting
   parallel job leases. Prove dependency failure and cancellation, recovery
   after lease expiry/restart and two independent jobs overlapping on distinct
   compatible runners. Then add scoped reconnectable logs, artifacts and
   dependency outputs, local/S3 storage, trusted/untrusted cache isolation,
   schedules, manual gates, deployment protection, runner health, resource
   limits and credential rotation. Test real Windows and Linux on supported
   executors; a cross-compile or stock Lore checkout does not prove host execution.
4. **Collaboration.** Bind path owners, reviewer assignment and approvals to
   exact revisions. Before an auto-merge or queued publication, recheck all
   policies and the live target. Prove competing merges and stale approval
   denial without overwriting a native push. Then add independently tested
   templates, cross-repo links, issue dependency graphs and subscription delivery.
5. **Plugin architecture.** Version the existing manifest and preview contracts
   first. Test compatibility, capabilities, dependencies, scope, upgrade and
   rollback; keep optional extensions bounded and isolated. Add frontend,
   integration and backend extension points with explicit authorisation.
   Do not execute arbitrary plugins inside the application server.
6. **Documentation hosting.** Publish exact CI artifacts to isolated Pages
   origins first. Test independent public URLs and custom domains, TLS and
   denied private reads without exposing SourceLab credentials. Then prove
   deployment history, rollback, storage limits, retention and inherited policy.
7. **Unreal Engine Asset Inspector.** Improve graph rendering, dependency
   analysis, stable node review anchors and supported semantic diffs one
   format family at a time (Animation, Behaviour/Blackboards, Data Tables
   and UMG before experimental Niagara, Control Rig and PCG). Use legally
   usable hash-pinned real assets and independently check editor evidence.
   Mark missing vs unsupported properties and comparisons; never guess.

## Cross-cutting release gates

- **Governance:** make local, inherited and effective values distinct; enforce
  at API, worker and native boundaries where supported. Preserve TOML schema
  reconciliation and compatibility. Update OpenAPI, docs, audit and metrics.
- **Performance:** measure cold/warm browser p50/p95, errors, native calls and
  peak memory for representative 32/256/1,024-entry fixtures, then larger
  assets and concurrency. Initial target: warm tree navigation browser p95
  ≤500 ms on a declared local benchmark, not a universal SLA.
- **Reliability:** test upgrade/restore with real Lore history, external SQL
  and S3 in one disposable environment. Verify exact revisions, image/package
  digests and permissions. Separate coherent online snapshots and tests on
  real large repositories from small-fixture evidence.
- **Self-hosting:** on a disposable instance with GitHub API, Actions and GHCR
  unavailable, run two full releases including a checked merge, amd64/arm64
  build, verified distribution and rollback. Keep external mirroring separate.
  Production DNS/TLS, storage throughput, Windows hosts, very large licensed
  assets and final migration need separate operator qualification.

Record merged PRs and exact checked revisions, tests actually run and any
limitations. Use focused PRs to SourceLab `main` and Runner `Dev`. Preserve
non-root execution and unmodified official Lore. When changing UI, test
desktop and mobile on a running instance; do not commit screenshots or
temporary artifacts. Do not independently promote or publish Stable.
