# Public repository visibility

In **Server settings → Repositories**, turn off **Allow users to make
repositories public** to restrict new public repositories and private-to-public
changes to instance administrators. This is a live policy; the TOML key is
`repositories.allow_user_public_visibility` (default `true`) and can be
overridden by `SOURCELAB_ALLOW_USER_PUBLIC_VISIBILITY`.

The rule also applies to public organisation README repositories and when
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
