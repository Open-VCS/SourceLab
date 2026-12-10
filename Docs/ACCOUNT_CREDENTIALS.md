# Personal sign-in credentials

Open the account menu and choose **Settings → Sign-in credentials**. Changing an email or password requires the current local password and, when enabled, a fresh authenticator code or unused recovery code. Accounts without a local password cannot set one through this screen; they continue to use their sign-in provider or an administrator-managed recovery workflow.

The email is an unverified local login identifier. SourceLab does not send a verification or change notice, does not use this value to link an identity provider, and does not grant organization membership or invitation access based on it. Invitations remain bound to the account ID. Password recovery remains administrator-managed. The username and any linked provider remain unchanged. If an old address is identical to the account's username, it still works as that username.

A successful change keeps the current browser signed in with new session and CSRF cookies, retaining the original expiration and provider binding. The previous session tokens and other browser sessions for this account are revoked. Independent Lore automation credentials are not revoked; manage those separately under **Authentication token**. A failed change does not consume a recovery code or revoke sessions. The new password must have at least 12 characters and be no longer than 1024 UTF-8 bytes.

The app uses a shared transactional lock for changes to the login identifier namespace. Existing stored email addresses are not rewritten during upgrade. New addresses are compared case-insensitively against other account emails and usernames.
