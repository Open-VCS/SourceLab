# Browser two-factor authentication

For web password sign-in, users can optionally enroll a time-based authenticator
in **Preferences → Two-factor authentication**. Setup and confirmation both
require the current password. Add the displayed key and enter a fresh app code
within five minutes in the same browser session. Save the ten recovery codes
when shown. Each works once; they are not redisplayed. Disable requires your
password and a fresh authenticator or unused recovery code. Enabling and
disabling rotate the verifying session and end other web sessions.

## Operator setup

Use a separate persistent 256-bit encryption key. Generate 32 random bytes as
64 hexadecimal characters (for example, `openssl rand -hex 32`) into a private
file and mount it read-only:

```toml
[security]
totp_encryption_key_file = "/run/secrets/versionlab_totp_key"
```

`VERSIONLAB_TOTP_ENCRYPTION_KEY_FILE` or `VERSIONLAB_TOTP_ENCRYPTION_KEY` also
works. Restart after changing the configuration. Keep a protected backup of
this specific key separately from the database backup and restore it with the
database. Use the same key for all serving replicas. Do not substitute Lore
signing keys or TLS material.

An unreadable/malformed configured file prevents startup. If you remove the
configuration to start without it, new enrollment is unavailable and existing
users must still use their second factor, with recovery codes available even
without the key. A different key cannot decrypt existing authenticators. If
the original key cannot be restored, affected users can sign in with their
password and an unused recovery code, explicitly disable with another unused
code, and re-enroll with the replacement key. There is no silent password-only
fallback or administrator override. Do not run an older VersionLab binary
against an instance with enrolled accounts: older binaries cannot enforce MFA.

## Scope and verification

VersionLab encrypts secrets with AES-GCM bound to the account; it stores
recovery digests and the last accepted TOTP step, not the original codes.
Consuming proof and creating the new session is atomic. Rate limiting is
process-local; the replay fence is durable in the database. Native device
approval still needs an existing browser session, which for enrolled accounts
must pass MFA. Previously issued native PATs/tokens and open native sessions
remain separate; enrollment does not upgrade or revoke them.

Run the cross-instance integration test against disposable file-backed SQLite:

```sh
go test -count=1 -v -run TestDurableTOTPProofAcrossIndependentServers ./internal/authapi
```

For PostgreSQL, MySQL or MariaDB use an empty disposable database
`versionlab_totp_ci`, fixture credentials `versionlab_test` for username/password,
and set `VERSIONLAB_TEST_TOTP_DB_ENGINE` (postgres/mysql/mariadb) and
`VERSIONLAB_TEST_TOTP_DB_PORT` (unprivileged loopback port). Never point the
test at persistent data.
