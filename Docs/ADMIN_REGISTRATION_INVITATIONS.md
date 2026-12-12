# Instance registration invitations

Registration defaults are unchanged. Set up the first administrator using
the existing bootstrap flow before closing public registration.

In **Server settings → Authentication**, enable **Registration invitations**
and disable **Public registration**. The equivalent live TOML keys are
`authentication.allow_invitation_registration = true` and
`authentication.allow_public_registration = false`. The
`VERSIONLAB_ALLOW_INVITATION_REGISTRATION` and
`VERSIONLAB_ALLOW_PUBLIC_REGISTRATION` environment overrides take precedence.
With both settings off, self-service registration is closed. Administrators
can still provision accounts in the Users area.

In **Users → Registration invitations**, enter the recipient’s sign-in email
and create a code. Share the code privately and point the recipient to
the instance’s registration page. VersionLab shows the code once; it never
sends it automatically or puts it in a URL. A code can be revoked and
works only once with that sign-in email, ignoring case as normal sign-in does.
The default lifetime is 24 hours. Use **Registration invitation lifetime**
under **Administration → Server settings → Authentication** to set 1–720
hours. The TOML key is `authentication.registration_invitation_lifetime_hours`
and the environment override is `VERSIONLAB_REGISTRATION_INVITATION_LIFETIME_HOURS`.
Changes apply live to new codes only. Existing codes retain their exact
expiry. The invitation page shows the deadline for each code. Possession of
the code permits registration; it does not verify mailbox ownership.

Lists show management metadata, never the code or digest. A failed account
creation does not consume a code. Disabling invitations blocks issuance and
redemption, but retains records and permits revocation.

TeamNamespace invitations still grant membership to existing accounts and
remain separate. Web OIDC sign-in continues to require an existing, linked
account and does not provision accounts. Existing official Lore clients
continue to use the same accounts.

## Registration welcome message

Under **Administration → Server settings → Authentication**, set
**Registration welcome message** to show public Markdown above the account
creation form. It appears for both public and invitation-only sign-up,
including on instances that require sign-in to browse. Clearing it hides the
message. It does not send email, change registration rules or record
acceptance. Anyone who can reach the sign-up page can read it; do not
include credentials or private instructions.

The live TOML key is `authentication.registration_welcome_markdown`; the
environment override is `VERSIONLAB_REGISTRATION_WELCOME_MARKDOWN`. VersionLab
renders the message with its existing safe Markdown renderer.
