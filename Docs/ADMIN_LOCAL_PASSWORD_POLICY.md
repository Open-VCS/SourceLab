# Minimum local password length

Set **Administration → Server settings → Authentication → Minimum local password
length**, or set `authentication.minimum_password_length` in
`versionlab.toml`. The environment override is
`VERSIONLAB_MINIMUM_PASSWORD_LENGTH`. The setting accepts **8–128 Unicode code
points**, defaults to **12**, and takes effect immediately for password writes.
New passwords also have a 1024-byte UTF-8 limit and cannot contain NUL. These
bounds limit input size; they do not change the Argon2id algorithm or existing
password hashes.

One policy applies to public and invited signup, administrator-created
accounts, self-service password changes, administrator replacements, and
`versionlabctl passwd` using the selected instance configuration. Previously,
signup displayed an advisory eight-character hint but the signup API and
administrator creation/reset only required a nonempty password. Browser and
administrator password changes already required 12 characters. The new default
retains the stronger existing rule and enforces it on every write.

Existing passwords, including shorter ones, remain valid. Do not lower the
policy to let an existing account sign in; the check only runs on a password
write. Raising the minimum does not end existing sessions or alter passkeys,
external identity providers, API tokens, or native Lore credentials. Other
controls and proofs required to change a password still apply.
