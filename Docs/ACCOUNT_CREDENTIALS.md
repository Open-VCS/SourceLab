# Personal sign-in credentials

Open the account menu and choose **Settings → Sign-in credentials**. Changing an email or password requires the current local password and, when enabled, a fresh authenticator code or unused recovery code. Accounts without a local password cannot set one through this screen; they continue to use their sign-in provider or an administrator-managed recovery workflow.

The login email is unverified by default. If the instance enables optional email verification, an account can separately verify its current address from Preferences. SourceLab does not send a change notice, use this value to link an identity provider, or grant Team membership or invitation access based on it. Invitations remain bound to the account ID. Password recovery remains administrator-managed. The username and any linked provider remain unchanged. If an old address is identical to the account's username, it still works as that username.

A successful change keeps the current browser signed in with new session and CSRF cookies, retaining the original expiration and provider binding. The previous session tokens and other browser sessions for this account are revoked. Independent Lore automation credentials are not revoked; manage those separately under **Authentication token**. A failed change does not consume a recovery code or revoke sessions. The new password must meet the [instance minimum](ADMIN_LOCAL_PASSWORD_POLICY.md) (12 characters by default) and fit within 1024 UTF-8 bytes.

The app uses a shared transactional lock for changes to the login identifier namespace. Existing stored email addresses are not rewritten during upgrade. New addresses are compared case-insensitively against other account emails and usernames.

## If you forget your password

Verifying your email does not enable a password reset by email. For an external-provider login, use that provider’s recovery process. For a local account, contact an instance administrator:

- **Administration → Users → Account security → Replace password** lets an administrator replace another local account’s password after confirming their own credentials. This signs the target out of all browser sessions and revokes their personal API tokens, Team read tokens, OCI registry credentials, and managed personal and repository Lore tokens. It does not disable their authenticator.
- A server operator can instead use [`sourcelabctl passwd`](DEPLOYMENT.md#operator-password-reset). This ends browser sessions but does not revoke those independent credentials. If a token may have been exposed, revoke it separately.

## Verify your email

When an administrator enables `smtp.email_verification_enabled` (environment override `SOURCELAB_SMTP_EMAIL_VERIFICATION_ENABLED`) and configures the [SMTP relay](ADMIN_SMTP.md), open **Preferences → Email verification** and select **Send verification code**. Enter the code from the email in the signed-in form. The code expires after 15 minutes and can be used once. A new code replaces any previous one. After six incorrect attempts, request a new code. Requests are limited to one per minute per account and one every five seconds across the instance.

Existing accounts are not automatically verified. A change to the login email, including an administrator change, cancels pending codes and clears the previous verification. Changing the password does not remove a verified address. Verification is independent of registration, sign-in, password recovery, and the in-app inbox. It does not opt you into any notifications.
