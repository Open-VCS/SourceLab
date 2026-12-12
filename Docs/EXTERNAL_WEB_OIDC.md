# External OIDC for web sign-in

VersionLab can use one trusted OpenID Connect provider for its **web sign-in**
page. This is optional. Password and local authenticator sign-in remain
available and stock Lore CLI/Desktop sign-in and personal access tokens do
not change. The provider does not create local users, grant roles, or match
accounts by email address.

## Configure VersionLab and the provider

1. Register a confidential web client that supports authorization codes and
   PKCE S256. Configure an **exact** redirect URI:
   `https://versionlab.example.com/api/v1/auth/oidc/callback`. Replace
   `https://versionlab.example.com` with your configured VersionLab public URL.
   VersionLab requests only `openid`.
2. Configure an HTTPS issuer that is trusted by the VersionLab server and by
   users' browsers. Its discovery document, authorization, token and JWKS
   endpoints must share the issuer's HTTPS origin. TLS verification is
   required, and server-side provider redirects are disallowed. For a private
   PKI, install your CA through the ordinary server and browser trust stores;
   there is no TLS bypass setting.
3. Set the issuer, client ID, and mounted client-secret file in instance
   configuration, then restart to apply those deployment settings. Use the
   matching `VERSIONLAB_WEB_OIDC_*` environment overrides if appropriate. An
   HTTPS `server.public_url` at the origin root is required.

```toml
[authentication]
web_oidc_enabled = true
web_oidc_issuer = "https://identity.example.com/application/o/versionlab/"
web_oidc_client_id = "versionlab"
web_oidc_client_secret_file = "/run/secrets/versionlab_oidc_client_secret"
```

After the client is configured, **Server settings → Authentication →
External web sign-in** can enable or disable access live. When disabled,
VersionLab refuses external sign-ins and use of external-backed sessions.
Use unlinking for permanent revocation of a particular link. Changing the
issuer or client ID creates a different identity scope; unlink the old
identity and link the new one. An external-backed VersionLab session lasts
no longer than the provider ID token or eight hours, whichever is shorter.
Provider logout and back-channel revocation are not subscribed: unlink in
VersionLab or suspend the local account when access must end immediately.

## Link, sign in and unlink

While signed in locally, open **Preferences → External identity**. Start
linking using your local password and an authenticator or unused recovery
code if enabled. After authenticating at the provider, return to Preferences
and confirm the link. This must be the same VersionLab session that started
linking. The provider's stable, case-sensitive subject (within the configured
issuer and client) is bound to this one local account; names and email
addresses are never used to pick the account.

After linking, use **Sign in with external provider** and continue to your
VersionLab account. If you have enrolled local MFA, you'll still be asked for
your VersionLab authenticator or recovery code before a session is created.
Unlinking requires local reauthentication and immediately invalidates
sessions created through the removed identity. Local sessions are kept.

Provider access and ID tokens are not retained. The database retains only
identity digests, browser-bound transient flow state and local session
metadata. Keep authorization codes, callback query strings, cookies and
client secrets out of reverse proxy logs.
