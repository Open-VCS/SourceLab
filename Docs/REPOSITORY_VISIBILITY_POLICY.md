# Public repository visibility

In **Server settings → Repositories**, turn off **Allow users to make
repositories public** to restrict new public repositories and private-to-public
changes to instance administrators. This is a live policy; the TOML key is
`repositories.allow_user_public_visibility` (default `true`) and can be
overridden by `SOURCELAB_ALLOW_USER_PUBLIC_VISIBILITY`.

The rule also applies to public Team README repositories and when
an API request omits visibility and the configured default is public. Those
requests receive `403` from restricted callers. The new-repository form
instead offers private as the available choice. A pending legacy repository
cannot become active with public visibility unless the publisher qualifies;
recovery never changes the stored visibility.

Existing public repositories stay public. Authorised users can still manage
them or make them private. Instance administrator status does not replace
project or repository permissions. The rule affects only SourceLab-managed
visibility. Native Lore authorization continues using the published
repository catalog; native clone, push, and Git or Lore mirror operations on
existing repositories are unchanged. This does not set visibility on a
separately managed Git or Lore server.


## Default for new Team repositories

A Team owner can choose **Inherit instance default**, **Public**, or **Private**
in the Team’s **Repository creation** settings. This initializes new
repositories only. A permitted explicit visibility takes precedence and the
new repository form shows the proposed value for the selected destination.
An inherited public default never grants permission to publish publicly;
restricted browser users can still choose private. The reserved Team README
repositories keep their required visibility.

An interrupted creation with a recorded visibility retains that value even
if the default changes. The instance public visibility rule still applies
when that creation resumes and before publication.


A Team owner can also enable **Require private repositories** in the same
settings. This restricts new public repositories and private-to-public changes
for that Team, including for instance administrators. The server rechecks the
rule before publishing an in-progress repository. Requests that omit
visibility start private while the restriction is active. Existing public
repositories remain public and can still be made private. A new public Team
profile README cannot be created with this restriction enabled. Disabling the
restriction restores the Team's configured default, subject to instance rules.
