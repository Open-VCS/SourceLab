# Repository label bots

Use a label bot when automation already knows which issue to label and should
not get a human account, a repository read credential, or a general write
credential. A bot adds **one existing repository label**. It cannot read or
discover issues, replace or remove labels, edit or close issues, run CI, start
browser sessions or authenticate to native Lore. CI status service accounts and
existing access tokens are unchanged.

## Issue and use a key

1. As a repository administrator, open **Repository → Settings → Label bots**.
   The repository must be an active, unarchived Lore repository with issues
   enabled. Create the label under **Settings → Labels** first if needed.
2. Name the bot, explicitly select one label, and set an expiry of 1–90 days.
   Copy the one-time key to your automation's secret store. SourceLab does not
   show the key again. Changing the grant requires a new bot.
3. Copy the exact path shown when you issue the key and replace the issue placeholder with the
   UUID at the end of the issue's SourceLab URL. The displayed issue number
   (such as `#42`) is not that UUID. Use the label UUID shown in the bot's row
   and the path it generated. Keep these values in the automation's input;
   the key does not grant a way to discover their values.

Send an empty request over HTTPS:

```http
PUT /api/v1/repos/<repository-uuid>/automation/issues/<issue-uuid>/labels/<label-uuid>
Authorization: Bearer <key from your secret store>
```

A `204 No Content` means the label is present. Repeat requests do not add a
second identical label or a second audit event. This API does not return issue
text, status, the current set of labels, or a list of issues. Repository
administrators can verify the change in the issue and in **Audit log**. A
successful addition is attributed to **Bot: <name>**, with the immutable bot
ID and the exact issue and label IDs, not the person who issued the key.
Keys and issue contents never appear in the audit entry.

## Expiry and revocation

Use **Revoke** under **Label bots** to invalidate a key immediately. To replace
a key, revoke the previous bot and issue a new one. Revoking a bot does not
remove existing labels. Expired and revoked identities remain in recent
history (up to 64 entries); use the repository audit log for older events
subject to its retention.

Archive or ownership transfer revokes the existing keys permanently. Deleting
a label means its old UUID can no longer be used, even if a label of the same
name is created later. If the issuing administrator is suspended, loses
repository administration permission or has not accepted the current terms,
the bot cannot act while that remains true. Revoke the bot rather than relying
on temporary loss of permission to permanently disable it. Read-only mode and
disabled issues also block every new label operation.
