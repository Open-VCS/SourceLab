# Instance administration: SMTP test delivery

SourceLab can hand a test message to a relay configured by the operator. This
does not verify account addresses, enable notification emails, or change how
people sign in. A new installation sends nothing. Optional [email verification](ACCOUNT_CREDENTIALS.md#verify-your-email) is disabled separately by default and sends mail only at a signed-in account’s request.

Configure the relay in `sourcelab.toml`:

```toml
[smtp]
address = "smtp.example.org:587"
tls = "starttls"
from = "sourcelab@example.org"
username = "sourcelab@example.org"
password_file = "/run/secrets/sourcelab-smtp-password"
```

The relay must allow the configured sender. Use `tls = "implicit"` for a TLS
listener such as port 465; plaintext is never supported. SMTP AUTH PLAIN runs
only after certificate and hostname verification. Leave both credentials
blank if your trusted relay authorizes delivery without a login. For a
private certificate authority, `ca_file` selects a dedicated PEM trust bundle
instead of using system trust; the relay still needs a matching certificate.

The deployment overrides are `SOURCELAB_SMTP_ADDRESS`, `SOURCELAB_SMTP_TLS`,
`SOURCELAB_SMTP_FROM`, `SOURCELAB_SMTP_USERNAME`, and
`SOURCELAB_SMTP_PASSWORD`. Prefer the read-only secret file:
`SOURCELAB_SMTP_PASSWORD_FILE` can point to that file instead of taking a
password on the environment. `SOURCELAB_SMTP_CA_FILE` selects an alternate
trust bundle. Reload the configuration after editing TOML or rotating a
mounted credential. Changes to the process environment apply with the normal
deployment procedure. Relay settings are intentionally read-only in the
browser; this keeps the relay and sender within the deployment's trust
boundary, and SourceLab never displays the credential values.

Under **Server settings → SMTP**, select **Send test email** and confirm the
displayed address. The test can target only the signed-in administrator's
current account email. There is one attempt per minute for the instance,
including failed attempts. SourceLab does not retry automatically. If the relay
accepted the message, check the inbox and spam folder before trying again: a
relay acknowledgement is not proof of delivery to the inbox.

For connection or TLS errors, check the relay port, firewall, trust chain and
certificate hostname. For authentication errors, check the service credential
and that the relay supports AUTH PLAIN after TLS. If acceptance could not be
confirmed, check the relay logs and sender authorization. SourceLab does not
display raw SMTP responses.

## Watched issue email

Set `smtp.email_notifications_enabled = true` in the deployment TOML
(environment override: `SOURCELAB_SMTP_EMAIL_NOTIFICATIONS_ENABLED`). The default
is false. SMTP configuration and mailbox verification do not automatically
enable delivery. Each verified account separately opts in to
[new issue emails](REPOSITORY_WATCH.md#new-issue-emails) in Preferences.

Without a configured relay or while disabled, new issues continue to be created
without queuing mail. A relay outage does not block issue creation. Pending
delivery pauses while the operator disables delivery or the relay is
unconfigured, and resumes only while the issue, watch, account, address and
opt-in remain eligible and the 24-hour delivery window is still open. Normal
pacing admits one attempt per two seconds instance-wide and one per 30 seconds
per recipient. A definite temporary SMTP failure retries up to four times, after
1 minute, 5 minutes, 30 minutes and 2 hours. A rejection that cannot be retried
or delivery outside that window is recorded in Background jobs. SourceLab
does not automatically resend a message if final acceptance might have
already happened but could not be confirmed. A relay acknowledgement is
not a guarantee of inbox delivery.
