# Repository authorization parity

Repository web permission checks and native SourceLab authorization share
existing stored role lookups and predicates in `internal/repositoryacl`.
Web mutations keep their GORM transaction; native checks keep the existing
database/sql and credential boundaries. Ownership, direct collaborators and
the repository project's organisation membership remain separate grants.
Unknown roles grant nothing. Instance administration does not imply access
to a private repository in these paths.

This refactor deliberately does not change either surface's public/anonymous
behavior, archive behavior, account/session checks, scoped native tokens or
role precedence. Examples: Reporter can create issues without native write
rights; an archived repository can still have a web administrator but all
native permission levels are capped at read. Existing Lore QUIC sessions may
retain previously established grants; new authorization sees current state.

Dashboard Access, Activity, notifications and the native observation
candidate list also share a bound linked-repository read predicate. Public
visibility, active-state filtering, result paging, feature filters and
observation budgets remain with each caller. A public repository does not
become linked to its visitor, and stars and watches do not preserve a lost
private grant.

## Remaining work before introducing team grants

Do not introduce a new grant type until it is applied consistently both to
individual reads and to authorization inside mutation and list SQL:

- `repoapi/repositories.go` list discovery, `workdirectory`, and
  `workfeed/watch.go` watcher counts (which use a correlated watcher rather
  than the signed-in actor). Preserve existing filtering before pagination
  and counts.
- `issueapi` issue visibility, comment/metadata and milestone/label changes,
  assignee candidate queries and permission at write time.
- `workqueue` pull visibility, discussion/review decisions, reviewers,
  assignees and transactional writes.
- `repoapi` pull creation, review suggestion authorization, refresh,
  merge candidate claim and final publish/recording policy, mirror
  resolution, and custom properties. Preserve repository archive, current
  user/account and exact-pin predicates.
- Repository/organisation/user removal and repository-scoped token sponsor
  rights. A grant must not survive removal of the parent membership, or
  appear in a different organisation after a move.

A future grant should reference exactly one same-organisation repository and
one team, require an active, non-suspended organisation member at evaluation
time, and remain distinct from direct collaborator rows. Never materialize
team membership as direct collaborator entries: that loses provenance and
prevents accurate revocation when permissions overlap. Expose no team
permission control before shared transaction predicates, stock native tests,
and negative cross-organisation tests cover the change.

All current organisation roles already grant read to the organisation's
repositories. A team Read grant would therefore not create private
team-only repositories; such a restriction would require a separate,
explicit access-mode policy and a backwards-compatible default. A team
directory without grants can be a real roster, but must not advertise
authorization or offer nonfunctional permission controls.
