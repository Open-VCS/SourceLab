# Registration email policy

In **Administration → Server settings → Authentication**, configure **Allowed
registration email domains**, **Blocked registration email domains**, and
**Registration email pattern**. Changes apply without a restart. Empty settings
leave existing registration behavior unchanged.

- Domain matches are case-insensitive and exact. `example.com` does not match
  `mail.example.com` or `otherexample.com`. Enter each subdomain separately.
- If an allowlist is set, the address must use a domain on it. The blocklist
  always wins if a domain appears on both lists.
- An optional Go (RE2) regular expression must match the entire normalized
  lowercase address. The domain rules continue to apply. For example,
  `[a-z]+@example\.com` accepts an all-letter local part at `example.com`.
- Rules apply to both public and invitation account registration. A rejected
  attempt does not consume an otherwise valid invitation.
- Existing accounts can still sign in. An administrator can deliberately create
  an exception through the Users page, and existing linked external sign-in
  remains unchanged. These rules are not email ownership verification.

On a fresh instance, keep at least one permitted email address for the initial
administrator. Correct a mistaken deployment override in TOML or the
environment if no administrator can register.

| TOML key in `[authentication]` | Environment override |
| --- | --- |
| `registration_email_allow_domains` | `VERSIONLAB_REGISTRATION_EMAIL_ALLOW_DOMAINS` |
| `registration_email_block_domains` | `VERSIONLAB_REGISTRATION_EMAIL_BLOCK_DOMAINS` |
| `registration_email_pattern` | `VERSIONLAB_REGISTRATION_EMAIL_PATTERN` |

Use TOML arrays or comma-separated environment lists for the domains. As with
other settings, an active environment override takes precedence over TOML.
