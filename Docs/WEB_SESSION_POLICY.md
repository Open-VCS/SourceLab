# Browser session lifetime

In **Server settings → Authentication**, set **Maximum web session lifetime**.
The value is an integer from 5 to 43,200 minutes. The default is 43,200
minutes (30 days), the original deadline for a new local browser session.

The TOML key is `authentication.web_session_lifetime_minutes`. The deployment
environment variable `VERSIONLAB_WEB_SESSION_LIFETIME_MINUTES` overrides it.
Changes saved in Server settings apply to the next new browser session
without restarting VersionLab. A deployment override is read-only in the UI.

- Registration and local sign-in, including MFA and recovery flows, establish
  the deadline once. Visiting pages and periodic cookie rotation do not
  extend it.
- External OIDC sign-in cannot outlast the provider's ID token expiry, the
  existing eight-hour OIDC ceiling, or the configured browser limit,
  whichever comes first.
- Existing sessions keep their stored deadlines, including deadlines
  already advanced by older versions. Cookie or local credential changes
  do not extend them. Lowering the limit does not mass-sign-out users; each
  new sign-in uses the current value.
- Sign-out and existing account/session revocation still apply. This setting
  does not modify native Lore authorisation, token expiry, or device sessions.
