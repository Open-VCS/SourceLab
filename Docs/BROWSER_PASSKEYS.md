# Browser passkeys

Enable **Browser passkeys** under **Administration → Settings → Account and
access**. This setting is off by default and applies live. The equivalent
TOML key is `authentication.passkeys_enabled`; an environment override can
use `VERSIONLAB_WEB_PASSKEYS_ENABLED`.

Open VersionLab at its configured HTTPS public address. That hostname is
the WebAuthn relying party; changing it means enrolling new passkeys. For
development only, plain HTTP at the configured `localhost` URL is supported.
IP-address relying parties and browser aliases of the configured hostname
are not supported. A browser with the standard WebAuthn JSON methods and a
passkey provider (including a compatible security key) is required.

Go to **Preferences → Passkeys** to add or remove a passkey with your local
password and, if enabled, your current authenticator or recovery code.
Then use **Sign in with a passkey**. VersionLab requires device user
verification and still requires any enrolled authenticator or recovery
code. Your password remains a fallback. Linked OIDC and native Lore login
are unaffected; accounts without a local password continue to use their
identity provider.

The server stores public credential records, not private keys, device PINs
or biometrics. Challenges are short-lived, browser-bound and single-use;
enrollment is also bound to the authenticated, reverified session that
started it. Removing a passkey prevents future sign-ins with it, without
signing out existing sessions. Disabling the feature leaves enrolled
passkeys in place and still allows removal.
