# Web session credential storage

VersionLab stores domain-separated SHA-256 digests of both the session cookie
and its CSRF token in the existing session table. The values are independently
generated random 256-bit tokens. Browsers still submit the original opaque
tokens, and the database lookup uses the digest index. A stored digest is not
a valid browser credential. There is no plaintext fallback.

## Upgrading

Stop all old VersionLab processes connected to the database before upgrading,
then start one updated instance or run the updated `versionlab migrate`. Do
not mix old and new VersionLab versions against the same database. Back up the
instance according to your normal procedure before the upgrade.

The startup migration handles existing Rust and Go browser credentials in a
transaction, using bounded batches and keeping the original account,
session ID, creation time, expiration, and rotation time. Existing intact
cookies continue to work. Malformed legacy credentials are revoked because
they cannot be authenticated safely. The server never prints the legacy
values or their digests. A failed transaction is rolled back and prevents
startup; after correcting the database problem, retry the migration. The
conversion can be rerun safely.

This migration changes the live rows. It cannot remove previously stored
plaintext from old backups, snapshots, database history/WAL or binary logs.
Protect and expire those copies under your normal retention policies.

## Rolling back

Previous VersionLab releases cannot authenticate hashed web sessions.
Rolling back the binary requires users to sign in again. Do not restore an
older database snapshot solely to recover sessions: that can resurrect
revoked credentials and discard newer metadata. Upgrading again converts
any remaining plaintext sessions newly issued by the old release.

Native Lore credentials and transport are not part of this migration.
